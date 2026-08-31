package recall

import (
	"slices"
	"testing"
	"time"

	"github.com/partite-ai/mnemonic/store"
)

// meaningFusion returns a fusion whose meaning arm found these records, in this
// order.
func meaningFusion(refs ...store.RecordRef) *fusion {
	f := newFusion(20)
	f.add(armMeaning, refs)
	return f
}

func fact(id int64) store.RecordRef {
	return store.RecordRef{Type: store.RecordFact, ID: id}
}

func observation(id int64) store.RecordRef {
	return store.RecordRef{Type: store.RecordObservation, ID: id}
}

func chunk(id int64) store.RecordRef {
	return store.RecordRef{Type: store.RecordChunk, ID: id}
}

// A recall that returns facts walks the graph out from facts. An observation
// names the entities of every fact under it, so a walk from one reaches much
// further than the claim that matched. A recall that returns observations alone
// has no fact to seed from, and seeds from the observations. Either way the
// walk starts from no more than the nearest few.
func TestTheGraphSeedsFromOneKindAndStopAtTheirLimit(t *testing.T) {
	for _, c := range []struct {
		types []store.RecordType
		kind  store.RecordType
	}{
		{nil, store.RecordFact},
		{[]store.RecordType{store.RecordFact}, store.RecordFact},
		{[]store.RecordType{store.RecordFact, store.RecordObservation}, store.RecordFact},
		{[]store.RecordType{store.RecordObservation, store.RecordFact}, store.RecordFact},
		{[]store.RecordType{store.RecordObservation}, store.RecordObservation},
	} {
		got := graphSeedsOf(store.RecallFilter{Types: c.types})
		if want := (store.GraphSeeds{Kind: c.kind, Count: graphSeeds}); got != want {
			t.Errorf("a recall of %v seeds the graph from %+v, want %+v", c.types, got, want)
		}
	}
}

// The boosts decide the order the budget is filled in. A boost that ran after
// the packing would set a number on each record and change nothing about which
// records a recall returns.
//
// A boost reorders records of similar relevance and cannot lift a weak match
// above a strong one, so the record it moves is one the fusion put beside the
// records it passes.
func TestTheBoostsDecideTheOrderTheBudgetIsFilledIn(t *testing.T) {
	const of = 100
	const recent = 50 // where the merged list put the one said today
	cands := make([]Candidate, of)
	for i := range of {
		at := time.Now().AddDate(-2, 0, 0)
		if i == recent {
			at = time.Now()
		}
		// The merge weighed the candidates by their place in it, which is
		// what a caller passes for an interleaved order.
		cands[i] = Candidate{Said: at, Tokens: 10, Score: relevance(i, of)}
	}

	got := new(Engine).weigh(cands, DefaultBoosts())
	if len(got) != of {
		t.Fatalf("weigh() returned %d records, want %d", len(got), of)
	}
	place := make(map[int]int, len(got))
	for i, w := range got {
		place[w.At] = i
	}
	moved, ahead := recent, recent-1
	if place[moved] >= place[ahead] {
		t.Errorf("the record said today is %d and the one before it in the merged list is %d, "+
			"want the recent one first", place[moved], place[ahead])
	}
	if place[moved] >= recent {
		t.Errorf("the record said today is %d, want it ahead of the %d the merge gave it",
			place[moved], recent)
	}
	// A record the boosts leave alone keeps the place the merge gave it.
	if place[0] != 0 {
		t.Errorf("the first of the merged list is %d, want it still first", place[0])
	}
}

func TestInterleaveGivesTheTopOfEachArmAPlace(t *testing.T) {
	ref := func(id int64) store.RecordRef {
		return store.RecordRef{Type: store.RecordObservation, ID: id}
	}
	f := newFusion(20)
	f.add(armText, []store.RecordRef{ref(1), ref(2), ref(3)})
	f.add(armMeaning, []store.RecordRef{ref(4), ref(1)})
	// Both arms ran over every record here, so a record an arm did not return
	// is one it put below what it did return. A merge by rank reads that.
	f.ran(armText)
	f.ran(armMeaning)

	got := f.interleave()
	order := make([]int64, len(got))
	for i, r := range got {
		order[i] = r.Ref.ID
	}
	// The first of each arm, then the second of each, and a record that two
	// arms returned takes its higher place.
	if !slices.Equal(order, []int64{1, 4, 2, 3}) {
		t.Errorf("interleave() = %v, want 1, 4, 2 and 3", order)
	}

	// Reciprocal rank fusion puts the record that both arms found first, and it
	// ranks the top of the second arm below the records that one arm found
	// twice over.
	ranked := f.rank()
	if ranked[0].Ref.ID != 1 {
		t.Errorf("rank() put %d first, want the record that both arms returned", ranked[0].Ref.ID)
	}
}

// A chunk that the search over meaning could not reach takes an estimate of
// what that search would have said, and a chunk it reached and left out takes
// nothing.
func TestAChunkTheSearchOverMeaningCouldNotReachTakesAnEstimate(t *testing.T) {
	f := newFusion(20)
	// The words found 1 to 4, and the meaning found 1 and 2. Chunk 3 holds no
	// embedding, and chunk 4 holds one.
	f.add(armText, []store.RecordRef{chunk(1), chunk(2), chunk(3), chunk(4)})
	f.add(armMeaning, []store.RecordRef{chunk(1), chunk(2)})
	f.ran(armText)
	f.ran(armMeaning)
	attributes := make(map[store.RecordRef]store.RankAttributes)
	for id := int64(1); id <= 4; id++ {
		attributes[chunk(id)] = store.RankAttributes{Ref: chunk(id), Embedded: id != 3}
	}
	coverChunks(f, attributes, store.EmbeddingFormat{Model: "m", Dimensions: 3})

	bare, left := f.ranksOf(chunk(3)), f.ranksOf(chunk(4))
	if bare.Meaning.Absent <= 0 {
		t.Errorf("the chunk with no embedding takes %v from the search over meaning, want an estimate",
			bare.Meaning.Absent)
	}
	if left.Meaning.Absent != 0 {
		t.Errorf("the chunk the search left out takes %v, want nothing", left.Meaning.Absent)
	}
	// The estimate lifts the chunk above where the same places would put a
	// chunk the search left out.
	passed := bare
	passed.Meaning.Absent = 0
	if Score(bare) <= Score(passed) {
		t.Errorf("the chunk with no embedding scores %v, and left out it would score %v, want it higher",
			Score(bare), Score(passed))
	}
}

// The estimate that stands in for a chunk the search over meaning could not
// reach is how often the two searches returned one record, times what a place
// in the meaning list is worth on average. It is nothing where a search
// returned nothing, and nothing where the searches agree on nothing, and it
// rises with agreement.
func TestTheEstimateRisesWithHowFarTheSearchesAgree(t *testing.T) {
	estimate := func(text, meaning []store.RecordRef) float64 {
		f := newFusion(20)
		f.add(armText, text)
		f.add(armMeaning, meaning)
		f.ran(armText)
		f.ran(armMeaning)
		return f.expect()
	}
	one, two, three, four := chunk(1), chunk(2), chunk(3), chunk(4)

	if got := estimate(nil, []store.RecordRef{one, two}); got != 0 {
		t.Errorf("a search over words that returned nothing gives an estimate of %v, want none", got)
	}
	if got := estimate([]store.RecordRef{one, two}, nil); got != 0 {
		t.Errorf("a search over meaning that returned nothing gives an estimate of %v, want none", got)
	}
	if got := estimate([]store.RecordRef{one, two}, []store.RecordRef{three, four}); got != 0 {
		t.Errorf("searches that agree on nothing give an estimate of %v, want none", got)
	}

	half := estimate([]store.RecordRef{one, two, three, four}, []store.RecordRef{one, two})
	whole := estimate([]store.RecordRef{one, two}, []store.RecordRef{one, two})
	if half <= 0 {
		t.Errorf("searches that agree on half give an estimate of %v, want one above nothing", half)
	}
	if whole <= half {
		t.Errorf("searches that agree on everything give %v, and on half %v, want the first higher",
			whole, half)
	}
	// A place of the meaning list is worth at most what the first place is
	// worth, which is one, so the estimate never exceeds it.
	if whole > 1 {
		t.Errorf("the estimate is %v, want no more than the first place of a search is worth", whole)
	}
}
