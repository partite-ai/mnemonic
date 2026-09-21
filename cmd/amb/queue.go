package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/partite-ai/mnemonic"
	"github.com/partite-ai/mnemonic/page"
	"github.com/partite-ai/mnemonic/store"
)

// planRounds bounds the rounds of planning and draining that one ingest runs.
// Work that queues work ends, so this is reached only by a fault.
const planRounds = 100

// planAndDrain packs the work that is waiting, waits for it, and does both
// again until nothing is waiting.
//
// One round is not enough. The chunks of an ingest wait for extraction until a
// planner packs them into batches, and a batch that runs writes the conflicts
// that a merge reads, which no planner turns into merge work until that batch
// has run. A run therefore plans, drains, and plans again.
//
// It returns how many pieces of work are left and whether it stopped at its
// deadline, in the way the drain does.
func (s *server) planAndDrain(ctx context.Context, e *mnemonic.Engine, unit string,
	wait time.Duration,
) (parked int64, timeout bool, err error) {
	runnable := s.runnable()
	deadline := time.Now().Add(wait)
	for round := 0; ; round++ {
		if err := e.PlanExtract(ctx, mnemonic.Partition(unit), ambScopes()); err != nil {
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
		if parked, timeout = s.drain(ctx, e, rest); timeout {
			return parked, true, nil
		}
	}
}

// drain runs the work that ingest queued.
//
// An engine runs no work of its own, so this is the loop that runs it: take
// what is waiting, run each piece, and ask again until nothing comes back. It
// runs every kind of work this process has a provider for, however long a
// failure has backed one off, because the work it runs is the work whose
// records an ingest is about to read.
//
// It returns how many pieces of work are left and whether it reached its
// deadline. Work is left only when the deadline passed, or when this process
// has no provider for it.
func (s *server) drain(ctx context.Context, e *mnemonic.Engine, wait time.Duration) (parked int64, timeout bool) {
	runnable := s.runnable()
	if len(runnable) == 0 || s.o.withoutWork {
		return s.queued(runnable), false
	}
	deadline := time.Now().Add(wait)
	for {
		if time.Now().After(deadline) {
			left := s.queued(runnable)
			s.logf("gave up the drain with %d pieces of work left", left)
			return left, true
		}
		select {
		case <-ctx.Done():
			return s.queued(runnable), true
		case <-s.stop:
			return s.queued(runnable), true
		default:
		}

		items, err := e.TakeWork(ctx, s.o.workers, mnemonic.WorkFilter{})
		if err != nil {
			s.logf("could not take work: %v", err)
			return s.queued(runnable), true
		}
		if len(items) == 0 {
			return s.queued(runnable), false
		}
		var wg sync.WaitGroup
		for _, item := range items {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if err := item.Run(ctx, ambScopes()); err != nil {
					s.logf("work of kind %s failed: %v", item.Type, err)
				}
			}()
		}
		wg.Wait()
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

// runConsolidation queues a partition's passes, runs them, and adds up
// what each of them recorded.
//
// An engine runs no work of its own and waits for none, so a caller that wants
// its observations before it reads them plans the passes, drains the queue, and
// reads the records the passes wrote. This is that loop.
func (s *server) runConsolidation(ctx context.Context, e *mnemonic.Engine,
	p mnemonic.Partition, since time.Time,
) (mnemonic.ConsolidationResult, error) {
	var out mnemonic.ConsolidationResult
	if err := e.PlanConsolidate(ctx, p, ambScopes()); err != nil {
		return out, fmt.Errorf("queue the passes of %s: %w", p, err)
	}

	for {
		items, err := e.TakeWork(ctx, s.o.workers, mnemonic.WorkFilter{
			Types:      []mnemonic.WorkType{mnemonic.WorkTypeConsolidate},
			Partitions: []mnemonic.Partition{p},
		})
		if err != nil || len(items) == 0 {
			break
		}
		var wg sync.WaitGroup
		for _, item := range items {
			wg.Add(1)
			go func() {
				defer wg.Done()
				item.Run(ctx, ambScopes())
			}()
		}
		wg.Wait()
	}

	// What the passes recorded. A pass writes its record whether it finished or
	// stopped, so a pass that stopped is read here with its reason.
	var stopped []error
	scopes := make(map[mnemonic.ScopeID]bool)
	cursor := ""
	for {
		held, err := e.ConsolidationRuns(ctx, p, mnemonic.RunSearch{
			Parameters: page.Parameters[mnemonic.RunSort]{Cursor: cursor, Limit: 200},
			Window:     mnemonic.TimeWindow{From: since},
		})
		if err != nil {
			return out, fmt.Errorf("read what the passes of %s did: %w", p, err)
		}
		for _, r := range held.Records {
			out.Add(r.ConsolidationResult)
			scopes[r.Scope] = true
			if r.Error != "" {
				stopped = append(stopped, errors.New(r.Error))
			}
		}
		if held.Last || held.Cursor == "" {
			break
		}
		cursor = held.Cursor
	}
	out.Scopes = len(scopes)
	if len(stopped) > 0 {
		return out, fmt.Errorf("%d passes stopped: %w", len(stopped), errors.Join(stopped...))
	}
	return out, nil
}
