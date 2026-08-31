package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/partite-ai/mnemonic/trace"
)

// once runs one operation from the command line and writes what it returned as
// JSON.
//
// It is how the adapter is tried without the benchmark: ingest reads its
// documents from the input as a JSON array, and recall takes its query as the
// words after the flags.
func once(ctx context.Context, o options, command, unit, query string) error {
	// An ingest and a consolidation queue work and wait for it to run, so their
	// engine takes work. The other commands take none.
	switch command {
	case "recall", "stats", "clear":
		o.withoutWork = true
	}
	s := &server{o: o, out: json.NewEncoder(os.Stdout), stop: make(chan struct{})}
	defer s.shut()
	if err := s.open(ctx, openArg{DB: o.db}); err != nil {
		return err
	}

	var result any
	var err error
	switch command {
	case "ingest":
		var documents []documentArg
		if err := readDocuments(os.Stdin, &documents); err != nil {
			return err
		}
		s.mu.Lock()
		result, err = s.ingest(ctx, ingestArg{Unit: unit, Documents: documents})
		s.mu.Unlock()
	case "recall":
		s.mu.RLock()
		result, err = s.recall(ctx, recallArg{Unit: unit, Query: query, Explain: o.explain})
		s.mu.RUnlock()
	case "stats":
		s.mu.RLock()
		result, err = s.stats(ctx)
		s.mu.RUnlock()
	case "consolidate":
		s.mu.Lock()
		result, err = s.pass(ctx, unit, o.traceFile)
		s.mu.Unlock()
	case "clear":
		s.mu.Lock()
		result, err = s.clear(ctx, unit)
		s.mu.Unlock()
	}
	if err != nil {
		return err
	}

	out := json.NewEncoder(os.Stdout)
	out.SetIndent("", "  ")
	return out.Encode(result)
}

// readDocuments reads the documents of a one-shot ingest. It takes one JSON
// array, or one document on each line.
func readDocuments(in io.Reader, into *[]documentArg) error {
	content, err := io.ReadAll(in)
	if err != nil {
		return fmt.Errorf("read the documents: %w", err)
	}
	if err := json.Unmarshal(content, into); err == nil {
		return nil
	}
	decoder := json.NewDecoder(bytes.NewReader(content))
	for {
		var d documentArg
		switch err := decoder.Decode(&d); {
		case err == io.EOF:
			return nil
		case err != nil:
			return fmt.Errorf("read the documents: %w", err)
		}
		*into = append(*into, d)
	}
}

// pass folds the facts that are pending in one partition into observations, and
// returns what the pass did.
//
// It is how a store that already holds facts is consolidated again: a run
// changes the prompt or the code, clears the observations of a copy of the
// store, and reads the same facts a second time without paying for extraction.
//
// A trace file holds one line for each batch: the records the call read, the
// message it was sent, the answer the model returned, and the writes that
// answer became. That is what an answer is compared against the store with.
func (s *server) pass(ctx context.Context, unit, traceFile string) (*ingestResult, error) {
	e, err := s.ready()
	if err != nil {
		return nil, err
	}
	if traceFile != "" {
		var t *trace.Trace
		ctx, t = trace.Named(ctx, "consolidate")
		defer func() {
			if err := writeBatches(t, traceFile); err != nil {
				fmt.Fprintln(os.Stderr, "amb:", err)
			}
		}()
	}
	var out ingestResult
	if err := s.consolidate(ctx, e, partitionOf(unit), unit, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// writeBatches writes the batch spans of a trace to a file, one JSON object to
// a line. A key that a span recorded twice holds an array of both values, so
// nothing a span recorded is left out.
func writeBatches(t *trace.Trace, path string) error {
	file, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("open the trace file: %w", err)
	}
	defer file.Close()

	out := json.NewEncoder(file)
	var walk func(*trace.Span) error
	walk = func(span *trace.Span) error {
		if span.Name() == "batch" {
			row := make(map[string]any)
			for _, stat := range span.Stats() {
				held, seen := row[stat.Key]
				if !seen {
					row[stat.Key] = stat.Value
					continue
				}
				if list, ok := held.([]any); ok {
					row[stat.Key] = append(list, stat.Value)
					continue
				}
				row[stat.Key] = []any{held, stat.Value}
			}
			if err := out.Encode(row); err != nil {
				return fmt.Errorf("write the trace file: %w", err)
			}
		}
		for _, under := range span.Spans() {
			if err := walk(under); err != nil {
				return err
			}
		}
		return nil
	}
	return walk(t.Root())
}
