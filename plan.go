package mnemonic

import (
	"context"
	"fmt"
	"time"

	"github.com/partite-ai/mnemonic/provider"
	"github.com/partite-ai/mnemonic/store"
)

// Default sizes for the batch that one extraction call reads.
const (
	// DefaultExtractionBatchChunks is how many chunks one call reads at most.
	DefaultExtractionBatchChunks = 100

	// DefaultExtractionBatchTokens is what the text of one call comes to at
	// most. A batch that reaches either of the two is packed.
	//
	// A call that reads more content writes fewer facts of it: what a model
	// takes from a batch does not grow with the batch, so the claims of the
	// later chunks are the ones it leaves out. This is therefore a setting
	// about what extraction finds and not only about what a call costs.
	DefaultExtractionBatchTokens = 1000
)

// How often an engine plans its work when the application sets no schedule.
const (
	DefaultExtractionSweep    = 10 * time.Minute
	DefaultConsolidationSweep = time.Hour
)

// An ExtractionBatch is the run of chunks that one extraction call reads.
//
// Extraction reads a batch rather than one chunk, because the chunks before a
// chunk are the background it needs and a call that reads them one at a time
// pays for that text again for every chunk. A batch pays for it one time, at
// the head of the batch alone.
type ExtractionBatch struct {
	// Chunks is how many chunks one call reads at most, and Tokens what their
	// text comes to at most. A batch is packed when it reaches either.
	Chunks int
	Tokens int
}

// DefaultExtractionBatchSize returns the batch that an engine reads when the
// application sets none.
func DefaultExtractionBatchSize() ExtractionBatch {
	return ExtractionBatch{
		Chunks: DefaultExtractionBatchChunks,
		Tokens: DefaultExtractionBatchTokens,
	}
}

// A Schedule says when periodic work runs.
//
// The times are fixed points of the clock and not a wait after the last run,
// so a run that is slow moves no later run. A tick that arrives while a run is
// in flight is dropped, and a run that spans several ticks makes none of them
// up: the next run is the first tick after it finished.
type Schedule struct {
	// Every is the length between two ticks, and a zero Every turns the work
	// off: the engine neither declares the schedule nor runs it, and the
	// application calls the operation itself.
	Every time.Duration
}

// next returns the first tick after t. It is called only for a schedule that
// is on.
func (s Schedule) next(t time.Time) time.Time {
	return t.Truncate(s.Every).Add(s.Every)
}

// sweeps reports whether this engine runs one kind of periodic work.
func (e *Engine) sweeps(t WorkType) bool {
	switch t {
	case WorkTypePlanExtraction:
		return e.extractSweep.Every > 0
	case WorkTypePlanConsolidation:
		return e.consolidateSweep.Every > 0
	}
	return false
}

// schedule returns the schedule of one kind of periodic work.
func (e *Engine) schedule(t WorkType) Schedule {
	if t == WorkTypePlanConsolidation {
		return e.consolidateSweep
	}
	return e.extractSweep
}

// declareSchedules writes the schedules of the periodic work this engine runs.
// A schedule that another process declared stands with the time it holds.
func (e *Engine) declareSchedules(ctx context.Context) error {
	var names []string
	for _, t := range []WorkType{WorkTypePlanExtraction, WorkTypePlanConsolidation} {
		if e.sweeps(t) {
			names = append(names, string(t))
		}
	}
	if len(names) == 0 {
		return nil
	}
	now := time.Now()
	return e.store.WriteSystem(ctx, func(ctx context.Context, tx store.SystemWriteTx) error {
		for _, name := range names {
			if err := tx.EnsureSchedule(ctx, name, now); err != nil {
				return err
			}
		}
		return nil
	})
}

// sweep runs one piece of periodic work and sets its next run.
//
// The next run is the first tick after this one finished, so the ticks that
// went by while it ran are dropped rather than made up. One run plans
// everything that waits, so no run asks for another at once.
//
// A run that failed goes to the failure policy, as a job does, and waits for
// what the policy returns when that is further off than the next tick. A
// schedule is never abandoned: the row is what runs the work, so an abandon
// waits for the next tick.
func (e *Engine) sweep(ctx context.Context, w WorkItem) error {
	err := e.runSweep(ctx, w.Type)
	now := time.Now()
	next := e.schedule(w.Type).next(now)
	failure := ""
	if err != nil {
		if e.aborted() {
			// A close ended the run, and it releases the schedule.
			return nil
		}
		failure = err.Error()
		action := e.policy(ctx, WorkFailure{
			Type:     w.Type,
			Attempts: w.schedule.Attempts,
			Refused:  provider.Refused(err),
			Err:      err,
		})
		if after := now.Add(action.after); !action.abandon && after.After(next) {
			next = after
		}
	}
	return w.claim.FinishSchedule(ctx, w.schedule, next, failure)
}

// runSweep does the work of one sweep.
func (e *Engine) runSweep(ctx context.Context, t WorkType) error {
	if t == WorkTypePlanConsolidation {
		return e.planConsolidation(ctx)
	}
	return e.planExtraction(ctx)
}

// PlanExtraction packs the chunks that wait for extraction into batches and
// writes the work that reads each one, and turns the conflicts that are ready
// into merge work.
//
// An engine plans this on a schedule. An application that turned the schedules
// off calls it: an ingest leaves its chunks waiting, this packs what is
// waiting, and the pool reads the batches. `ingest.md` gives the batch. A chunk
// that waits for a scope that is not enabled stays in the set, and so does a
// conflict of such a scope.
//
// One call packs everything that waits.
func (e *Engine) PlanExtraction(ctx context.Context) error {
	return e.planExtraction(ctx)
}

// PlanConsolidation queues a pass over every enabled scope that holds a fact no
// pass has read, or an observation that lost a fact.
//
// A removal marks the observations that held what it removed and queues no
// work, so this is what writes those observations again. An engine plans this
// on a schedule. An application that turned the schedules off calls it, or
// calls [Engine.Consolidate] for one partition of its own.
//
// The passes run on the pool, one for each scope, and a scope that already has
// a pass in the queue takes no second one.
func (e *Engine) PlanConsolidation(ctx context.Context) error {
	return e.planConsolidation(ctx)
}

// planExtraction packs the pending set into batches and the conflicts that are
// ready into merge calls.
//
// The store packs both in its own queries, and one run packs the whole of
// both sets.
func (e *Engine) planExtraction(ctx context.Context) error {
	err := e.store.WriteSystem(ctx, func(ctx context.Context, tx store.SystemWriteTx) error {
		_, err := tx.PlanExtraction(ctx, store.ExtractionPlan{
			Chunks: e.extractBatch.Chunks,
			Tokens: e.extractBatch.Tokens,
		})
		if err != nil {
			return fmt.Errorf("pack the chunks that wait for extraction: %w", err)
		}
		if _, err := tx.PlanMerges(ctx); err != nil {
			return fmt.Errorf("pack the conflicts that are ready to decide: %w", err)
		}
		return nil
	})
	return translate(err)
}

// planConsolidation queues a pass over every consolidation group that holds
// work.
//
// A group holds work where a fact of it waits for its first pass, and where an
// observation of it lost a fact. A removal marks such an observation, and the
// pass that this queues is what writes its text again. The store finds the
// groups and writes the jobs in its own statements, and one run covers every
// group of every partition.
func (e *Engine) planConsolidation(ctx context.Context) error {
	err := e.store.WriteSystem(ctx, func(ctx context.Context, tx store.SystemWriteTx) error {
		_, err := tx.PlanConsolidation(ctx)
		if err != nil {
			return fmt.Errorf("queue the passes of the groups that hold work: %w", err)
		}
		return nil
	})
	return translate(err)
}
