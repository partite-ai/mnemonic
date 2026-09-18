package consolidate

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/partite-ai/mnemonic/internal/consolidate/modelmessages"
	"github.com/partite-ai/mnemonic/internal/tokens"
	"github.com/partite-ai/mnemonic/store"
	"github.com/partite-ai/mnemonic/trace"
)

// rebuildDirty writes again every observation of a group that lost a fact.
//
// An observation goes dirty when a fact under it is removed. What it says is
// then built from facts that are no longer all there, so it is written again
// from the ones that remain, and an observation whose last fact went is
// archived.
//
// This runs at the start of a pass of the group, inside the job that holds
// that group, and before the first wave. A wave reads the observations that a fact
// matches, so a wave that ran first would read text that says what its facts
// no longer say and write its own text over the rebuild.
//
// The observations are independent of each other: each is written from its own
// facts, and no two hold one fact. They are therefore written again as many at
// a time as the width of a wave allows.
//
// An observation that lost another fact while its call was out writes nothing,
// and the walk reads it again with the facts that remain. Each such read
// follows a removal of a fact from under it, so the walk ends.
//
// An observation the model would not write again stays dirty, and the next
// pass reads it. An embedder that fails fails the pass: the observation keeps
// its mark and the text it held. A page that writes none of its observations again, and finds
// none of them changed, ends the walk rather than reading the same page for
// ever.
func (e *Engine) rebuildDirty(ctx context.Context, p store.Partition, sc store.Scope, g claimGroup) (Result, error) {
	ctx, done := trace.Start(ctx, "rebuild what lost a fact")
	defer done()

	var out Result
	for {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		var dirty []store.Observation
		if err := e.store.Read(ctx, p, func(ctx context.Context, tx store.ReadTx) error {
			var err error
			dirty, err = tx.DirtyObservations(ctx, g.storeGroup(sc), e.callWidth())
			return err
		}); err != nil {
			return out, fmt.Errorf("read the observations that lost a fact: %w", err)
		}
		if len(dirty) == 0 {
			return out, nil
		}
		trace.Add(ctx, "dirty", len(dirty))
		built, changed, failed := e.rebuildPage(ctx, p, sc, dirty, &out)
		if failed != nil {
			return out, failed
		}
		if built == 0 && changed == 0 {
			// Every one of them was refused or failed. They stay dirty, and
			// the next pass reads them again.
			return out, nil
		}
	}
}

// rebuildPage writes again the observations of one page, together, and adds
// what it did to out. The calls run at one time, so each of them adds under a
// lock. It returns how many observations it wrote, how many lost another fact
// while their call was out, and the failure of an embedder, which fails the
// pass.
func (e *Engine) rebuildPage(ctx context.Context, p store.Partition, sc store.Scope, dirty []store.Observation, out *Result) (built, changed int, failed error) {
	var mu sync.Mutex
	var running sync.WaitGroup
	for _, o := range dirty {
		running.Add(1)
		go func(o store.Observation) {
			defer running.Done()
			var got RebuildResult
			calls, err := e.rebuildOne(ctx, p, sc, o, &got)
			mu.Lock()
			defer mu.Unlock()
			out.Calls += calls
			if errors.As(err, new(embeddingError)) {
				// An observation is written with its vectors or not at all.
				failed = errors.Join(failed, err)
				return
			}
			if errors.Is(err, store.ErrObservationChanged) {
				// The observation keeps its mark, and the walk reads it again.
				changed++
				trace.Add(ctx, "an observation lost a fact while it was written again", int(o.ID))
				return
			}
			if err != nil {
				// The observation keeps its mark, so the next pass reads it.
				out.Stale++
				trace.Add(ctx, "an observation was not written again", err.Error())
				return
			}
			built++
			// An observation that was written again in place, and one that
			// was replaced by the observations of what remains, were both
			// written again.
			out.Rebuilt += got.Written + got.Split
			out.Archived += got.Archived
			out.Split += got.Split
			out.Created += got.Created
			out.Restored += got.Restored
		}(o)
	}
	running.Wait()
	return built, changed, failed
}

// A RebuildResult is what writing one observation again did.
type RebuildResult struct {
	// Written is one where the observation was written again in place, and
	// Archived one where it lost its last fact and was archived.
	Written  int
	Archived int

	// Split is one where the facts that remain are about more than one thing,
	// and Created is how many observations that produced.
	Split   int
	Created int

	// Restored is how many facts the observation held that the rebuild wrote
	// into no text. They go back to the pending set.
	Restored int

	// Calls is how many calls it made to a model.
	Calls int
}

// rebuildOne writes one observation again from the facts that remain under it.
// An observation whose last fact was removed is archived instead: nothing
// remains to write it from.
//
// The call is an ordinary consolidation call over those facts. It is shown no
// observation and no existing fact, so it reads them as the new facts of a
// batch and writes the observations they hold. Nothing else about a rebuild is
// special, so the rules that decide what an observation covers are the rules
// that decided it the first time.
//
// One create is the observation written again, and it keeps its identity, so a
// conclusion that links to it still resolves. Several creates say that what
// remains is about more than one thing, so the observation is replaced by them.
// Either way, a fact that no create names goes back to the pending set.
func (e *Engine) rebuildOne(ctx context.Context, p store.Partition, sc store.Scope, o store.Observation, out *RebuildResult) (int, error) {
	var facts []store.Fact
	if len(o.Facts) > 0 {
		err := e.store.Read(ctx, p, func(ctx context.Context, tx store.ReadTx) error {
			var err error
			facts, err = tx.Facts(ctx, o.Facts)
			return err
		})
		if err != nil {
			return 0, fmt.Errorf("read the facts that remain under an observation: %w", err)
		}
	}
	if len(facts) == 0 {
		err := e.store.Write(ctx, p, func(ctx context.Context, tx store.WriteTx) error {
			return tx.DeleteObservations(ctx, []store.ObservationID{o.ID})
		})
		if err != nil {
			return 0, fmt.Errorf("archive an observation that lost its last fact: %w", err)
		}
		out.Archived++
		return 0, nil
	}

	req := modelmessages.Request{
		Instructions: consolidationInstructions,
		Guidance:     sc.ConsolidationInstructions,
		Class:        classForRequest(o.Class),
		Facts:        make([]modelmessages.Fact, len(facts)),
	}
	keys := newBatchKeys(len(facts))
	periods := make(factPeriods, len(facts))
	for i, f := range facts {
		key := newFactKey(i)
		keys.facts[key], keys.keyOf[f.ID] = f, key
		req.Facts[i] = factForRequest(key, f)
		periods[f.ID] = f.Period
	}

	res, err := e.askConsolidation(ctx, req)
	if err != nil {
		return 1, fmt.Errorf("write an observation again: %w", err)
	}
	writes := keys.openedObservations(ctx, res)
	if len(writes) == 0 {
		return 1, fmt.Errorf(
			"a call over the %d facts that remain under observation %d wrote no observation",
			len(facts), o.ID)
	}
	if err := e.embedTexts(ctx, p, writes); err != nil {
		return 1, err
	}

	// A fact that no create names is in no text the rebuild writes. It comes
	// out from under the observation, and it goes back to the pending set in
	// the same commit, so a later pass reads it again.
	took := make(map[store.FactID]bool, len(facts))
	for _, w := range writes {
		for _, id := range w.add {
			took[id] = true
		}
	}
	var orphans []store.FactID
	for _, f := range facts {
		if !took[f.ID] {
			orphans = append(orphans, f.ID)
		}
	}

	// The one create is this observation, written again. Its topic is the topic
	// it was created with, because a topic never changes.
	//
	// Every write below clears the mark with the count this rebuild read. A
	// fact removed while the call was out raised that count, so the write
	// fails and writes nothing that states what the removed fact stated.
	if len(writes) == 1 {
		w := writes[0]
		write := store.ObservationUpdate{
			ID:          o.ID,
			Text:        w.text,
			RemoveFacts: orphans,
			Period:      periods.cover(w.add),
			Tokens:      tokens.Estimate(w.text),
			Embeddings:  embeddingsToWrite(w.vector, w.extra),
		}
		err := e.store.Write(ctx, p, func(ctx context.Context, tx store.WriteTx) error {
			if err := tx.MarkRebuilt(ctx, o.ID, o.Removals); err != nil {
				return err
			}
			if err := tx.UpdateObservation(ctx, write); err != nil {
				return err
			}
			return tx.MarkPending(ctx, orphans)
		})
		if err != nil {
			return 1, fmt.Errorf("write an observation again: %w", err)
		}
		out.Restored += len(orphans)
		out.Written++
		return 1, nil
	}

	// Several creates split the observation. Each one carries its own topic,
	// and the observation they came out of goes.
	creates := make([]store.ObservationCreate, len(writes))
	for i, w := range writes {
		tokens := tokens.Estimate(w.text)
		creates[i] = store.ObservationCreate{
			Scope:      o.Scope,
			ScopeTag:   o.ScopeTag,
			Topic:      w.topic,
			Text:       w.text,
			Class:      o.Class,
			Facts:      w.add,
			Period:     periods.cover(w.add),
			Tokens:     tokens,
			Embeddings: embeddingsToWrite(w.vector, w.extra),
		}
	}
	err = e.store.Write(ctx, p, func(ctx context.Context, tx store.WriteTx) error {
		if err := tx.MarkRebuilt(ctx, o.ID, o.Removals); err != nil {
			return err
		}
		if err := tx.DeleteObservations(ctx, []store.ObservationID{o.ID}); err != nil {
			return err
		}
		for _, c := range creates {
			if _, err := tx.CreateObservation(ctx, c); err != nil {
				return err
			}
		}
		return tx.MarkPending(ctx, orphans)
	})
	if err != nil {
		return 1, fmt.Errorf("split an observation that lost a fact: %w", err)
	}
	out.Restored += len(orphans)
	out.Split++
	out.Created += len(creates)
	return 1, nil
}
