package consolidate

import (
	"context"

	"github.com/partite-ai/mnemonic/internal/consolidate/modelmessages"
	"github.com/partite-ai/mnemonic/store"
	"github.com/partite-ai/mnemonic/trace"
)

// A consolidationAction is an action a model picked to consolidate a fact,
// in the terms it asked for it.
//
// consolidationActions are not applied directly to the database state: they
// are instead collected by the wave, and reconciled against actions taken
// by other batches.
//
// There is one of these for each action a model choose to apply to a fact.
type consolidationAction interface {
	// pendingFact returns the pending fact whose reading produced the action.
	pendingFact() store.Fact

	// changedObservations returns the observations of the store that the action changes.
	// Two batches of one wave that change one observation contend for it, and
	// every action on it is decided again.
	changedObservations() []store.ObservationID

	// namesUnwrittenObservation reports whether the action is about an observation
	// that does not yet exist in the database. A wave holds those back and makes them
	// again in one call, so that there is an opportunity for a single observation to
	// be created from all facts that do not merge into a single observation.
	namesUnwrittenObservation() bool

	// applyToAnswer applies the action against what an answer has written so far. It
	// reports whether the action could be applied, and the fact was marked as a duplicate.
	applyToAnswer(ctx context.Context, answer *consolidationAnswer) (made, duplicate bool)

	// applyToDrafts applies the action against the draft observations. Every
	// observation such a call reads is one of those, so an action on one of the
	// store reaches none of them and makes nothing.
	applyToDrafts(ctx context.Context, c *draftKeys) (made, duplicate bool)
}

// actionFact holds the fact that every action carries.
type actionFact struct{ fact store.Fact }

func (a actionFact) pendingFact() store.Fact { return a.fact }

// createObservation is a request to create a new observation.
type createObservation struct {
	actionFact
	key   string
	topic string
	text  string
}

func (createObservation) changedObservations() []store.ObservationID { return nil }
func (createObservation) namesUnwrittenObservation() bool            { return true }

// editObservation changes the text of an existing observation in place.
type editObservation struct {
	actionFact
	on    store.ObservationID
	edits modelmessages.EditSet
}

func (a editObservation) changedObservations() []store.ObservationID {
	return []store.ObservationID{a.on}
}
func (editObservation) namesUnwrittenObservation() bool { return false }

// editDraftObservation changes a draft observation.
type editDraftObservation struct {
	actionFact
	key   string
	edits modelmessages.EditSet
}

func (editDraftObservation) changedObservations() []store.ObservationID { return nil }
func (editDraftObservation) namesUnwrittenObservation() bool            { return true }

// mergeObservations merges one or more draft or existing observations into a target observation.
type mergeObservations struct {
	actionFact
	target store.ObservationID
	text   string

	// folds are the existing observations that are to be merged into the target operation,
	// and foldKeys are the draft observations that are to be merged into the target operation.
	folds    []store.ObservationID
	foldKeys []string
}

func (a mergeObservations) changedObservations() []store.ObservationID {
	out := make([]store.ObservationID, 0, len(a.folds)+1)
	out = append(out, a.target)
	return append(out, a.folds...)
}
func (mergeObservations) namesUnwrittenObservation() bool { return false }

// mergeOpenedObservations merges one or more draft or existing observations into a target draft observation
type mergeOpenedObservations struct {
	actionFact
	key  string
	text string

	folds    []store.ObservationID
	foldKeys []string
}

func (a mergeOpenedObservations) changedObservations() []store.ObservationID { return a.folds }
func (mergeOpenedObservations) namesUnwrittenObservation() bool              { return true }

// A consolidationActionSet is what one model answer asked for, in the order it asked.
type consolidationActionSet []consolidationAction

// A create opens an observation of the set, and the key names it for the rest
// of the answer.
func (a createObservation) applyToDrafts(ctx context.Context, c *draftKeys) (made, duplicate bool) {
	c.made[a.key] = c.drafts.add(&draftObservation{
		topic: a.topic, text: a.text,
		facts: []store.FactID{a.fact.ID}, period: a.fact.Period,
	})
	return true, false
}

func (a createObservation) applyToAnswer(ctx context.Context, answer *consolidationAnswer) (made, duplicate bool) {
	held := answer.createObservation(a.key, a.topic, a.text)
	held.addFacts(a.fact.ID)
	return true, false
}

func (a editDraftObservation) applyToDrafts(ctx context.Context, c *draftKeys) (made, duplicate bool) {
	held, ok := c.at(a.key)
	if !ok {
		trace.Add(ctx, "an edit of an observation the call was not shown", a.key)
		return false, false
	}
	return held.edit(ctx, a.edits, a.fact)
}

func (a editDraftObservation) applyToAnswer(ctx context.Context, answer *consolidationAnswer) (made, duplicate bool) {
	held, ok := answer.createdObservations[a.key]
	if !ok {
		trace.Add(ctx, "an edit of an observation the answer has not opened", a.key)
		return false, false
	}
	return held.edit(ctx, a.edits, a.fact)
}

func (a editObservation) applyToAnswer(ctx context.Context, answer *consolidationAnswer) (made, duplicate bool) {
	held := answer.observationByID(ctx, a.on)
	if held == nil {
		return false, false
	}
	return held.edit(ctx, a.edits, a.fact)
}

// An observation of the store reaches no call that opens observations.
func (a editObservation) applyToDrafts(ctx context.Context, c *draftKeys) (made, duplicate bool) {
	return false, false
}

// A merge of draft observations deletes the folded observations and creates a new one
func (a mergeOpenedObservations) applyToDrafts(ctx context.Context, c *draftKeys) (made, duplicate bool) {
	held := &draftObservation{
		topic: "", text: a.text,
		facts: []store.FactID{a.fact.ID}, period: a.fact.Period,
	}
	ended := 0
	for _, key := range append([]string{a.key}, a.foldKeys...) {
		n, ok := c.number(key)
		if !ok {
			continue
		}
		was, ok := c.drafts.held[n]
		if !ok {
			continue
		}
		held.foldIn(was)
		c.drafts.remove(n)
		ended++
	}
	if ended == 0 {
		return false, false
	}
	c.made[a.key] = c.drafts.add(held)
	return true, false
}

func (a mergeOpenedObservations) applyToAnswer(ctx context.Context, answer *consolidationAnswer) (made, duplicate bool) {
	kept, ok := answer.createdObservations[a.key]
	if !ok {
		return false, false
	}
	return answer.foldInto(kept, a.text, a.folds, a.foldKeys, a.fact)
}

func (a mergeObservations) applyToAnswer(ctx context.Context, answer *consolidationAnswer) (made, duplicate bool) {
	kept := answer.observationByID(ctx, a.target)
	if kept == nil {
		return false, false
	}
	return answer.foldInto(kept, a.text, a.folds, a.foldKeys, a.fact)
}

func (a mergeObservations) applyToDrafts(ctx context.Context, c *draftKeys) (made, duplicate bool) {
	return false, false
}
