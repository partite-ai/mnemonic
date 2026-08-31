package main

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/partite-ai/mnemonic"
	"github.com/partite-ai/mnemonic/store"
)

// howOften is how long the drain waits between two looks at the queue.
const howOften = 250 * time.Millisecond

// planRounds bounds the rounds of planning and draining that one ingest runs.
// Work that queues work ends, so this is reached only by a fault.
const planRounds = 100

// planAndDrain packs the work that is waiting, waits for it, and does both
// again until nothing is waiting.
//
// One round is not enough. The chunks of an ingest wait for extraction until a
// planner packs them into batches, and a batch that runs writes the conflicts
// that a merge reads, which no planner turns into merge work until that batch
// has run. A run with the schedules off therefore plans, drains, and plans
// again: an engine that sweeps would take this up on its next sweep, and a run
// that drives its own work has to ask.
//
// It returns how many pieces of work are left and whether it stopped at its
// deadline, in the way the drain does.
func (s *server) planAndDrain(ctx context.Context, e *mnemonic.Engine, unit string,
	wait time.Duration,
) (parked int64, timeout bool, err error) {
	runnable := s.runnable()
	deadline := time.Now().Add(wait)
	for round := 0; ; round++ {
		if err := e.PlanExtraction(ctx); err != nil {
			return s.queued(runnable), false, fmt.Errorf("plan the extraction of %s: %w", unit, err)
		}
		left := s.queued(runnable)
		if left == 0 {
			return 0, false, nil
		}
		if round >= planRounds {
			s.logf("stopped planning the work of %s after %d rounds, %d pieces left",
				unit, round, left)
			return left, true, nil
		}
		rest := time.Until(deadline)
		if rest <= 0 {
			return left, true, nil
		}
		if parked, timeout = s.drain(ctx, rest); timeout {
			return parked, true, nil
		}
	}
}

// drain waits for the work that ingest queued.
//
// It returns how many pieces of work are left and whether it reached its
// deadline. It waits for every kind of work this process can run, however long
// a failure has backed one off, because the work it waits for is the work whose
// records an ingest is about to read. A run with no extractor asks for no
// extraction here, so it drains its embeddings and waits for nothing else.
//
// Work is left only when the deadline passed, so an ingest that reports work
// left reports a deadline as well.
func (s *server) drain(ctx context.Context, wait time.Duration) (parked int64, timeout bool) {
	runnable := s.runnable()
	if len(runnable) == 0 {
		return s.queued(runnable), false
	}
	deadline := time.Now().Add(wait)
	for {
		left := s.queued(runnable)
		if left == 0 {
			return 0, false
		}
		if time.Now().After(deadline) {
			s.logf("gave up the drain with %d pieces of work left", left)
			return left, true
		}
		select {
		case <-ctx.Done():
			return left, true
		case <-s.stop:
			return left, true
		case <-time.After(howOften):
		}
	}
}

// runnable names the kinds of work that this process has a provider for. Work
// of any other kind stays in the queue for a process that has one.
func (s *server) runnable() []string {
	var out []string
	if s.o.openAIKey != "" || s.o.embedURL != "" {
		out = append(out, string(store.JobEmbed))
	}
	if s.o.extractModel != "" {
		out = append(out, string(store.JobExtract), string(store.JobMergeFacts))
	}
	return out
}

// queued counts the work of these kinds, whenever it is due to run.
//
// The kinds are written into the query rather than bound to it, because the two
// databases bind a value differently and a kind of work is a constant of
// mnemonic rather than anything a caller wrote.
func (s *server) queued(kinds []string) int64 {
	if len(kinds) == 0 {
		return 0
	}
	held := make([]string, len(kinds))
	for i, k := range kinds {
		held[i] = "'" + k + "'"
	}
	return s.number(`SELECT count(*) FROM jobs WHERE type IN (` +
		strings.Join(held, ", ") + `)`)
}

// number runs a query that returns a single number, and returns zero when the
// query fails. The counts are for a report, so a failure to count is not a
// failure of the operation that asked.
func (s *server) number(query string, args ...any) int64 {
	if s.counts == nil {
		return 0
	}
	var n int64
	if err := s.counts.QueryRow(query, args...).Scan(&n); err != nil {
		s.logf("could not count with %q: %v", query, err)
		return 0
	}
	return n
}

// next returns the sequence to give the next document of a unit.
//
// The benchmark ingests the documents of a unit in the order they were said,
// and most of its datasets give no sequence of their own. This counts them, so
// that a recall can tell a turn at the head of a conversation from one behind
// it.
func (s *server) next(unit string) int64 {
	s.order.Lock()
	defer s.order.Unlock()
	if s.sequence == nil {
		s.sequence = map[string]int64{}
	}
	s.sequence[unit]++
	return s.sequence[unit]
}

// openCounts opens the handle that the counts above read through.
//
// The store keeps its own pool, and a count is not part of any transaction of
// mnemonic. SQLite runs in WAL mode, so this reads while the store writes, and
// PostgreSQL reads while it writes as well.
func openCounts(_ context.Context, db string) (*sql.DB, error) {
	driver := "sqlite"
	if postgresDB(db) {
		driver = "pgx"
	}
	held, err := sql.Open(driver, db)
	if err != nil {
		return nil, fmt.Errorf("open %s to count with: %w", shownDB(db), err)
	}
	held.SetMaxOpenConns(1)
	return held, nil
}
