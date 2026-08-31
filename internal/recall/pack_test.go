package recall

import (
	"testing"

	"github.com/partite-ai/mnemonic/store"
)

// A record that does not fit in what remains is skipped, the best one
// included, and the records behind it fill the budget.
func TestPackSkipsARecordTooLargeForTheBudgetAndFillsItFromTheRest(t *testing.T) {
	cands := []Candidate{{Score: 1, Tokens: 3000}}
	for i := range 20 {
		cands = append(cands, Candidate{Score: 0.5 - float64(i)/100, Tokens: 20})
	}

	kept, left, spent := new(Engine).Pack(t.Context(), cands, 500, Boosts{}, true)
	if len(kept) != 20 {
		t.Errorf("Pack() kept %d records, want the twenty that fit", len(kept))
	}
	if spent != 400 {
		t.Errorf("Pack() spent %d of a budget of 500, want the 400 the twenty cost", spent)
	}
	for _, w := range kept {
		if w.At == 0 {
			t.Error("Pack() kept the record that does not fit")
		}
	}
	if len(left) != 1 || left[0].At != 0 {
		t.Errorf("Pack() left %v, want the record that does not fit", left)
	}
}

// When no record fits at all, the best one comes back whole. A recall that
// returns nothing reads the same as one that found nothing.
func TestPackTakesTheBestRecordWholeWhenNoneFits(t *testing.T) {
	cands := []Candidate{
		{Score: 0.5, Tokens: 2000},
		{Score: 1, Tokens: 3000},
	}

	kept, left, spent := new(Engine).Pack(t.Context(), cands, 500, Boosts{}, true)
	if len(kept) != 1 || kept[0].At != 1 {
		t.Fatalf("Pack() kept %v, want the best record", kept)
	}
	if spent != 3000 {
		t.Errorf("Pack() spent %d, want the 3000 of the record it took whole", spent)
	}
	if len(left) != 1 || left[0].At != 0 {
		t.Errorf("Pack() left %v, want the other record", left)
	}
}

func TestPackOfNothingKeepsNothing(t *testing.T) {
	kept, left, spent := new(Engine).Pack(t.Context(), nil, 500, Boosts{}, true)
	if len(kept) != 0 || len(left) != 0 || spent != 0 {
		t.Errorf("Pack() = %v, %v, %d, want nothing", kept, left, spent)
	}
}

// A record whose timeline states a fact takes the place of that fact, and the
// fact gives its room back. The record therefore fits wherever the room it
// frees is enough for it, even where what remains of the budget is not.
func TestPackTakesARecordThatTheFactsItStatesMakeRoomFor(t *testing.T) {
	// The fact scores highest and is packed first. The observation states it,
	// costs more than the budget has left, and costs less than the budget once
	// the fact gives its room back.
	cands := []Candidate{
		{Score: 1, Tokens: 90, Fact: 7},
		{Score: 0.9, Tokens: 130, Covers: []store.FactID{7}},
	}

	kept, left, spent := new(Engine).Pack(t.Context(), cands, 150, Boosts{}, true)
	if len(kept) != 1 || kept[0].At != 1 {
		t.Fatalf("Pack() kept %v, want the record that states the fact", kept)
	}
	if spent != 130 {
		t.Errorf("Pack() spent %d, want the 130 the record costs", spent)
	}
	if len(left) != 1 || left[0].At != 0 {
		t.Errorf("Pack() left %v, want the fact that the record states", left)
	}
}

// A record that the room of its facts still cannot pay for is passed over, and
// those facts stay.
func TestPackKeepsTheFactsWhereTheRecordThatStatesThemStillDoesNotFit(t *testing.T) {
	cands := []Candidate{
		{Score: 1, Tokens: 90, Fact: 7},
		{Score: 0.9, Tokens: 400, Covers: []store.FactID{7}},
	}

	kept, _, spent := new(Engine).Pack(t.Context(), cands, 150, Boosts{}, false)
	if len(kept) != 1 || kept[0].At != 0 {
		t.Fatalf("Pack() kept %v, want the fact", kept)
	}
	if spent != 90 {
		t.Errorf("Pack() spent %d, want the 90 the fact costs", spent)
	}
}
