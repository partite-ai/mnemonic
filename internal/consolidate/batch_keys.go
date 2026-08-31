package consolidate

import (
	"context"

	"github.com/partite-ai/mnemonic/internal/consolidate/modelmessages"
	"github.com/partite-ai/mnemonic/store"
	"github.com/partite-ai/mnemonic/trace"
)

// A batchKeys names the records of one call, and reads an answer back into
// them. A model states a key, and mnemonic holds what each key names.
type batchKeys struct {
	// facts holds every fact of the call under its key: the new facts of the
	// batch, and the facts under the observations that came back. A create and
	// an update can name either kind, because an observation that a response
	// deletes has to have its facts taken over by another one.
	facts map[string]store.Fact
	keyOf map[store.FactID]string

	observations map[string]*batchRecall
	byID         map[store.ObservationID]*batchRecall
}

func newBatchKeys(size int) *batchKeys {
	return &batchKeys{
		facts:        make(map[string]store.Fact, size),
		keyOf:        make(map[store.FactID]string, size),
		observations: make(map[string]*batchRecall),
		byID:         make(map[store.ObservationID]*batchRecall),
	}
}

// readConsolidationActions returns what one answer asked for, in the order it asked.
//
// It reads the keys of the answer into the records they name, and it drops an
// action that names a record the call was not shown. Nothing else about an
// action is decided here: an edit keeps its anchors, and a merge keeps the
// observations it folds.
//
// The actions of one fact are kept together. A fact whose actions cannot all be
// made writes none of them, and the fact is still pending.
func (keys *batchKeys) readConsolidationActions(ctx context.Context, opening map[string]int, res modelmessages.Response) (consolidationActionSet, []store.FactID) {
	var out consolidationActionSet
	var failed []store.FactID

	// The keys of the observations that no row holds: the ones a pass has
	// opened, and the ones this answer opens.
	unwritten := make(map[string]bool, len(opening))
	for key := range opening {
		unwritten[key] = true
	}
	for _, d := range res.Dispositions {
		for _, a := range d.Actions {
			if a.Kind == modelmessages.ActionCreate {
				unwritten[a.Observation] = true
			}
		}
	}

	for _, d := range res.Dispositions {
		fact, held := keys.facts[d.Fact]
		if !held {
			continue
		}
		read := make(consolidationActionSet, 0, len(d.Actions))
		ok := true
		for _, a := range d.Actions {
			got, made := keys.readConsolidationAction(ctx, unwritten, fact, a)
			if !made {
				ok = false
				break
			}
			read = append(read, got)
		}
		if !ok {
			failed = append(failed, fact.ID)
			trace.Add(ctx, "a fact whose actions could not be read", int64(fact.ID))
			continue
		}
		out = append(out, read...)
	}
	return out, failed
}

// readConsolidationAction reads one action of an answer. It reports whether the records the
// action names are records the call was shown.
func (keys *batchKeys) readConsolidationAction(ctx context.Context, unwritten map[string]bool, fact store.Fact, a modelmessages.Action) (consolidationAction, bool) {
	from := actionFact{fact: fact}
	if a.Kind == modelmessages.ActionCreate {
		return createObservation{actionFact: from, key: a.Observation,
			topic: a.Topic, text: a.Text}, true
	}

	// An action on an observation that no row holds is named by its key, and
	// the key is what holds the action and the observation together.
	if unwritten[a.Observation] {
		switch a.Kind {
		case modelmessages.ActionEdit:
			return editDraftObservation{actionFact: from, key: a.Observation, edits: a.Edits}, true
		case modelmessages.ActionMerge:
			folds, byKey, ok := keys.foldsOf(ctx, unwritten, a)
			if !ok {
				return nil, false
			}
			return mergeOpenedObservations{actionFact: from, key: a.Observation,
				text: a.Text, folds: folds, foldKeys: byKey}, true
		}
		return nil, false
	}

	shown, held := keys.observations[a.Observation]
	if !held {
		trace.Add(ctx, "an action on an observation the call was not shown", a.Observation)
		return nil, false
	}
	switch a.Kind {
	case modelmessages.ActionEdit:
		return editObservation{actionFact: from, on: shown.id, edits: a.Edits}, true
	case modelmessages.ActionMerge:
		folds, byKey, ok := keys.foldsOf(ctx, unwritten, a)
		if !ok {
			return nil, false
		}
		return mergeObservations{actionFact: from, target: shown.id,
			text: a.Text, folds: folds, foldKeys: byKey}, true
	}
	return nil, false
}

// foldsOf returns the observations a merge ends: the ones of the store by
// identity, and the ones no row holds by key. It reports whether the call was
// shown each of them.
func (keys *batchKeys) foldsOf(ctx context.Context, unwritten map[string]bool, a modelmessages.Action) ([]store.ObservationID, []string, bool) {
	ids := make([]store.ObservationID, 0, len(a.Merged))
	var byKey []string
	for _, key := range a.Merged {
		if unwritten[key] {
			byKey = append(byKey, key)
			continue
		}
		gone, held := keys.observations[key]
		if !held {
			trace.Add(ctx, "a merge of an observation the call was not shown", key)
			return nil, nil, false
		}
		ids = append(ids, gone.id)
	}
	return ids, byKey, true
}

// openedObservations returns the observations that an answer opened, for a
// call that was shown none. A rebuild reads the facts that remain under one
// observation and nothing else, so every write its answer makes opens an
// observation.
func (keys *batchKeys) openedObservations(ctx context.Context, res modelmessages.Response) []*answerObservation {
	var plan writePlan
	actions, _ := keys.readConsolidationActions(ctx, nil, res)
	answer := &consolidationAnswer{keys: keys, deletedObservations: make(map[store.ObservationID]bool)}
	answer.applyConsolidationActions(ctx, actions, &plan)
	var out []*answerObservation
	for _, held := range answer.observations() {
		if held.target == 0 {
			out = append(out, held)
		}
	}
	return out
}

// observationsToAdd returns the observations one pending fact would add to a
// batch: the ones its search kept, that the batch does not hold. It reads the
// rows the search of its group read, and nothing of the store.
//
// The observations that already hold the fact go in beside what the recall
// returned. A fact is pending again when the observation it was under was split
// or merged away, and it can be under an observation still: a call that did not
// read that observation would write what it already says a second time.
func (k *batchKeys) observationsToAdd(kept []store.ObservationID, rows map[store.ObservationID]store.Observation, holding []store.ObservationID) []*batchRecall {
	var held []*batchRecall
	fromRecall := make(map[store.ObservationID]bool)
	for _, id := range kept {
		fromRecall[id] = true
		if _, have := k.byID[id]; have {
			continue
		}
		if o, ok := rows[id]; ok {
			held = append(held, newBatchRecall(o))
		}
	}
	for _, id := range holding {
		if fromRecall[id] {
			continue
		}
		if _, have := k.byID[id]; have {
			continue
		}
		if o, ok := rows[id]; ok {
			held = append(held, newBatchRecall(o))
		}
	}
	return held
}

// sameText returns the observation that the call was shown whose text a new one
// repeats, and nil when no observation holds that text.
func (k *batchKeys) sameText(text string) *batchRecall {
	for _, held := range k.observations {
		if held.text == text {
			return held
		}
	}
	return nil
}
