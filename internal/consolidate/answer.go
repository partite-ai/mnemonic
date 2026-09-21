package consolidate

import (
	"context"
	"log/slog"
	"slices"

	"github.com/partite-ai/mnemonic/internal/consolidate/modelmessages"
	"github.com/partite-ai/mnemonic/internal/tokens"
	"github.com/partite-ai/mnemonic/store"
	"github.com/partite-ai/mnemonic/trace"
)

// A writePlan is what one batch writes, in the order it is written.
type writePlan struct {
	// actions are what the answer does to the observations of the scope.
	actions observationActionSet

	// duplicates is how many facts an answer put under an observation that
	// do not change the observation. The observation holds them and its text is
	// unchanged.
	duplicates int

	// failed are the facts whose actions could not be made: an edit whose
	// anchor the text does not hold, or an action on an observation that is
	// not there. All actions performed on these facts are skipped, and
	// they stay pending.
	failed []store.FactID

	// merged is how many near duplicates a second call folded into an
	// observation that was already there, and calls is how many second calls it
	// made.
	merged int
	calls  int
}

// A answerObservation is one observation that a response creates or edits,
// while mnemonic is still deciding what to do with it.
type answerObservation struct {
	// target is the ID of the observation to change, or zero for a create.
	target store.ObservationID

	// key is what the answer called this observation, for one it created. A
	// later fact of the same answer amends it by that key.
	key string

	// topic is the one thing a create is about. An update carries none,
	// because an observation keeps the topic it was created with.
	topic string

	text string

	// add are the facts to put under it, and hold are the facts already under
	// it.
	add  []store.FactID
	hold []store.FactID

	// period is the span the observation already covers. The period is
	// the span of all facts which have been consolidated into the observation
	period store.TimeRange

	// vector is the embedding in the format that a comparison reads, and extra
	// holds one for each other format the engine writes.
	vector store.Embedding
	extra  []store.Embedding

	// dropped marks a text that a check took out.
	dropped bool
}

// addFacts puts the facts named under the observation, each identity one time
// and in the order they were added.
func (o *answerObservation) addFacts(ids ...store.FactID) {
	o.add = unionFacts(o.add, ids)
}

// edit writes the changes of one fact into the text of the observation, and
// puts the fact under it. It fails when the text does not hold an anchor, and
// the observation is left as it was.
//
// An edit that holds no change is how an answer states that the observation
// already says what the fact says: the observation holds the fact and its text
// does not change.
func (o *answerObservation) edit(ctx context.Context, edits modelmessages.EditSet, f store.Fact) (made, duplicate bool) {
	got, ok := edits.ApplyTo(ctx, o.text)
	if !ok {
		return false, false
	}
	o.text = got
	o.addFacts(f.ID)
	return true, len(edits) == 0
}

// planWrites consolidates the actions requested by a single model answer into
// a plan to edit observations and update fact state in the database.
//
// It runs the actions in the order the answer made them, because a later fact
// amends an observation an earlier one opened.
//
// The checks against a duplicate observation run in the order that costs least.
// The two that read text already in memory run first, and the one that needs an
// embedding and a second call runs last.
func (e *Engine) planWrites(ctx context.Context, p store.Partition, sc store.Scope, b *batch, actions consolidationActionSet) (writePlan, error) {
	var plan writePlan
	keys := b.keys
	periods := make(factPeriods, len(keys.facts))
	for _, f := range keys.facts {
		periods[f.ID] = f.Period
	}

	answer := &consolidationAnswer{keys: keys, deletedObservations: make(map[store.ObservationID]bool)}
	answer.applyConsolidationActions(ctx, actions, &plan)

	writes := answer.observations()

	for _, held := range writes {
		if held.dropped {
			continue
		}
		period := held.period.Cover(periods.cover(held.add))
		if held.target == 0 {
			plan.actions = append(plan.actions, observationAction{
				kind: observationActionKindCreateObservation, topic: held.topic, text: held.text,
				facts: held.add, period: period,
				tokens: tokens.Estimate(held.text), embedding: held.vector,
			})
			continue
		}
		previousTokens := 0
		if shown, ok := keys.byID[held.target]; ok {
			previousTokens = shown.tokens
		}
		plan.actions = append(plan.actions, observationAction{
			kind: observationActionKindChangeObservation, on: held.target, text: held.text,
			facts: held.add, period: period,
			tokens: tokens.Estimate(held.text), previousTokens: previousTokens, embedding: held.vector,
		})
	}
	var ends []store.ObservationID
	for id := range answer.deletedObservations {
		ends = append(ends, id)
	}
	slices.Sort(ends)
	for _, id := range ends {
		plan.actions = append(plan.actions, observationAction{kind: observationActionKindDeleteObservation, on: id})
	}
	if len(plan.failed) > 0 {
		slog.Default().WarnContext(ctx,
			"mnemonic could not make the actions an answer named for some facts",
			slog.Int("facts", len(plan.failed)),
			slog.String("partition", string(p)),
			slog.String("scope", string(sc.ID)))
	}
	trace.Add(ctx, "actions", len(plan.actions))
	return plan, nil
}

// A consolidationAnswer stores the result of applying all actions requested by the
// model against initial database state: the observations it creates,
// existing observations it changes, and the ones it deletes.
type consolidationAnswer struct {
	keys *batchKeys

	editedObservations  map[store.ObservationID]*answerObservation
	createdObservations map[string]*answerObservation
	order               []*answerObservation

	deletedObservations map[store.ObservationID]bool
}

// applyFactConsolidationActions applies actions of one fact atomically.
//
// An action that cannot be made undoes every action of that fact and leaves the
// fact pending, so the batch reads as though the fact had never been in it. An
// edit reaches a text that the rest of the answer has already changed, and an
// action reaches an observation that another fact opened and then lost, so a
// fact that fails takes with it only what it wrote.
func (answer *consolidationAnswer) applyFactConsolidationActions(ctx context.Context, actions consolidationActionSet, plan *writePlan) {
	if len(actions) == 0 {
		return
	}
	fact := actions[0].pendingFact()
	held := answer.state()
	duplicates := 0
	for _, a := range actions {
		made, duplicate := a.applyToAnswer(ctx, answer)
		if !made {
			answer.restore(held)
			plan.failed = append(plan.failed, fact.ID)
			trace.Add(ctx, "a fact whose actions could not be applied", int64(fact.ID))
			return
		}
		if duplicate {
			duplicates++
		}
	}
	plan.duplicates += duplicates
}

// applyConsolidationActions applies actions of a model answer against the current state. The actions of one fact run together, so a fact whose actions cannot all
// be made writes none of them.
func (answer *consolidationAnswer) applyConsolidationActions(ctx context.Context, actions consolidationActionSet, plan *writePlan) {
	for at := 0; at < len(actions); {
		end := at + 1
		for end < len(actions) && actions[end].pendingFact().ID == actions[at].pendingFact().ID {
			end++
		}
		answer.applyFactConsolidationActions(ctx, actions[at:end], plan)
		at = end
	}
}

// An answerState is an answer before one fact, so that any edits the fact applied can be
// taken back out.
type answerState struct {
	order   int
	texts   []answerObservation
	deleted map[store.ObservationID]bool
}

// state records what the answer holds.
func (answer *consolidationAnswer) state() answerState {
	held := answerState{
		order:   len(answer.order),
		texts:   make([]answerObservation, len(answer.order)),
		deleted: make(map[store.ObservationID]bool, len(answer.deletedObservations)),
	}
	for i, text := range answer.order {
		held.texts[i] = *text
	}
	for id := range answer.deletedObservations {
		held.deleted[id] = true
	}
	return held
}

// restore puts the answer back as its state recorded it.
//
// The writes the fact opened go, and the writes it changed take back the values
// they had. The keys are built again from the writes that remain, which is how
// they were built in the first place.
func (answer *consolidationAnswer) restore(held answerState) {
	answer.order = answer.order[:held.order]
	for i, text := range answer.order {
		*text = held.texts[i]
	}
	answer.deletedObservations = held.deleted

	answer.editedObservations = make(map[store.ObservationID]*answerObservation, len(answer.order))
	answer.createdObservations = make(map[string]*answerObservation, len(answer.order))
	for _, text := range answer.order {
		if text.target != 0 {
			answer.editedObservations[text.target] = text
		}
		if text.key != "" {
			answer.createdObservations[text.key] = text
		}
	}
}

// observationByID returns an observation of the store, and opens one when
// the answer has not changed that observation yet.
func (answer *consolidationAnswer) observationByID(ctx context.Context, id store.ObservationID) *answerObservation {
	shown, ok := answer.keys.byID[id]
	if !ok {
		trace.Add(ctx, "an action on an observation the call was not shown", int64(id))
		return nil
	}
	return answer.observationOf(shown)
}

// observationOf returns one observation the call was shown, and opens
// one where no action has written it yet.
func (answer *consolidationAnswer) observationOf(shown *batchRecall) *answerObservation {
	if held, ok := answer.editedObservations[shown.id]; ok {
		return held
	}
	held := &answerObservation{
		target: shown.id, text: shown.text, hold: shown.facts, period: shown.period,
	}
	if answer.editedObservations == nil {
		answer.editedObservations = make(map[store.ObservationID]*answerObservation)
	}
	answer.editedObservations[shown.id] = held
	answer.order = append(answer.order, held)
	return held
}

// createObservation returns an observation this answer opens, under the key the
// answer gave it. A key that is already open is written again rather than
// twice, so two facts that open one observation write one.
//
// An observation whose text repeats one the call was shown is that observation:
// the fact goes under the one that is there rather than under a second copy of
// its text.
func (answer *consolidationAnswer) createObservation(key, topic, text string) *answerObservation {
	if key != "" {
		if held, ok := answer.createdObservations[key]; ok {
			return held
		}
	}
	if shown := answer.keys.sameText(text); shown != nil && !answer.deletedObservations[shown.id] {
		return answer.observationOf(shown)
	}
	// An answer that opens two observations with one text opens one. A model
	// that names the same thing twice is what this catches, and it costs no
	// embedding and no second call.
	for _, held := range answer.order {
		if !held.dropped && held.text == text {
			return held
		}
	}
	held := &answerObservation{key: key, topic: topic, text: text}
	if key != "" {
		if answer.createdObservations == nil {
			answer.createdObservations = make(map[string]*answerObservation)
		}
		answer.createdObservations[key] = held
	}
	answer.order = append(answer.order, held)
	return held
}

// foldInto puts what the observations of a merge hold into the one that is
// kept. An observation of the store ends, and one that no row holds is dropped
// from what the answer writes.
func (answer *consolidationAnswer) foldInto(kept *answerObservation, text string, folds []store.ObservationID, foldKeys []string, fact store.Fact) (made, duplicate bool) {
	kept.text = text
	kept.addFacts(fact.ID)
	for _, id := range folds {
		gone, ok := answer.keys.byID[id]
		if !ok || gone.id == kept.target {
			continue
		}
		// The facts of a folded observation come with it, and so does the span
		// they cover.
		kept.addFacts(gone.facts...)
		kept.period = kept.period.Cover(gone.period)
		answer.endObservation(gone.id)
	}
	for _, key := range foldKeys {
		gone, ok := answer.createdObservations[key]
		if !ok || gone == kept || gone.dropped {
			continue
		}
		kept.addFacts(gone.add...)
		kept.period = kept.period.Cover(gone.period)
		gone.dropped = true
	}
	return true, false
}

// endObservation ends an observation, and drops what this answer had made of
// it. An answer that amends an observation and then splits it wrote that
// amendment into a text that is about to go.
func (answer *consolidationAnswer) endObservation(id store.ObservationID) {
	answer.deletedObservations[id] = true
	if held, ok := answer.editedObservations[id]; ok {
		held.dropped = true
	}
}

// observations returns the observations of the answer, in the order it made
// them, without
// the ones it ended.
func (answer *consolidationAnswer) observations() []*answerObservation {
	out := make([]*answerObservation, 0, len(answer.order))
	for _, held := range answer.order {
		if held.dropped {
			continue
		}
		out = append(out, held)
	}
	return out
}

// factPeriods holds the period of each fact of one call.
type factPeriods map[store.FactID]store.TimeRange

// cover returns the range that covers the periods of the facts named.
//
// A fact with no period contributes nothing, so an observation whose facts all
// carry none has no period of its own.
func (p factPeriods) cover(facts []store.FactID) store.TimeRange {
	var out store.TimeRange
	for _, id := range facts {
		held, ok := p[id]
		if !ok {
			continue
		}
		out = out.Cover(held)
	}
	return out
}

// unionFacts joins two sets of facts, each identity one time and in order.
func unionFacts(a, b []store.FactID) []store.FactID {
	seen := make(map[store.FactID]bool, len(a)+len(b))
	out := make([]store.FactID, 0, len(a)+len(b))
	for _, set := range [][]store.FactID{a, b} {
		for _, id := range set {
			if seen[id] {
				continue
			}
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}
