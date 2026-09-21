package mnemonic

import (
	"context"
	"errors"
	"fmt"

	"github.com/partite-ai/mnemonic/internal/embed"
	"github.com/partite-ai/mnemonic/provider"
	"github.com/partite-ai/mnemonic/provider/embedding"
	"github.com/partite-ai/mnemonic/store"
)

// An embedSet is the embedders of one partition and the batcher of each one.
//
// The batchers are what makes a set a value of the engine and not of the
// provider: each one holds a goroutine that gathers the texts of the embedding
// work that runs at one time, and it runs until the engine closes.
type embedSet struct {
	held embed.Set

	// active and pending are the batchers of the two embedders. Each one is nil
	// where the set has no embedder for it.
	active  *embedBatch
	pending *embedBatch
}

// batches returns the batcher of each embedder of a set, the active one first.
func (s *embedSet) batches() []*embedBatch {
	if s == nil {
		return nil
	}
	var out []*embedBatch
	if s.active != nil {
		out = append(out, s.active)
	}
	if s.pending != nil {
		out = append(out, s.pending)
	}
	return out
}

// embedSetOf returns the embedders of one partition, and nil for an engine that
// embeds nothing.
//
// The provider is called one time for each partition, and the set it answers
// with is held for the life of the engine. Two calls for one partition that
// arrive together may both reach the provider, and one of the two sets is then
// discarded before its batchers start.
func (e *Engine) embedSetOf(ctx context.Context, p store.Partition) (*embedSet, error) {
	if e.embedders == nil {
		return nil, nil
	}
	e.setsMu.Lock()
	held, ok := e.sets[p]
	e.setsMu.Unlock()
	if ok {
		return held, nil
	}

	set, err := e.embedders.Embedders(ctx, embedding.Selection{Partition: string(p)})
	if err != nil {
		return nil, fmt.Errorf("mnemonic: read the embedders of partition %q: %w", p, err)
	}
	if err := embed.Check(set); err != nil {
		return nil, err
	}

	e.setsMu.Lock()
	defer e.setsMu.Unlock()
	if held, ok := e.sets[p]; ok {
		return held, nil
	}
	// Everything that embeds reads an embedder through the wrapper that checks
	// what it returns, so no caller checks for itself.
	made := &embedSet{held: embed.Set{
		Active:  embed.Checked(set.Active),
		Pending: embed.Checked(set.Pending),
	}}
	// A batcher sends under the context of the engine rather than the context
	// of whichever piece of work arrived first, so cancelling one piece of work
	// does not fail the others in its batch.
	if made.held.Active != nil {
		made.active = newEmbedBatch(e.batching, made.held.Active, e.batchSize, requests(DefaultEmbedRequests, e.batchSize))
	}
	if made.held.Pending != nil {
		made.pending = newEmbedBatch(e.batching, made.held.Pending, e.batchSize, requests(DefaultEmbedRequests, e.batchSize))
	}
	if e.sets == nil {
		e.sets = make(map[store.Partition]*embedSet)
	}
	e.sets[p] = made
	return made, nil
}

// embedderSet returns the embedders of one partition, without their batchers.
// It is what extraction and consolidation read: the texts of one call are all
// in hand, so they go to an embedder together and through no batch.
func (e *Engine) embedderSet(ctx context.Context, p store.Partition) (embed.Set, error) {
	set, err := e.embedSetOf(ctx, p)
	if err != nil || set == nil {
		return embed.Set{}, err
	}
	return set.held, nil
}

// embedInto returns the embedding of one text in each format the partition
// writes. The text goes through the batcher of each format, so the embedding
// work that runs at one time shares requests.
func (e *Engine) embedInto(ctx context.Context, p store.Partition, text string) ([]store.Embedding, error) {
	set, err := e.embedSetOf(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]store.Embedding, 0, 2)
	for _, b := range set.batches() {
		format, vector, err := b.embed(ctx, text)
		if err != nil {
			return nil, err
		}
		out = append(out, store.Embedding{
			Format: store.EmbeddingFormat{
				Model:      format.Model,
				Dimensions: format.Dimensions,
			},
			Vector: vector,
		})
	}
	return out, nil
}

// embed writes the embedding of one record, in each format the partition of
// that record writes.
//
// The job is written with its chunk, and a chunk takes its vectors from this
// job, so the chunk has no vector when the job runs. A vector written again
// in a format replaces the one that is there, so work that runs twice writes
// the same record twice and leaves it correct.
func (e *Engine) embed(ctx context.Context, w WorkItem) error {
	job := w.job
	set, err := e.embedSetOf(ctx, job.Partition)
	if err != nil {
		return w.failed(ctx, WorkFailure{Err: err})
	}
	if set == nil || set.active == nil {
		return w.failed(ctx, WorkFailure{Unready: true, Err: errors.New("no embedder")})
	}
	ref, err := job.Subject.Record()
	if err != nil {
		return w.failed(ctx, WorkFailure{Err: err})
	}
	text, err := e.recordText(ctx, job.Partition, ref)
	if err != nil {
		return w.failed(ctx, WorkFailure{Err: err})
	}
	if text == "" {
		// The record went while the work waited, so there is nothing to embed
		// and nothing left to do.
		return w.claim.Done(ctx, job, func(context.Context, store.WriteTx) error { return nil })
	}

	got, err := e.embedInto(ctx, job.Partition, text)
	if err != nil {
		return w.failed(ctx, WorkFailure{Err: err})
	}
	if len(got) == 0 {
		return w.claim.Done(ctx, job, func(context.Context, store.WriteTx) error { return nil })
	}
	write := make([]store.RecordEmbedding, len(got))
	for i, e := range got {
		write[i] = store.RecordEmbedding{Ref: ref, Embedding: e}
	}
	return w.claim.Done(ctx, job, func(ctx context.Context, tx store.WriteTx) error {
		return tx.PutEmbeddings(ctx, write)
	})
}

// recordText reads the text of one record. It returns the empty string for a
// record that is no longer there.
func (e *Engine) recordText(ctx context.Context, p store.Partition, ref store.RecordRef) (string, error) {
	var text string
	err := e.store.Read(ctx, p, func(ctx context.Context, tx store.ReadTx) error {
		set, err := tx.Records(ctx, []store.RecordRef{ref})
		if err != nil {
			return err
		}
		text = textOf(set, ref.Type)
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("read the record to embed: %w", err)
	}
	return text, nil
}

// textOf returns the text of the one record a set holds, and the empty string
// for a set with none.
func textOf(set store.RecordSet, kind store.RecordType) string {
	switch kind {
	case store.RecordChunk:
		if len(set.Chunks) > 0 {
			return set.Chunks[0].Text
		}
	case store.RecordFact:
		if len(set.Facts) > 0 {
			return set.Facts[0].Text
		}
	case store.RecordObservation:
		if len(set.Observations) > 0 {
			return set.Observations[0].Text
		}
	}
	return ""
}

// A ReembedResult is what one [Engine.Reembed] wrote.
type ReembedResult struct {
	// Embedded is how many records took a vector in the format of the
	// embedder.
	Embedded int

	// Refused is how many records the embedder would not take. Each of them
	// keeps the formats it held, and a later call tries it again.
	Refused int
}

// Reembed writes a vector in the format of an embedder for every record of the
// store that can be embedded and has no vector in this format. It is how an
// application moves to a new embedding model.
//
// It does the work in the call and returns when every such record holds the
// format. It reads the records in batches of the size [WithEmbedBatch] sets,
// embeds a batch, and writes its vectors before it reads the next. The work
// queue plays no part in it, so an application runs it from a process of its
// own, such as a command that it runs one time. It reads every partition the
// store holds.
//
// A chunk is read where the document it came from asks for an embedding, and a
// chunk of a document that asked for none is passed over and stays without one.
// Every fact and every observation takes an embedding, so this writes the format
// for every one of them that lacks it, including one written while the engine
// had no embedder.
//
// A move to a new model takes four steps:
//
//  1. Every process of the application takes the new model as its pending
//     embedder, with [WithPendingEmbedder]. From then on each record that a
//     process writes holds both formats.
//  2. Reembed runs with the new model once every process holds it. It writes
//     the new format for every record that was written before, and for every
//     record that a process without the pending embedder wrote while the
//     processes were being replaced.
//  3. Every process takes the new model as its active embedder.
//  4. [Engine.CleanupEmbeddings] runs from an engine that has no embedder of
//     the old model, once every process has taken the new one.
//
// A batch that the embedder refuses is split, so that only the text it refuses
// is left without a vector, and the result counts that record. Any other
// failure of the embedder or of the store stops the call, and so does the end
// of ctx. The result then holds what was written before it stopped. A call
// that runs again reads only the records that still lack the format, so it
// takes up where the last one stopped.
//
// A record that takes the format from another process while this runs keeps
// the vector that process wrote. A record whose text is written again while
// this runs takes no vector of the text it held before.
func (e *Engine) Reembed(ctx context.Context, em embedding.Embedder) (ReembedResult, error) {
	var out ReembedResult
	if em == nil {
		return out, errors.New("mnemonic: no embedder to re-embed with")
	}
	f := em.Format()
	if f.Model == "" || f.Dimensions <= 0 {
		return out, fmt.Errorf("mnemonic: the embedder states a format of %q and %d dimensions,"+
			" want a model and a size", f.Model, f.Dimensions)
	}
	em = embed.Checked(em)
	format := store.EmbeddingFormat{Model: f.Model, Dimensions: f.Dimensions}

	for _, kind := range []store.RecordType{store.RecordChunk, store.RecordFact, store.RecordObservation} {
		var after int64
		for {
			var batch []store.RecordText
			err := e.store.ReadSystem(ctx, func(ctx context.Context, tx store.SystemReadTx) error {
				var err error
				batch, err = tx.RecordsWithoutEmbedding(ctx, kind, format, after, e.batchSize)
				return err
			})
			if err != nil {
				return out, translate(err)
			}
			if len(batch) == 0 {
				break
			}
			// A record the embedder refused still lacks the format, so the
			// next read starts above this batch rather than from the start.
			after = batch[len(batch)-1].Ref.ID

			vectors, refused, err := embedRefusing(ctx, em, batch, e.batchSize)
			out.Refused += refused
			if err != nil {
				return out, fmt.Errorf("mnemonic: re-embed: %w", err)
			}
			written, err := e.writeReembedded(ctx, format, batch, vectors)
			out.Embedded += written
			if err != nil {
				return out, err
			}
		}
	}
	return out, nil
}

// embedRefusing returns the vector of each record, in requests of at most size
// texts. A request that the embedder refuses is split, down to the one text it
// refuses, and that record is left with a nil vector and counted. Any other
// failure stops it.
func embedRefusing(ctx context.Context, em embedding.Embedder, batch []store.RecordText, size int) ([][]float32, int, error) {
	texts := make([]string, len(batch))
	for i, r := range batch {
		texts[i] = r.Text
	}
	out := make([][]float32, len(texts))
	refused := 0
	var send func(at, end int) error
	send = func(at, end int) error {
		res, err := em.Embed(ctx, texts[at:end])
		switch {
		case err == nil:
			copy(out[at:end], res.Vectors)
			return nil
		case !provider.Refused(err):
			return err
		case end-at > 1:
			half := at + (end-at)/2
			if err := send(at, half); err != nil {
				return err
			}
			return send(half, end)
		default:
			refused++
			return nil
		}
	}
	for at := 0; at < len(texts); at += max(size, 1) {
		if err := send(at, min(at+max(size, 1), len(texts))); err != nil {
			return nil, refused, err
		}
	}
	return out, refused, nil
}

// writeReembedded writes the vectors of a batch, one partition at a time in one
// transaction, and returns how many it wrote.
//
// Each vector is written with the text it was computed from, and the store
// writes it while the record holds that text and no vector in the format. A
// record that another process gave the format keeps the vector that process
// wrote, and a record whose text was written again, or that went, while the
// batch was embedded is neither written nor counted.
func (e *Engine) writeReembedded(ctx context.Context, format store.EmbeddingFormat, batch []store.RecordText, vectors [][]float32) (int, error) {
	byPartition := make(map[store.Partition][]store.TextEmbedding)
	var order []store.Partition
	for i, r := range batch {
		if vectors[i] == nil {
			continue
		}
		if _, seen := byPartition[r.Partition]; !seen {
			order = append(order, r.Partition)
		}
		byPartition[r.Partition] = append(byPartition[r.Partition], store.TextEmbedding{
			Ref:       r.Ref,
			Text:      r.Text,
			Embedding: store.Embedding{Format: format, Vector: vectors[i]},
		})
	}
	written := 0
	err := e.store.WriteSystem(ctx, func(ctx context.Context, tx store.SystemWriteTx) error {
		written = 0
		for _, p := range order {
			n, err := tx.In(p).AddEmbeddings(ctx, byPartition[p])
			if err != nil {
				return err
			}
			written += n
		}
		return nil
	})
	if err != nil {
		return 0, translate(err)
	}
	return written, nil
}

// CleanupEmbeddings removes every embedding whose format is not one of keep,
// over every partition of the store.
//
// It is the last step of a move to a new embedding model: the application makes
// the new embedder the active one, and once every process has taken it, this
// removes the vectors of the old format and the storage they held.
//
// The formats to keep are stated rather than read from the engine, because an
// engine with an embedding provider holds a set for each partition and answers
// for no partition it has not read. An application states every format that any
// of its processes writes. A call with no format is refused, rather than remove
// every vector the store holds.
func (e *Engine) CleanupEmbeddings(ctx context.Context, keep []embedding.Format) error {
	if len(keep) == 0 {
		return errors.New("mnemonic: no format to keep")
	}
	formats := make([]store.EmbeddingFormat, len(keep))
	for i, f := range keep {
		if f.Model == "" || f.Dimensions <= 0 {
			return fmt.Errorf("mnemonic: a format to keep of %q and %d dimensions,"+
				" want a model and a size", f.Model, f.Dimensions)
		}
		formats[i] = store.EmbeddingFormat{Model: f.Model, Dimensions: f.Dimensions}
	}
	return translate(e.store.WriteSystem(ctx, func(ctx context.Context, tx store.SystemWriteTx) error {
		return tx.CleanupEmbeddings(ctx, formats)
	}))
}
