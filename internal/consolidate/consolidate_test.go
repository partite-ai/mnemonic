package consolidate

import (
	"slices"
	"testing"
	"time"

	"github.com/partite-ai/mnemonic/internal/consolidate/modelmessages"
	"github.com/partite-ai/mnemonic/store"
)

func TestABatchStopsAtWhicheverCeilingItReachesFirst(t *testing.T) {
	limit := batchLimit{tokens: 100, facts: 3}
	for _, test := range []struct {
		name string
		held []store.Fact
		cost int
		want bool
	}{
		{"the first fact of a batch always goes in", nil, 5000, true},
		{"a fact the budget holds", make([]store.Fact, 1), 40, true},
		{"a fact the budget does not hold", make([]store.Fact, 1), 200, false},
		{"a fact past the count", make([]store.Fact, 3), 1, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			b := &batch{facts: test.held, tokens: 60 * len(test.held)}
			if got := limit.allows(b, test.cost); got != test.want {
				t.Errorf("allows() = %v, want %v", got, test.want)
			}
		})
	}
}

func TestAZeroLimitTakesEveryFactItIsGiven(t *testing.T) {
	// A refused batch is assembled again under this limit, so its halves cover
	// every fact of the batch that was refused.
	b := &batch{facts: make([]store.Fact, 40), tokens: 100000}
	if !(batchLimit{}).allows(b, 50000) {
		t.Error("a zero limit turned a fact away")
	}
}

func TestOnlyTheFactsAnObservationTookAreMarked(t *testing.T) {
	read := []store.Fact{{ID: 1}, {ID: 2}, {ID: 3}, {ID: 4}}
	// Fact 9 is one the observation already held, which a merge brought with
	// it. The wave never read it, so it is not one of the facts this pass
	// consolidated.
	actions := observationActionSet{
		{kind: observationActionKindCreateObservation, facts: []store.FactID{1}},
		{kind: observationActionKindChangeObservation, facts: []store.FactID{3, 9}},
	}
	got := actions.processedFacts(read)
	if !slices.Equal(got, []store.FactID{1, 3}) {
		t.Errorf("processedFacts() = %v, want the facts an open and a change took", got)
	}
}

func TestAFactThatNoObservationTookIsNotMarked(t *testing.T) {
	read := []store.Fact{{ID: 1}, {ID: 2}}
	// The answer wrote one observation and named neither fact, so a check
	// dropped it and nothing took them.
	if got := (observationActionSet{}).processedFacts(read); len(got) != 0 {
		t.Errorf("processedFacts() = %v, want nothing marked", got)
	}
}

func TestTheFactsOfAnObservationThatEndsAreNotMarked(t *testing.T) {
	read := []store.Fact{{ID: 1}, {ID: 2}}
	// An observation that ends takes nothing over. Another action of the same
	// wave takes its facts, and that action is what marks them.
	actions := observationActionSet{
		{kind: observationActionKindDeleteObservation, on: 7, facts: []store.FactID{1, 2}},
	}
	if got := actions.processedFacts(read); len(got) != 0 {
		t.Errorf("processedFacts() = %v, want nothing marked", got)
	}
}

func TestAnObservationIsAskedOneTimeForEachBudgetItGrowsBy(t *testing.T) {
	// An observation is asked where it grows past a multiple of the budget.
	// Nothing about the question is stored: what it came to before a wave and
	// what it comes to after are the whole of it.
	const budget = 400
	for _, test := range []struct {
		name     string
		was, now int
		want     bool
	}{
		{"growth inside one budget", 100, 200, false},
		{"growth past the first budget", 350, 450, true},
		{"a new observation born short", 0, 100, false},
		{"a new observation born long", 0, 900, true},
		{"growth of exactly one budget", 100, 500, true},
		{"growth of exactly two budgets", 100, 900, true},
		{"an observation that got shorter", 900, 100, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := grewPastBudget(test.was, test.now, budget); got != test.want {
				t.Errorf("asked = %v, want %v for %d to %d", got, test.want, test.was, test.now)
			}
		})
	}
}

// keysOf returns the keys of a batch of new facts, as batchRequest writes them.
func keysOf(facts ...store.Fact) *batchKeys {
	keys := newBatchKeys(len(facts))
	for i, f := range facts {
		key := newFactKey(i)
		keys.facts[key], keys.keyOf[f.ID] = f, key
	}
	return keys
}

// ran runs the actions of an answer over one batch, as [Engine.planWrites] does,
// and returns the writes and the plan they filled.
func ran(t *testing.T, keys *batchKeys, dispositions ...modelmessages.Disposition) ([]*answerObservation, writePlan) {
	t.Helper()
	var plan writePlan
	actions, failed := keys.readConsolidationActions(t.Context(), nil, modelmessages.Response{Dispositions: dispositions})
	plan.failed = append(plan.failed, failed...)
	answer := &consolidationAnswer{keys: keys, deletedObservations: make(map[store.ObservationID]bool)}
	answer.applyConsolidationActions(t.Context(), actions, &plan)
	writes := answer.observations()
	return writes, plan
}

// appending returns the disposition of one fact that adds a sentence to the end
// of one observation.
func appending(fact, observation, text string) modelmessages.Disposition {
	return modelmessages.Disposition{Fact: fact, Actions: []modelmessages.Action{{
		Kind: modelmessages.ActionEdit, Observation: observation,
		Edits: []modelmessages.Edit{{Op: modelmessages.EditAppend, Text: text}},
	}}}
}

func TestTwoEditsToOneObservationBecomeOneWrite(t *testing.T) {
	keys := keysOf(store.Fact{ID: 1}, store.Fact{ID: 2})
	held := &batchRecall{id: 7, topic: "Bob", text: "as it stands.", facts: []store.FactID{5}}
	keys.observations["O1"], keys.byID[7] = held, held

	got, _ := ran(t, keys,
		appending("F1", "O1", "First."),
		appending("F2", "O1", "Second."))

	if len(got) != 1 {
		t.Fatalf("the answer wrote %d observations, want one", len(got))
	}
	if got[0].text != "as it stands. First. Second." {
		t.Errorf("the text is %q, want both sentences after the text that was there", got[0].text)
	}
	if !slices.Equal(got[0].add, []store.FactID{1, 2}) {
		t.Errorf("the facts are %v, want both of them", got[0].add)
	}
	if !slices.Equal(got[0].hold, []store.FactID{5}) {
		t.Errorf("the facts it holds are %v, want the ones already under it", got[0].hold)
	}
}

func TestADispositionOfAFactTheCallWasNotShownWritesNothing(t *testing.T) {
	keys := keysOf(store.Fact{ID: 1})
	got, _ := ran(t, keys, modelmessages.Disposition{
		Fact: "F7", Actions: []modelmessages.Action{{
			Kind: modelmessages.ActionCreate, Observation: "CREATED-1",
			Topic: "a topic", Text: "a claim",
		}},
	})
	if len(got) != 0 {
		t.Errorf("the answer wrote %v, want nothing", got)
	}
}

func TestAMergeTakesOverTheFactsOfTheObservationsItFoldsIn(t *testing.T) {
	keys := keysOf(store.Fact{ID: 1})
	kept := &batchRecall{id: 7, text: "Rex.", facts: []store.FactID{5}}
	gone := &batchRecall{id: 8, text: "a horse.", facts: []store.FactID{6}}
	keys.observations["O1"], keys.byID[7] = kept, kept
	keys.observations["O2"], keys.byID[8] = gone, gone

	got, _ := ran(t, keys, modelmessages.Disposition{
		Fact: "F1", Actions: []modelmessages.Action{{
			Kind: modelmessages.ActionMerge, Observation: "O1",
			Merged: []string{"O2"}, Text: "Rex is Ingrid's horse.",
		}},
	})
	if len(got) != 1 || got[0].target != 7 {
		t.Fatalf("the answer wrote %v, want the observation it kept", got)
	}
	// The merge takes the union of the facts onto the observation it keeps, so
	// a fold leaves nothing under no observation.
	if !slices.Equal(got[0].add, []store.FactID{1, 6}) {
		t.Errorf("the facts are %v, want the new one and the one it folded in", got[0].add)
	}
}

// An edit that holds no change is how an answer says the observation already
// says what the fact says.
func TestAnEditWithNoChangeHoldsTheFactAndLeavesTheText(t *testing.T) {
	keys := keysOf(store.Fact{ID: 1})
	held := &batchRecall{id: 7, text: "it already says it.", facts: []store.FactID{5}}
	keys.observations["O1"], keys.byID[7] = held, held

	got, plan := ran(t, keys, modelmessages.Disposition{
		Fact: "F1", Actions: []modelmessages.Action{{
			Kind: modelmessages.ActionEdit, Observation: "O1",
			Reason: "the observation says it",
		}},
	})
	if len(got) != 1 || got[0].target != 7 {
		t.Fatalf("the answer wrote %v, want the observation that says it", got)
	}
	if got[0].text != "it already says it." {
		t.Errorf("the text is %q, want the text that was there", got[0].text)
	}
	if !slices.Equal(got[0].add, []store.FactID{1}) {
		t.Errorf("the facts are %v, want the duplicate under it", got[0].add)
	}
	if plan.duplicates != 1 {
		t.Errorf("the plan counted %d duplicates, want one", plan.duplicates)
	}
}

func TestTwoCreatesWithOneTextOpenOneObservation(t *testing.T) {
	keys := keysOf(store.Fact{ID: 1}, store.Fact{ID: 2})
	got, _ := ran(t, keys,
		modelmessages.Disposition{Fact: "F1", Actions: []modelmessages.Action{{
			Kind: modelmessages.ActionCreate, Observation: "CREATED-1",
			Topic: "where Bob lives", Text: "Bob lives in Lisbon.",
		}}},
		modelmessages.Disposition{Fact: "F2", Actions: []modelmessages.Action{{
			Kind: modelmessages.ActionCreate, Observation: "CREATED-2",
			Topic: "Bob's city", Text: "Bob lives in Lisbon.",
		}}})

	if len(got) != 1 {
		t.Fatalf("the answer wrote %d observations, want one for the one text", len(got))
	}
	if !slices.Equal(got[0].add, []store.FactID{1, 2}) {
		t.Errorf("the facts are %v, want both of them", got[0].add)
	}
}

func TestThePeriodOfAnObservationIsTheUnionOfItsFacts(t *testing.T) {
	first := time.Date(2008, 1, 1, 0, 0, 0, 0, time.UTC)
	last := time.Date(2015, 1, 1, 0, 0, 0, 0, time.UTC)
	got := factPeriods{
		1: {Start: first, End: time.Date(2012, 1, 1, 0, 0, 0, 0, time.UTC)},
		2: {Start: time.Date(2012, 1, 1, 0, 0, 0, 0, time.UTC), End: last},
		3: {},
	}.cover([]store.FactID{1, 2, 3})
	if !got.Start.Equal(first) || !got.End.Equal(last) {
		t.Errorf("period = %v, want %v to %v", got, first, last)
	}
}

func TestAnObservationOfFactsWithNoPeriodHasNone(t *testing.T) {
	got := factPeriods{1: {}}.cover([]store.FactID{1})
	if !got.IsZero() {
		t.Errorf("period = %v, want none", got)
	}
}

func TestCosineOfTwoVectors(t *testing.T) {
	if got := cosine([]float32{1, 0}, []float32{1, 0}); got != 1 {
		t.Errorf("cosine of one vector with itself = %v, want 1", got)
	}
	if got := cosine([]float32{1, 0}, []float32{0, 1}); got != 0 {
		t.Errorf("cosine of two vectors at a right angle = %v, want 0", got)
	}
	if got := cosine([]float32{1, 0}, nil); got != 0 {
		t.Errorf("cosine with nothing = %v, want 0", got)
	}
}

func TestTheEditsOfAnAnswerChangeTheTextInPlace(t *testing.T) {
	edit := func(fact string, edits ...modelmessages.Edit) modelmessages.Disposition {
		return modelmessages.Disposition{Fact: fact, Actions: []modelmessages.Action{{
			Kind: modelmessages.ActionEdit, Observation: "O1", Edits: edits,
		}}}
	}
	for _, test := range []struct {
		name string
		was  string
		edit modelmessages.Edit
		want string
	}{
		{"append", "Alice drives.", modelmessages.Edit{
			Op: modelmessages.EditAppend, Text: "She commutes."}, "Alice drives. She commutes."},
		{"insert before", "Alice drives. She commutes.", modelmessages.Edit{
			Op: modelmessages.EditInsert, Before: "She commutes.", Text: "She owns a Civic."},
			"Alice drives. She owns a Civic. She commutes."},
		{"insert after", "Alice drives. She commutes.", modelmessages.Edit{
			Op: modelmessages.EditInsert, After: "Alice drives.", Text: "She owns a Civic."},
			"Alice drives. She owns a Civic. She commutes."},
		{"replace", "Alice owns a Civic.", modelmessages.Edit{
			Op: modelmessages.EditSubstitute, Old: "owns", New: "used to own"},
			"Alice used to own a Civic."},
		{"cut", "Alice drives. She commutes. She sings.", modelmessages.Edit{
			Op: modelmessages.EditCut, Match: "She commutes."},
			"Alice drives. She sings."},
	} {
		t.Run(test.name, func(t *testing.T) {
			keys := keysOf(store.Fact{ID: 1})
			held := &batchRecall{id: 7, text: test.was}
			keys.observations["O1"], keys.byID[7] = held, held

			got, _ := ran(t, keys, edit("F1", test.edit))
			if len(got) != 1 {
				t.Fatalf("the answer wrote %d observations, want one", len(got))
			}
			if got[0].text != test.want {
				t.Errorf("the text is %q, want %q", got[0].text, test.want)
			}
		})
	}

	// The edits of one action run in the order the answer wrote them.
	keys := keysOf(store.Fact{ID: 1})
	held := &batchRecall{id: 7, text: "Alice owns a Civic. She likes it."}
	keys.observations["O1"], keys.byID[7] = held, held
	got, _ := ran(t, keys, edit("F1",
		modelmessages.Edit{Op: modelmessages.EditSubstitute,
			Old: "owns a Civic", New: "used to own a Civic"},
		modelmessages.Edit{Op: modelmessages.EditCut, Match: "She likes it."},
		modelmessages.Edit{Op: modelmessages.EditAppend, Text: "She sold it."}))
	if len(got) != 1 || got[0].text != "Alice used to own a Civic. She sold it." {
		t.Errorf("the text is %q, want every edit in the order it was written", got[0].text)
	}
}

// An edit whose anchor the text does not hold takes back every action of its
// fact, and the fact stays pending. The rest of the batch is written.
func TestAFactWhoseEditCannotBeMadeWritesNothing(t *testing.T) {
	keys := keysOf(store.Fact{ID: 1}, store.Fact{ID: 2})
	held := &batchRecall{id: 7, text: "Alice drives."}
	keys.observations["O1"], keys.byID[7] = held, held

	got, plan := ran(t, keys,
		// F1 opens an observation and then reaches for words that are not
		// there. Both of its actions go.
		modelmessages.Disposition{Fact: "F1", Actions: []modelmessages.Action{
			{Kind: modelmessages.ActionCreate, Observation: "CREATED-1",
				Topic: "Alice's cat", Text: "Alice has a cat."},
			{Kind: modelmessages.ActionEdit, Observation: "O1", Edits: []modelmessages.Edit{
				{Op: modelmessages.EditSubstitute, Old: "walks", New: "runs"}}},
		}},
		appending("F2", "O1", "She commutes."))

	if !slices.Equal(plan.failed, []store.FactID{1}) {
		t.Errorf("the plan failed %v, want the fact whose edit could not be made", plan.failed)
	}
	if len(got) != 1 || got[0].target != 7 {
		t.Fatalf("the answer wrote %v, want the observation the second fact edited", got)
	}
	if got[0].text != "Alice drives. She commutes." {
		t.Errorf("the text is %q, want the change the second fact made and nothing of the first",
			got[0].text)
	}
	if !slices.Equal(got[0].add, []store.FactID{2}) {
		t.Errorf("the facts are %v, want the one whose actions were made", got[0].add)
	}
}

func TestARewriteWritesTheWholeTextAgain(t *testing.T) {
	keys := keysOf(store.Fact{ID: 1})
	held := &batchRecall{id: 7, text: "Alice owns a Civic. She drives it daily."}
	keys.observations["O1"], keys.byID[7] = held, held

	got, _ := ran(t, keys, modelmessages.Disposition{
		Fact: "F1", Actions: []modelmessages.Action{{
			Kind: modelmessages.ActionEdit, Observation: "O1",
			Edits: []modelmessages.Edit{
				{Op: modelmessages.EditRewrite, Text: "Alice used to own a Civic and sold it."},
			},
		}},
	})
	if len(got) != 1 || got[0].text != "Alice used to own a Civic and sold it." {
		t.Errorf("the text is %q, want the whole of what the rewrite wrote", got[0].text)
	}
	if !slices.Equal(got[0].add, []store.FactID{1}) {
		t.Errorf("the facts are %v, want the one that wrote it", got[0].add)
	}
}

// A batch pays for its facts and for the observations each of them recalls, so
// the facts nearest in meaning to the oldest one lead. The oldest fact stays in
// front, because a batch covers a stretch of one conversation.
func TestNearestFirstLeadsWithTheOldestFactAndSortsTheRestByMeaning(t *testing.T) {
	facts := []store.Fact{{ID: 1}, {ID: 2}, {ID: 3}, {ID: 4}}
	vectors := map[store.FactID]store.Embedding{
		1: {Vector: []float32{1, 0}},
		2: {Vector: []float32{0, 1}}, // furthest from the seed
		3: {Vector: []float32{1, 0}}, // the same as the seed
		4: {Vector: []float32{1, 1}}, // between the two
	}
	got := nearestFirst(facts, vectors)
	want := []store.FactID{1, 3, 4, 2}
	for i, f := range got {
		if f.ID != want[i] {
			t.Fatalf("nearestFirst() = %v, want %v", ids(got), want)
		}
	}
}

// A fact whose vector the store does not hold still reaches a batch. It sorts
// last, because nothing says where it belongs.
func TestNearestFirstKeepsAFactWithNoVector(t *testing.T) {
	facts := []store.Fact{{ID: 1}, {ID: 2}, {ID: 3}}
	vectors := map[store.FactID]store.Embedding{
		1: {Vector: []float32{1, 0}},
		3: {Vector: []float32{1, 0}},
	}
	got := nearestFirst(facts, vectors)
	if len(got) != 3 {
		t.Fatalf("nearestFirst() dropped a fact: %v", ids(got))
	}
	if got[len(got)-1].ID != 2 {
		t.Errorf("nearestFirst() = %v, want the fact with no vector last", ids(got))
	}
}

// Ordering a group must not lose a fact or add one, whatever the vectors say.
func TestNearestFirstHoldsEveryFact(t *testing.T) {
	for _, facts := range [][]store.Fact{
		nil,
		{{ID: 1}},
		{{ID: 1}, {ID: 2}},
		{{ID: 1}, {ID: 2}, {ID: 3}, {ID: 4}, {ID: 5}},
	} {
		got := nearestFirst(facts, map[store.FactID]store.Embedding{})
		if len(got) != len(facts) {
			t.Errorf("nearestFirst(%d facts) returned %d", len(facts), len(got))
		}
	}
}

func ids(facts []store.Fact) []store.FactID {
	out := make([]store.FactID, len(facts))
	for i, f := range facts {
		out[i] = f.ID
	}
	return out
}
