package consolidate

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/partite-ai/mnemonic/store"
	"github.com/partite-ai/mnemonic/trace"
)

// waveStandstill is how many waves in a row may consolidate no fact before the group
// gives up. A model that puts none of the facts it is given under an
// observation leaves them pending, and a wave that reads them again would
// otherwise run for as long as the store exists. The facts stay pending and the
// next pass reads them.
const waveStandstill = 8

// processPendingFactsOfGroup reads the facts that are pending in one group into a pool and
// drains it in waves. It returns what it did and how many facts it read.
//
// Every call reads the group from its oldest unread fact. A split or a merge
// returns facts to the pending set as the call runs, and those facts are below
// the cursor it reached, so a pass calls it again to read them.
//
// A wave holds as many batches as the width of a wave allows. It keeps apart the
// batches that hold facts near each other and runs the rest at one time, and it
// is a barrier: a batch of the next wave recalls what every batch of this one
// wrote, so the pass keeps that reading between waves and gives it up inside
// one.
//
// The facts of each batch are the ones nearest in meaning to the fact it seeds
// on, because a batch pays for its facts and for the observations each of them
// recalls. Facts about one thing recall the same observations, so the second
// fact of a batch about that thing costs its own tokens and nothing more, where
// a fact about something else brings a fresh set of observation texts.
//
// A wave of one batch reads its own writes, so that batch opens observations for
// the facts no observation matched in its own call. The batches of a wider wave
// do not read each other, and two of them about one thing would each open an
// observation for it, so a wider wave holds every create back and opens the
// observations of the whole wave together.
//
// Two batches of one wave can still write one observation, because a recall that
// ran before the wave cannot show what the wave writes. Each write reads the
// observations its plan changes again inside the transaction, and a batch whose
// observation moved writes nothing and is read again.
//
// The pool is topped back up as the group is spent, so a batch late in a group
// chooses from a full pool rather than from what the batches before it left.
func (e *Engine) processPendingFactsOfGroup(ctx context.Context, p store.Partition, sc store.Scope, g claimGroup, watermark store.FactID) (Result, int, error) {
	ctx, done := trace.Start(ctx, "waves")
	defer done()

	var out Result
	pool := e.newFactPool(p, g.storeGroup(sc), watermark)
	page, err := pool.fill(ctx)
	if err != nil || page == 0 {
		return out, page, err
	}
	hold := e.waveWidth > 1
	standstill := 0
	for len(pool.facts) > 0 {
		if err := ctx.Err(); err != nil {
			return out, page, err
		}
		if standstill >= waveStandstill {
			slog.Default().WarnContext(ctx,
				"mnemonic stopped a consolidation group whose waves consolidated nothing",
				slog.Int("waves", standstill),
				slog.String("partition", string(p)),
				slog.String("scope", string(sc.ID)))
			return out, page, nil
		}
		before := out.Facts
		wave, homeless, left, err := e.assembleWave(ctx, p, sc, g, pool, hold)
		if err != nil {
			return out, page, err
		}
		pool.facts = left
		if len(wave) == 0 && len(homeless) == 0 {
			return out, page, nil
		}

		out.Waves++
		got, answers, err := e.sendWaveConsolidateRequests(ctx, p, g, wave)
		out.add(got)
		if err != nil {
			return out, page, err
		}

		wrote, err := e.combineConsolidationActions(ctx, p, sc, answers, hold)
		if err != nil {
			return out, page, err
		}
		// The facts no observation matched never reached a call, and they can
		// only open one, so they go to the call that opens observations beside
		// the creates the wave held back. A wave of one batch holds neither.
		wrote.opens = append(wrote.opens, homeless...)

		// The facts the wave read: the ones its batches took, and the ones no
		// observation matched.
		read := append([]store.Fact{}, homeless...)
		for _, b := range wave {
			read = append(read, b.facts...)
		}
		got, err = e.finishWave(ctx, p, sc, g, wrote, read, pool.vectors)
		out.add(got)
		if err != nil {
			return out, page, err
		}
		if out.Facts > before {
			standstill = 0
		} else {
			standstill++
		}

		if _, err := pool.fill(ctx); err != nil {
			return out, page, err
		}
	}
	return out, page, nil
}

// assembleWave builds the batches of one wave from a pool, and returns the
// facts it did not take. It holds back the facts that no observation matched
// where hold is set, and takes them into their batch where it is not.
//
// The facts of each batch are chosen before any of them is assembled. A choice
// reads the vectors that are already in memory, and an assembly recalls the
// observations of every fact it walks, so a batch that cannot join this wave
// costs nothing here and is assembled when it does join one.
func (e *Engine) assembleWave(ctx context.Context, p store.Partition, sc store.Scope, g claimGroup, pool *factPool, hold bool) ([]*batch, []store.Fact, []store.Fact, error) {
	ctx, done := trace.Start(ctx, "assembleBatch a wave")
	defer done()

	groups, left := chooseWave(pool.facts, pool.vectors, e.waveWidth, e.batchLimit().facts)

	var wave []*batch
	var homeless []store.Fact
	for i, group := range groups {
		// A wave takes no more facts that no observation matched than one call
		// of the pass that opens observations reads. The batches of the wave
		// return creates of their own, so the pass is not held to one call.
		// What this bounds is a store that holds no observation yet, where
		// every fact matches none and nothing else stops a wave from taking
		// the whole pool into one pass.
		if len(homeless) >= e.creationBatch() {
			for _, rest := range groups[i:] {
				left = append(left, rest...)
			}
			break
		}
		b, none, rest, err := e.assembleBatch(ctx, p, sc, g, group, pool.vectors, e.batchLimit(), hold)
		if err != nil {
			return nil, nil, nil, err
		}
		homeless = append(homeless, none...)
		// The budget of a batch can stop it short of the facts it was given.
		// What it did not take waits for a later wave.
		left = append(left, rest...)
		if len(b.facts) == 0 {
			continue
		}
		wave = append(wave, b)
	}
	slices.SortFunc(left, func(a, b store.Fact) int { return cmp.Compare(a.ID, b.ID) })

	trace.Add(ctx, "batches", len(wave))
	trace.Add(ctx, "no observation", len(homeless))
	trace.Add(ctx, "held back", len(left))
	return wave, homeless, left, nil
}

// sendUnmatchedFactConsolidateRequests opens observations for the facts of one wave that no
// observation took: the facts no recall matched, and the facts of every create
// the batches of the wave were held back from making.
//
// The calls run one after another. Two facts about one thing in two calls would
// open one observation each, which is what this pass is for, so the facts are
// ordered by meaning first and each call reads what the calls before it wrote.
// The vectors are the ones the pool of the wave read with its facts.
func (e *Engine) sendUnmatchedFactConsolidateRequests(ctx context.Context, p store.Partition, sc store.Scope, g claimGroup, facts []store.Fact, vectors map[store.FactID]store.Embedding) (out Result, actions observationActionSet, err error) {
	if len(facts) == 0 {
		return out, nil, nil
	}
	ctx, done := trace.Start(ctx, "open observations")
	defer done()
	trace.Add(ctx, "facts", len(facts))

	at := time.Now()
	defer func() { out.OpenTime = time.Since(at) }()

	// The observations this pass has opened. A call reads the set and names
	// what it changes by the number of it, so an observation keeps its name
	// however many calls the pass takes and whatever the calls before it took
	// out of the set.
	drafts := newDraftObservationSet()
	for len(facts) > 0 {
		if err := ctx.Err(); err != nil {
			return out, nil, err
		}
		facts = nearestFirst(facts, vectors)
		take := min(e.creationBatch(), len(facts))
		b := e.batchWithDrafts(sc, g, facts[:take], drafts)
		facts = facts[take:]

		got, answers, err := e.sendBatchConsolidateRequest(ctx, p, g, b)
		out.add(got)
		out.OpenBatches++
		out.OpenFacts += take
		if err != nil {
			return out, nil, err
		}
		for _, r := range answers {
			out.Duplicates += drafts.applyConsolidationActions(ctx, b.opening, r.actions)
			out.Failed += len(r.failed)
		}
	}
	trace.Add(ctx, "drafts", len(drafts.held))
	return out, observationActionsForDrafts(drafts), nil
}

// A waveConsolidationResult is what writing one wave came to.
type waveConsolidationResult struct {
	out Result

	// opens are the facts that need a call that opens observations: the facts
	// of every create the wave held back.
	opens []store.Fact

	// groups are the observations that more than one batch asked to change.
	groups []conflictGroup

	// pending is what the wave will do. Nothing of it is done until the whole
	// wave is decided: a split rewrites it, a near duplicate folds one part of
	// it into another, and one transaction applies what is left.
	pending observationActionSet
}

// combineConsolidationActions reconciles the answers of one wave and writes what no two of them
// contend for.
//
// It holds every create back when hold is set, because two batches that never
// read each other's writes would each open an observation for one thing. Their
// facts go to one call that opens observations for the whole wave.
//
// It then finds the observations that more than one batch asked to change. Every
// action on such an observation is dropped, whichever batch asked for it, and
// the observation goes to a call of its own with the facts that asked. What is
// left touches no observation twice, so it is written with no further check.
func (e *Engine) combineConsolidationActions(ctx context.Context, p store.Partition, sc store.Scope, answers []batchAnswer, hold bool) (waveConsolidationResult, error) {
	ctx, done := trace.Start(ctx, "write a wave")
	defer done()

	var got waveConsolidationResult
	held := make(map[store.FactID]bool)

	// The observations each batch asked to change, and the merges that hold two
	// of them together.
	asked := make(map[store.ObservationID]map[int]bool)
	link := newLinks()
	for i, r := range answers {
		for _, a := range r.actions {
			if hold && a.namesUnwrittenObservation() {
				if !held[a.pendingFact().ID] {
					held[a.pendingFact().ID] = true
					got.opens = append(got.opens, a.pendingFact())
				}
				continue
			}
			ids := a.changedObservations()
			for _, id := range ids {
				if asked[id] == nil {
					asked[id] = make(map[int]bool)
				}
				asked[id][i] = true
				link.join(ids[0], id)
			}
		}
	}

	// An observation that two batches asked to change is conflictGroup, and so is
	// every observation a merge holds together with it.
	fought := make(map[store.ObservationID]bool)
	for id, batches := range asked {
		if len(batches) > 1 {
			fought[link.root(id)] = true
		}
	}
	inGroup := func(a consolidationAction) bool {
		for _, id := range a.changedObservations() {
			if fought[link.root(id)] {
				return true
			}
		}
		return false
	}

	// The facts of every dropped action, under the set they contend in.
	facts := make(map[store.ObservationID][]store.Fact)
	seen := make(map[store.ObservationID]map[store.FactID]bool)
	for _, r := range answers {
		for _, a := range r.actions {
			if hold && a.namesUnwrittenObservation() {
				continue
			}
			if !inGroup(a) {
				continue
			}
			root := link.root(a.changedObservations()[0])
			if seen[root] == nil {
				seen[root] = make(map[store.FactID]bool)
			}
			if seen[root][a.pendingFact().ID] {
				continue
			}
			seen[root][a.pendingFact().ID] = true
			facts[root] = append(facts[root], a.pendingFact())
		}
	}
	members := make(map[store.ObservationID][]store.ObservationID)
	for id := range asked {
		root := link.root(id)
		if fought[root] {
			members[root] = append(members[root], id)
		}
	}
	for root, ids := range members {
		slices.Sort(ids)
		got.groups = append(got.groups, conflictGroup{observations: ids, facts: facts[root]})
	}
	slices.SortFunc(got.groups, func(a, b conflictGroup) int {
		return int(a.observations[0] - b.observations[0])
	})
	trace.Add(ctx, "conflictGroup", len(got.groups))
	trace.Add(ctx, "held back", len(got.opens))

	// What is left is written. The answers of two batches never name one
	// observation here, so the plans of them are made and written apart.
	for _, r := range answers {
		keep := make(consolidationActionSet, 0, len(r.actions))
		for _, a := range r.actions {
			if hold && a.namesUnwrittenObservation() {
				continue
			}
			if inGroup(a) {
				continue
			}
			keep = append(keep, a)
		}
		plan, err := e.planWrites(ctx, p, sc, r.batch, keep)
		if err != nil {
			return got, err
		}
		plan.failed = append(plan.failed, r.failed...)

		got.pending = append(got.pending, plan.actions...)
		got.out.Duplicates += plan.duplicates
		got.out.Failed += len(plan.failed)
		got.out.Calls += plan.calls
	}
	return got, nil
}

// A conflictGroup is one set of observations that more than one batch of a wave
// asked to change, and the facts whose actions asked.
//
// The observations of one conflictGroup set are decided again together, by a call
// that reads those observations as they now stand and the facts that asked to
// change them. A merge holds its observations in one set, because an answer
// that folds one into another has read both.
type conflictGroup struct {
	observations []store.ObservationID
	facts        []store.Fact
}

// resolveContended decides the observations of one conflictGroup set again.
//
// The call reads those observations as they now stand and the facts that asked
// to change them, and it reads nothing else. Every one of those facts already
// matched one of those observations, so a recall would return what the call
// already holds.
func (e *Engine) resolveContended(ctx context.Context, p store.Partition, sc store.Scope, g claimGroup, c conflictGroup) (Result, []store.Fact, observationActionSet, error) {
	var out Result
	ctx, done := trace.Start(ctx, "resolve conflictGroup observations")
	defer done()
	trace.Add(ctx, "observations", len(c.observations))
	trace.Add(ctx, "facts", len(c.facts))

	var held []store.Observation
	err := e.store.Read(ctx, p, func(ctx context.Context, tx store.ReadTx) error {
		var err error
		held, err = tx.Observations(ctx, c.observations)
		return err
	})
	if err != nil {
		return out, nil, nil, fmt.Errorf("read the observations of a conflictGroup set: %w", err)
	}
	if len(held) == 0 || len(c.facts) == 0 {
		return out, nil, nil, nil
	}

	shown := make([]*batchRecall, 0, len(held))
	for _, o := range held {
		shown = append(shown, &batchRecall{
			id: o.ID, topic: o.Topic, text: o.Text,
			period: o.Period, facts: o.Facts,
			tokens: o.Tokens,
		})
	}
	b := e.batchOf(sc, g, c.facts, shown)

	got, answers, err := e.sendBatchConsolidateRequest(ctx, p, g, b)
	out.add(got)
	if err != nil {
		return out, nil, nil, err
	}
	// Nothing runs beside this call, so nothing can contend with it. Its
	// creates are held back all the same, so that every observation of a wave
	// is opened by the one call that opens them.
	wrote, err := e.combineConsolidationActions(ctx, p, sc, answers, true)
	out.add(wrote.out)
	return out, wrote.opens, wrote.pending, err
}

// A links holds the observations that a merge names together, so that the
// conflictGroup ones are found as a set.
type links struct {
	up map[store.ObservationID]store.ObservationID
}

func newLinks() *links { return &links{up: make(map[store.ObservationID]store.ObservationID)} }

func (l *links) root(x store.ObservationID) store.ObservationID {
	for {
		up, held := l.up[x]
		if !held || up == x {
			return x
		}
		l.up[x] = l.up[up]
		x = up
	}
}

func (l *links) join(a, b store.ObservationID) {
	ra, rb := l.root(a), l.root(b)
	if ra != rb {
		l.up[ra] = rb
	}
}

// finishWave completes one wave.
//
// It opens the observations the wave held back and decides the sets that more
// than one batch conflictGroup for, together, because the records those calls read
// are read by no other one of them.
//
// Nothing of the wave is written until all of that is done. What the wave
// writes is then split, embedded, folded and applied in one transaction, so an
// observation that a split takes apart is never written whole and one that a
// near duplicate folds away is never written at all.
func (e *Engine) finishWave(ctx context.Context, p store.Partition, sc store.Scope, g claimGroup, wrote waveConsolidationResult, read []store.Fact, vectors map[store.FactID]store.Embedding) (Result, error) {
	out := wrote.out
	pending := wrote.pending
	opens := wrote.opens

	if len(wrote.groups) > 0 {
		at := time.Now()
		var mu sync.Mutex
		var failed error
		var running sync.WaitGroup
		for _, c := range wrote.groups {
			running.Add(1)
			go func(c conflictGroup) {
				defer running.Done()
				got, more, wrote, err := e.resolveContended(ctx, p, sc, g, c)
				mu.Lock()
				defer mu.Unlock()
				out.add(got)
				opens = append(opens, more...)
				pending = append(pending, wrote...)
				if err != nil {
					failed = errors.Join(failed, err)
				}
			}(c)
		}
		running.Wait()
		out.ContendTime += time.Since(at)
		if failed != nil {
			return out, failed
		}
	}

	// The facts that no observation took open one now, beside the facts of
	// every other batch of the wave, so two facts about one thing open one
	// observation between them rather than one each.
	if len(opens) > 0 {
		got, made, err := e.sendUnmatchedFactConsolidateRequests(ctx, p, sc, g, opens, vectors)
		out.add(got)
		pending = append(pending, made...)
		if err != nil {
			return out, err
		}
	}
	out, actions, consolidated, toPending, err := e.finishObservationActions(ctx, p, sc, g, out, pending, read)
	if err != nil {
		return out, err
	}
	return out, e.writeObservations(ctx, p, sc, g, actions, consolidated, toPending)
}
