package consolidate

import (
	"context"
	"iter"
	"slices"
	"strconv"

	"github.com/partite-ai/mnemonic/internal/consolidate/modelmessages"
	"github.com/partite-ai/mnemonic/internal/tokens"
	"github.com/partite-ai/mnemonic/store"
)

// An observationAction is one thing a wave does to the observations of a scope.
//
// A wave holds these from the moment a call answers to the moment the wave
// writes. Everything between the two rewrites the set rather than writing: a
// conflictGroup observation is decided again, a call that opens observations reads
// what the calls before it opened, and a split takes one apart. Nothing reaches
// the store until the set is final.
type observationAction struct {
	kind observationActionKind

	// on is the observation this action changes or ends. It is zero for an action
	// that creates one, because an observation has no identity until it is
	// written.
	on store.ObservationID

	// topic is what an observation this action creates is about. An action that updates
	// an observation carries none, because an observation keeps the topic it opened with.
	topic string
	text  string

	// facts are the facts an action that opens an observation puts under it, and
	// the facts an action that changes one adds to it.
	facts  []store.FactID
	period store.TimeRange

	// tokens is the estimated token usage of the text, and previousTokens
	// is the estimated token usage of the original text of this observation.
	// An observation that grows past a multiple of the split budget is
	// a candidate for splitting.
	tokens         int
	previousTokens int

	// embedding is the embedding in the format that a comparison reads, and extraEmbeddings
	// holds one for each other format the engine writes.
	embedding       store.Embedding
	extraEmbeddings []store.Embedding
}

type observationActionKind uint8

// The kinds of action a wave makes.
const (
	// observationActionKindCreateObservation writes an observation that was not there.
	observationActionKindCreateObservation observationActionKind = iota

	// observationActionKindChangeObservation writes over the text of one that was, and adds facts
	// to it.
	observationActionKindChangeObservation

	// observationActionKindDeleteObservation removes one. Its facts remain, and another action of the
	// same wave takes them over.
	observationActionKindDeleteObservation
)

// An observationActionSet is what one wave does to the observations of a scope.
//
// Every stage of a wave produces one or rewrites one, and nothing of it reaches
// the store until the last of them has run.
type observationActionSet []observationAction

func (s *observationActionSet) iter() iter.Seq2[int, *observationAction] {
	return func(yield func(int, *observationAction) bool) {
		for i := range *s {
			if !yield(i, &(*s)[i]) {
				return
			}
		}
	}
}

func (s *observationActionSet) at(i int) *observationAction {
	return &(*s)[i]
}

func (s *observationActionSet) dropActions(dropKeys map[int]bool) {
	kept := (*s)[:0]
	for i, action := range *s {
		if dropKeys[i] {
			continue
		}
		kept = append(kept, action)
	}
	*s = kept
}

// processedFacts returns the facts of the set that were pending when the wave
// read them.
//
// A fact leaves the pending set when an observation takes it, so this is read
// from the set a wave settled on and not carried through the rewrites that
// produced it: a split drops a fact its answer did not name, and a set gathered
// before that would mark a fact consolidated that no observation holds.
//
// The set names the facts an observation already held as well as the ones it
// takes, because a merge brings the facts of what it folds, so only the facts
// the wave read are counted.
func (s observationActionSet) processedFacts(read []store.Fact) []store.FactID {
	was := make(map[store.FactID]bool, len(read))
	for _, f := range read {
		was[f.ID] = true
	}
	var out []store.FactID
	seen := make(map[store.FactID]bool)
	for _, a := range s {
		if a.kind == observationActionKindDeleteObservation {
			continue
		}
		for _, id := range a.facts {
			if was[id] && !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
		}
	}
	return out
}

// A draftObservation is one observation a pass has opened and not written.
type draftObservation struct {
	topic  string
	text   string
	facts  []store.FactID
	period store.TimeRange
}

// addFacts puts the facts named under the observation, each identity one time
// and in the order they were added.
func (w *draftObservation) addFacts(ids ...store.FactID) {
	w.facts = unionFacts(w.facts, ids)
}

// edit writes the changes of one fact into the text of the observation, and
// puts the fact under it with the period it covers. It fails when the text does
// not hold an anchor, and the observation is left as it was.
//
// An edit that holds no change is how an answer states that the observation
// already says what the fact says.
func (w *draftObservation) edit(ctx context.Context, edits modelmessages.EditSet, f store.Fact) (made, duplicate bool) {
	text, ok := edits.ApplyTo(ctx, w.text)
	if !ok {
		return false, false
	}
	w.text = text
	w.addFacts(f.ID)
	w.period = w.period.Cover(f.Period)
	return true, len(edits) == 0
}

// foldIn puts what another opened observation holds into this one. It takes the
// topic of the other one where this one has none: an observation that a merge
// opens is about what the observations it ends were about.
func (w *draftObservation) foldIn(was *draftObservation) {
	if w.topic == "" {
		w.topic = was.topic
	}
	w.addFacts(was.facts...)
	w.period = w.period.Cover(was.period)
}

// A draftObservationSet is the observations a pass has opened and not written,
// each under a number of its own.
//
// A call of the pass reads the set and names what it changes by that number, so
// an observation keeps its name however many calls the pass takes and whatever
// the calls before it took out. Nothing of the store answers to these numbers.
type draftObservationSet struct {
	next int
	held map[int]*draftObservation
}

func newDraftObservationSet() *draftObservationSet {
	return &draftObservationSet{held: make(map[int]*draftObservation)}
}

// add puts an observation in the set and returns the number that names it.
// The number is never given again, so a call that reads the set and a call that
// changed it name the same observation.
func (s *draftObservationSet) add(w *draftObservation) int {
	s.next++
	s.held[s.next] = w
	return s.next
}

// remove takes an observation out of the set.
func (s *draftObservationSet) remove(at int) { delete(s.held, at) }

// order returns the numbers of the set, smallest first, so that two calls read
// it the same way.
func (s *draftObservationSet) order() []int {
	out := make([]int, 0, len(s.held))
	for at := range s.held {
		out = append(out, at)
	}
	slices.Sort(out)
	return out
}

// observationActionsForDrafts returns what a set of drafts comes to: one action
// that opens an observation for each draft left in it.
func observationActionsForDrafts(s *draftObservationSet) observationActionSet {
	out := make(observationActionSet, 0, len(s.held))
	for _, at := range s.order() {
		held := s.held[at]
		if len(held.facts) == 0 {
			continue
		}
		out = append(out, observationAction{
			kind:   observationActionKindCreateObservation,
			topic:  held.topic,
			text:   held.text,
			facts:  held.facts,
			period: held.period,
			tokens: tokens.Estimate(held.text),
		})
	}
	return out
}

// draftObservationKey names a draft observation, as a call reads it.
func draftObservationKey(at int) string { return "P" + strconv.Itoa(at) }

// applyConsolidationActions makes the actions of one call against the set. The
// call read the drafts named in shown, under the keys it read them by.
//
// Every observation the call reads is one of the set, so no action here names
// the store. A merge takes the observations it names out of the set and puts
// one in their place, because none of them is written and there is nothing to
// keep the identity of.
//
// It returns how many facts an answer put under an observation that already
// said what they say.
func (s *draftObservationSet) applyConsolidationActions(ctx context.Context, shown map[string]int, actions consolidationActionSet) int {
	keys := &draftKeys{drafts: s, read: shown, made: make(map[string]int)}
	duplicates := 0
	for _, a := range actions {
		if _, duplicate := a.applyToDrafts(ctx, keys); duplicate {
			duplicates++
		}
	}
	return duplicates
}

// embeddingsToWrite returns the embeddings to write for one observation: the one that a
// comparison reads, and the one in each other format the engine writes. A
// format that the embedder did not answer for is absent.
func embeddingsToWrite(active store.Embedding, extra []store.Embedding) []store.Embedding {
	out := make([]store.Embedding, 0, 1+len(extra))
	for _, e := range append([]store.Embedding{active}, extra...) {
		if len(e.Vector) == 0 {
			continue
		}
		out = append(out, e)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
