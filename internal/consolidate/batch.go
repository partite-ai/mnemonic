package consolidate

import (
	"context"
	"fmt"
	"math"
	"strconv"

	"github.com/partite-ai/mnemonic/internal/consolidate/modelmessages"
	"github.com/partite-ai/mnemonic/internal/recall"
	"github.com/partite-ai/mnemonic/store"
	"github.com/partite-ai/mnemonic/trace"
)

// observationBudget is the token budget of the recall that finds the
// observations that one fact might belong to.
//
// It has to hold several of them. An observation runs to hundreds of tokens, so
// a budget that fits one puts a single candidate in front of the model whatever
// its topic, and the answer is then either that observation or nothing.
const observationBudget = 2000

// A batchRecall is one observation that the recall of a batch returned, with
// what the batch needs of it.
type batchRecall struct {
	id     store.ObservationID
	topic  string
	text   string
	period store.TimeRange
	facts  []store.FactID

	// tokens is what the text of the observation costs against the budget of a
	// batch, as the estimate measured it when the text was written.
	tokens int
}

// A batch is one consolidation call, assembled: the pending facts it reads, the
// request it makes, and what each key of that request names.
type batch struct {
	// facts are the pending facts this batch takes. They are the front of the
	// group it was assembled from, so what is left is what follows them.
	facts []store.Fact

	req  modelmessages.Request
	keys *batchKeys

	// tokens is what the variable part of the request comes to: the new facts,
	// the observations, and the facts under those observations. The
	// instructions are the same on every call and a service that caches a
	// prompt reads them from the cache, so they are left out.
	tokens int

	// oversized marks a batch whose first fact brought more than the budget
	// allows on its own.
	oversized bool

	// shown are the observations the batch was built with, and built marks a
	// batch that was built rather than assembled. A batch that no recall
	// produced is split into batches built the same way.
	shown []*batchRecall
	built bool

	// opening names the observations of a working set that this call reads,
	// under the key it reads each of them by. They are not observations of the
	// store: an action on one changes what a pass will open rather than a row
	// that is there.
	opening map[string]int
}

// A batchLimit is how far a batch grows: what its variable part may come to in
// tokens, and how many pending facts it may read. A batch stops at whichever it
// reaches first, and the zero limit takes every fact it is given.
type batchLimit struct {
	tokens int
	facts  int
}

// batchLimit returns the limit that an engine assembles a batch under.
func (e *Engine) batchLimit() batchLimit {
	return batchLimit{tokens: e.batchTokens, facts: e.batchFacts}
}

// allows reports whether a batch can take a fact that costs this much.
//
// The first fact of a batch always goes in. Its observations and their facts
// can come to more than the budget on their own, and a call that read half of
// what a fact matched would write a duplicate of the half it did not read, so
// an oversized batch is the better of the two.
func (l batchLimit) allows(b *batch, cost int) bool {
	if len(b.facts) == 0 {
		return true
	}
	if l.facts > 0 && len(b.facts) >= l.facts {
		return false
	}
	return l.tokens <= 0 || b.tokens+cost <= l.tokens
}

// room returns how many more facts a batch may take, and at least one. A limit
// that sets no count of facts leaves room for as many as a batch is given.
func (l batchLimit) room(b *batch) int {
	if l.facts <= 0 {
		return math.MaxInt
	}
	return max(l.facts-len(b.facts), 1)
}

// assembleBatch builds one call from the front of a group of pending facts.
//
// It takes a fact, recalls the observations that fact belongs to, reads the
// facts under them, and prices what all of that adds to the batch. A fact whose
// material does not fit is left for the next batch, and the walk stops there:
// the material of a fact costs a recall and a read to find, so looking past it
// for a smaller one would pay that price for facts this batch cannot hold
// anyway.
//
// The cost of a fact is what it adds and not what it matched. Two facts about
// one person recall one observation, and the second of them pays for its own
// text and nothing else, so a batch grows widest over the facts that belong
// together.
//
// A recall that fails fails the whole batch. An empty result would hide the
// observation that matches from the model, which would then write a duplicate.
//
// When holdEmpty is set, a fact that no observation matched is left out of the
// batch and returned beside it. Such a fact can only open an observation, and
// the pass at the end of a wave opens one for every fact of the wave together,
// so a call here would decide nothing that call does not decide better.
//
// It returns the batch, the facts no observation matched, and the facts of
// pending it did not reach.
func (e *Engine) assembleBatch(ctx context.Context, p store.Partition, sc store.Scope, g claimGroup, pending []store.Fact, vectors map[store.FactID]store.Embedding, limit batchLimit, holdEmpty bool) (*batch, []store.Fact, []store.Fact, error) {
	ctx, done := trace.Start(ctx, "assembleBatch")
	defer done()

	b := &batch{
		keys: newBatchKeys(len(pending)),
		req: modelmessages.Request{
			Instructions: consolidationInstructions,
			Guidance:     sc.ConsolidationInstructions,
			Class:        classForRequest(g.class),
		},
	}
	// The walk reads the store and calls nothing that leaves the process, so
	// it runs in one read transaction. The vectors are the ones the pool read
	// with its facts, and the holders of every pending fact are read first.
	var homeless []store.Fact
	at := len(pending)
	err := e.store.Read(ctx, p, func(ctx context.Context, tx store.ReadTx) error {
		ids := make([]store.FactID, len(pending))
		for i, f := range pending {
			ids[i] = f.ID
		}
		holders, err := tx.ObservationsOfFacts(ctx, ids)
		if err != nil {
			return fmt.Errorf("read the observations that hold the facts of a batch: %w", err)
		}

		// The facts are searched a group at a time, and the rows of what a
		// group found are read at one time. A group holds no more facts than
		// the batch has room for, so a walk that stops early has searched few
		// facts it does not take.
		rows := make(map[store.ObservationID]store.Observation)
		for next := 0; next < len(pending); {
			group := pending[next:]
			if room := limit.room(b); room < len(group) {
				group = group[:room]
			}
			kept, err := e.searchGroup(ctx, tx, g, group, vectors, holders, rows)
			if err != nil {
				return err
			}
			for i, f := range group {
				held := b.keys.observationsToAdd(kept[i], rows, holders[f.ID])
				if holdEmpty && len(held) == 0 {
					homeless = append(homeless, f)
					continue
				}
				cost := f.Tokens
				for _, o := range held {
					cost += o.tokens
				}
				if !limit.allows(b, cost) {
					at = next + i
					return nil
				}
				b.take(f, held, cost)
			}
			next += len(group)
		}
		return nil
	})
	if err != nil {
		return nil, nil, nil, err
	}
	if limit.tokens > 0 && b.tokens > limit.tokens {
		b.oversized = true
	}
	trace.Add(ctx, "facts", len(b.facts))
	trace.Add(ctx, "no observation", len(homeless))
	trace.Add(ctx, "tokens", b.tokens)
	return b, homeless, pending[at:], nil
}

// take puts a fact and its material in the batch, and gives each of them a key.
func (b *batch) take(f store.Fact, held []*batchRecall, cost int) {
	key := newFactKey(len(b.req.Facts))
	b.keys.facts[key], b.keys.keyOf[f.ID] = f, key
	b.req.Facts = append(b.req.Facts, factForRequest(key, f))
	b.facts = append(b.facts, f)

	for _, o := range held {
		key := "O" + strconv.Itoa(len(b.req.Observations)+1)
		b.keys.observations[key], b.keys.byID[o.id] = o, o
		b.req.Observations = append(b.req.Observations, modelmessages.Observation{
			Key:   key,
			Topic: o.topic,
			Text:  o.text,
			Start: o.period.Start,
			End:   o.period.End,
		})
	}
	b.tokens += cost
}

// batchOf builds a call over the facts and the observations given, with no
// recall of its own.
//
// It is how the two calls at the end of a wave are made. The call that opens
// observations reads facts and no observation, because every fact of it was put
// against the observations its own batch recalled and none of them matched. The
// call that decides a conflictGroup set reads that set and the facts that asked to
// change it, because those facts already matched those observations.
func (e *Engine) batchOf(sc store.Scope, g claimGroup, facts []store.Fact, shown []*batchRecall) *batch {
	b := &batch{
		built: true,
		shown: shown,
		keys:  newBatchKeys(len(facts)),
		req: modelmessages.Request{
			Instructions: consolidationInstructions,
			Guidance:     sc.ConsolidationInstructions,
			Class:        classForRequest(g.class),
		},
	}
	for i, f := range facts {
		cost := f.Tokens
		if i == 0 {
			for _, o := range shown {
				cost += o.tokens
			}
			b.take(f, shown, cost)
			continue
		}
		b.take(f, nil, cost)
	}
	return b
}

// batchWithDrafts builds one call of the pass that opens observations: the facts
// it reads, and the observations the pass has opened so far.
//
// It reads no observation of the store, because every fact of it was put
// against those already and none of them matched. It reads what the calls
// before it opened, so two facts about one thing open one observation between
// them however many calls the pass takes.
func (e *Engine) batchWithDrafts(sc store.Scope, g claimGroup, facts []store.Fact, s *draftObservationSet) *batch {
	b := e.batchOf(sc, g, facts, nil)
	b.opening = make(map[string]int, len(s.held))
	for _, at := range s.order() {
		held := s.held[at]
		key := draftObservationKey(at)
		b.opening[key] = at
		b.req.Observations = append(b.req.Observations, modelmessages.Observation{
			Key:   key,
			Topic: held.topic,
			Text:  held.text,
			Start: held.period.Start,
			End:   held.period.End,
		})
	}
	return b
}

// searchGroup runs the search of each fact of a group, and returns for each fact
// the observations that its search found, as many as the budget of a recall
// holds. It reads the rows of those observations, and of the observations that
// hold the facts, into rows. An observation whose row rows holds already is not
// read again, and an observation that no budget kept is not read at all.
//
// The search reads the observations of each fact's own scope tag and class. An
// observation has one class, so a match in the other class does not count. It
// reads the observations under one fact as well, which a recall of an
// application leaves out: see [recallMinFacts].
func (e *Engine) searchGroup(ctx context.Context, tx store.ReadTx, g claimGroup, group []store.Fact, vectors map[store.FactID]store.Embedding, holders map[store.FactID][]store.ObservationID, rows map[store.ObservationID]store.Observation) ([][]store.ObservationID, error) {
	kept := make([][]store.ObservationID, len(group))
	var missing []store.ObservationID
	asked := make(map[store.ObservationID]bool)
	need := func(id store.ObservationID) {
		if _, held := rows[id]; held || asked[id] {
			return
		}
		asked[id] = true
		missing = append(missing, id)
	}
	for i, f := range group {
		found, err := e.recall.Run(ctx, tx, recall.ObservationSearch(f.Text, vectors[f.ID], g.tag, g.class))
		if err != nil {
			return nil, fmt.Errorf("recall the observations of a fact: %w", err)
		}
		kept[i] = e.recall.Observations(ctx, found, observationBudget)
		for _, id := range kept[i] {
			need(id)
		}
		for _, id := range holders[f.ID] {
			need(id)
		}
	}
	if len(missing) == 0 {
		return kept, nil
	}
	read, err := tx.Observations(ctx, missing)
	if err != nil {
		return nil, fmt.Errorf("read the observations of a batch: %w", err)
	}
	for _, o := range read {
		rows[o.ID] = o
	}
	return kept, nil
}

// newBatchRecall returns an observation as a batch holds it.
func newBatchRecall(o store.Observation) *batchRecall {
	return &batchRecall{
		id: o.ID, topic: o.Topic, text: o.Text,
		period: o.Period, facts: o.Facts, tokens: o.Tokens,
	}
}

// The keys of the facts of one call. A new fact of the batch starts with F and
// a fact that is already under an observation starts with E, so an answer that
// names a key says which of the two it means.
func newFactKey(at int) string      { return "F" + strconv.Itoa(at+1) }
func existingFactKey(at int) string { return "E" + strconv.Itoa(at+1) }

// factForRequest turns a stored fact into the one a call reads.
func factForRequest(key string, f store.Fact) modelmessages.Fact {
	return modelmessages.Fact{
		Key:      key,
		Text:     f.Text,
		Origin:   originForRequest(f.Origin),
		Observed: f.ObservedAt,
		Start:    f.Period.Start,
		End:      f.Period.End,
	}
}

func classForRequest(c store.Class) modelmessages.Class {
	if c == store.ClassExperience {
		return modelmessages.ClassExperience
	}
	return modelmessages.ClassWorld
}

func originForRequest(o store.Origin) modelmessages.Origin {
	if o == store.OriginStated {
		return modelmessages.OriginStated
	}
	return modelmessages.OriginInferred
}
