package consolidate

import (
	"context"
	"log/slog"
	"time"

	"github.com/partite-ai/mnemonic/store"
	"github.com/partite-ai/mnemonic/trace"
)

// consolidationRounds is how many times a pass reads a group from the start
// before it gives up. A round that consolidates no fact already ends the pass;
// this ends one that keeps consolidating facts that keep coming back, which
// splitting an
// observation and putting its facts back can do.
const consolidationRounds = 64

// RunGroup builds observations from the facts that are pending in one
// consolidation group, and returns what it did.
//
// It is the unit that the queue runs: a sweep finds the groups that hold work
// and queues one pass for each, so the groups of a scope, and the scopes of a
// partition, consolidate beside each other. An observation holds one scope tag
// and one class, so a pass over one group reads and writes no observation of
// another.
//
// A fact leaves the pending set when an observation takes it. A call that reads
// a fact and puts it under nothing leaves it pending, and a later batch of the
// same pass reads it again beside different facts. The pass ends when a whole
// page of pending facts consolidates nothing; [Result.Unassigned] counts what was
// left, and the next pass tries those facts again.
//
// One pass runs at a time for one group, and the job that carries the work is
// what keeps to that: the queue holds one for a group, and one claimant holds
// that one. The facts that are pending are a set that a pass reads rather than
// work that it claims, so two passes over one group would read the same facts
// and write the same observations twice.
//
// The call is cancellable, and cancellation is safe: mnemonic commits its work
// one batch at a time, so a cancelled call loses at most the batch in flight
// and the store still holds the rest as pending.
//
// A group of a scope that was removed, or that is not enabled, is left as it is
// and the call returns an empty result.
func (e *Engine) RunGroup(ctx context.Context, p store.Partition, g store.ConsolidationGroup) (Result, error) {
	ctx, done := trace.Start(ctx, "consolidate")
	defer done()

	var out Result
	if e.models == nil {
		return out, ErrNoModel
	}
	var held store.Scope
	var found bool
	err := e.store.Read(ctx, p, func(ctx context.Context, tx store.ReadTx) error {
		scopes, err := tx.Scopes(ctx)
		if err != nil {
			return err
		}
		for _, sc := range scopes {
			if sc.ID == g.Scope {
				held, found = sc, true
			}
		}
		return nil
	})
	if err != nil {
		return out, err
	}
	if !found {
		// The scope went while the work waited. Its facts hold no scope, and
		// nothing reads them again.
		return out, nil
	}
	if !held.ConsolidationEnabled {
		// The consolidation of the scope was turned off while the work waited.
		// Its facts and its observations stay as they are, and a planner queues
		// the pass again once that layer is on.
		return out, nil
	}
	// A pass reads one scope, so it runs on the model that scope asked for.
	m, err := e.modelFor(ctx, p, held.ConsolidationModel)
	if err != nil {
		return out, err
	}
	e = e.withModel(m)

	// The record is written whether the pass finished or stopped, because a
	// pass that stopped part of the way through has already written what it
	// did and the numbers say what that was.
	started := time.Now()
	out, err = e.processConsolidationGroup(ctx, p, held, claimGroup{tag: g.Tag, class: g.Class})
	e.recordRun(ctx, p, g, started, out, err)
	return out, err
}

// recordRun writes what one pass did. A record that cannot be written fails no
// pass: the work is done, and the numbers are what an application reads
// afterwards.
func (e *Engine) recordRun(ctx context.Context, p store.Partition, g store.ConsolidationGroup, started time.Time, got Result, failed error) {
	run := store.ConsolidationRun{
		Scope:               g.Scope,
		Tag:                 g.Tag,
		Class:               g.Class,
		Started:             started,
		Finished:            time.Now(),
		ConsolidationCounts: got.counts(),
	}
	if failed != nil {
		run.Error = failed.Error()
	}
	// The context of a pass that was cancelled is no longer good for a write,
	// so the record of it is written under the context of the engine.
	write := ctx
	if ctx.Err() != nil {
		write = context.WithoutCancel(ctx)
	}
	if err := e.store.Write(write, p, func(ctx context.Context, tx store.WriteTx) error {
		return tx.RecordConsolidation(ctx, run)
	}); err != nil {
		slog.Default().WarnContext(ctx, "mnemonic could not record what a consolidation pass did",
			slog.String("partition", string(p)), slog.Int("scope", int(g.Scope)),
			slog.Any("error", err))
	}
}

// processConsolidationGroup rebuilds any dirty observations of a consolidation group, and
// then drains the facts that are pending in it.
//
// A fact that no observation took remains pending, so the next read returns it
// and the pass puts it to the model again, beside whatever else is pending. The
// batch it lands in the second time holds different facts and the observations
// of the first round, which is often what it needed.
//
// The pass ends when a page consolidates nothing. Another round would read that
// page again and consolidate nothing again, so the facts of it are left pending
// for the
// next pass and reported.
func (e *Engine) processConsolidationGroup(ctx context.Context, p store.Partition, sc store.Scope, g claimGroup) (Result, error) {
	ctx, done := trace.Start(ctx, "group")
	defer done()
	trace.Add(ctx, "scope", int(sc.ID))

	// The observations that lost a fact are written again first. A wave reads
	// the observations a fact matches, so a wave that ran before this would
	// read text that says what its facts no longer say.
	out, err := e.rebuildDirty(ctx, p, sc, g)
	if err != nil {
		return out, err
	}

	// The watermark is taken one time, before any work. Result returns
	// facts to the pending set as it splits and merges observations, and
	// extraction may be writing more of them the whole while; without a fixed
	// ceiling on what a pass may read, a pass over a busy store never ends.
	var watermark store.FactID
	if err := e.store.Read(ctx, p, func(ctx context.Context, tx store.ReadTx) error {
		var err error
		watermark, err = tx.HighestFact(ctx, sc.ID)
		return err
	}); err != nil {
		return out, err
	}
	if watermark == 0 {
		return out, nil
	}
	trace.Add(ctx, "watermark", int(watermark))

	for round := 0; ; round++ {
		if round >= consolidationRounds {
			slog.Default().WarnContext(ctx,
				"mnemonic stopped consolidating a group at the round limit",
				slog.Int("rounds", round),
				slog.String("partition", string(p)),
				slog.Int("scope", int(sc.ID)))
			return out, nil
		}
		pendingFactsResult, read, err := e.processPendingFactsOfGroup(ctx, p, sc, g, watermark)
		out.add(pendingFactsResult)
		if err != nil {
			return out, err
		}
		if read == 0 {
			return out, nil
		}
		if pendingFactsResult.Facts == 0 {
			out.Unassigned += read
			trace.Add(ctx, "unplaced", read)
			slog.Default().WarnContext(ctx,
				"mnemonic could not consolidate the facts of a consolidation page",
				slog.Int("facts", read),
				slog.String("partition", string(p)),
				slog.Int("scope", int(sc.ID)))
			return out, nil
		}
	}
}

// A claimGroup is the scope tag value and the class that a set of facts share.
// An observation holds one of each, so the facts of one group can write one
// observation and the facts of two groups can write none.
//
// Every observation that a call over those facts writes carries this tag and
// this class, which mnemonic sets and a model never states.
type claimGroup struct {
	tag   store.Tag
	class store.Class
}

// storeGroup returns the group storeGroup a scope that holds this tag and class, as the store
// names it.
func (g claimGroup) storeGroup(sc store.Scope) store.ConsolidationGroup {
	return store.ConsolidationGroup{Scope: sc.ID, Tag: g.tag, Class: g.class}
}
