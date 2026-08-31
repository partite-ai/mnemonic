package resolve

import (
	"maps"
	"slices"
	"testing"
	"time"
)

func TestTrigramsOfAShortName(t *testing.T) {
	got := slices.Sorted(maps.Keys(Trigrams("cat")))
	want := []string{"__c", "_ca", "at_", "cat"}
	if !slices.Equal(got, want) {
		t.Errorf("Trigrams(cat) = %v, want %v", got, want)
	}
}

func TestPaddedIsWhatAnIndexHolds(t *testing.T) {
	if got := Padded("John Smith"); got != "__john_ __smith_" {
		t.Errorf("Padded() = %q", got)
	}
	if got := Padded("GPT-4"); got != "__gpt_ __4_" {
		t.Errorf("Padded() = %q", got)
	}
}

func TestDecoratedFormsOfOneNameShareTrigrams(t *testing.T) {
	if got := TrigramSimilarity(Trigrams("GPT-4"), Trigrams("GPT 4")); got != 1 {
		t.Errorf("similarity = %v, want the same set for the same words", got)
	}
}

func TestNameSimilarityIsRatcliffObershelp(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want float64
	}{
		{"cat", "cat", 1},
		{"corp", "corporation", 0.53},
		{"john", "jane", 0.50},
		{"Tigran", "Iran", 0.80},
	} {
		got := NameSimilarity(c.a, c.b)
		if diff := got - c.want; diff > 0.01 || diff < -0.01 {
			t.Errorf("NameSimilarity(%q, %q) = %.2f, want %.2f", c.a, c.b, got, c.want)
		}
	}
}

func TestTheGatesRejectWhatTheDesignSays(t *testing.T) {
	// The word gate: one shared long word must not carry a differing short one.
	if WordGate("John Smith", "Jane Smith") {
		t.Error("the word gate paired John with Jane")
	}
	// The prefix rule admits an abbreviation.
	if !WordGate("Acme Corp", "Acme Corporation") {
		t.Error("the word gate rejected an abbreviation")
	}
	// The trigram gate stops name similarity misfiring on a short name.
	if got := TrigramSimilarity(Trigrams("Tigran"), Trigrams("Iran")); got >= TrigramGate {
		t.Errorf("Tigran against Iran is %.2f by trigram, want it below the gate", got)
	}
}

// Two names that arrive together are one entity by the same gates as a name
// and a candidate. A shared surname carries John Smithson and Jane Smithson
// over the trigram threshold, and the word gate keeps them apart.
func TestNamesThatArriveTogetherPassTheWordGate(t *testing.T) {
	if got := TrigramSimilarity(Trigrams("John Smithson"), Trigrams("Jane Smithson")); got < TogetherThreshold {
		t.Fatalf("the trigram similarity is %.3f, want one over the threshold for this test to hold", got)
	}
	for _, tt := range []struct {
		a, b string
		want bool
	}{
		{"John Smithson", "Jane Smithson", false},
		{"GPT-4", "GPT 4", true},
		{"Acme Corp", "Acme Corporation", true},
	} {
		if got := Together(tt.a, tt.b); got != tt.want {
			t.Errorf("Together(%q, %q) = %v, want %v", tt.a, tt.b, got, tt.want)
		}
	}
}

func TestAnIdenticalTrigramSetScoresAtTheTop(t *testing.T) {
	m := Mention{Name: "GPT 4"}
	c := Candidate{ID: 1, Name: "GPT-4", Trigrams: Trigrams("GPT-4")}
	if got := Score(m, Trigrams(m.Name), c); got != 1 {
		t.Errorf("Score() = %v, want the top for one name written two ways", got)
	}
}

func TestAGatedCandidateScoresZero(t *testing.T) {
	m := Mention{Name: "John Smith"}
	c := Candidate{ID: 1, Name: "Jane Smith", Trigrams: Trigrams("Jane Smith")}
	if got := Score(m, Trigrams(m.Name), c); got != 0 {
		t.Errorf("Score() = %v, want zero for a candidate the word gate drops", got)
	}
}

func TestCoOccurrenceWeighsARareNameAboveAHub(t *testing.T) {
	m := Mention{Name: "Bob Smith", Beside: []int64{7}}
	rare := Candidate{
		ID: 1, Name: "Bob Smyth", Trigrams: Trigrams("Bob Smyth"),
		Beside: map[int64]int64{7: 1},
	}
	hub := Candidate{
		ID: 2, Name: "Bob Smyth", Trigrams: Trigrams("Bob Smyth"),
		Beside: map[int64]int64{7: 10000},
	}
	if Score(m, Trigrams(m.Name), rare) <= Score(m, Trigrams(m.Name), hub) {
		t.Error("a name seen beside everything votes as strongly as a rare one")
	}
}

func TestRecencyAppliesInsideItsWindowOnly(t *testing.T) {
	now := time.Now()
	if got := recency(now, now); got != 1 {
		t.Errorf("recency at the same moment = %v, want 1", got)
	}
	if got := recency(now, now.Add(-RecencyWindow)); got != 0 {
		t.Errorf("recency at the edge = %v, want 0", got)
	}
	if got := recency(now, now.Add(-2*RecencyWindow)); got != 0 {
		t.Errorf("recency outside the window = %v, want 0", got)
	}
}

func TestBestTakesNoCandidateBelowTheThreshold(t *testing.T) {
	m := Mention{Name: "Priya Raman"}
	far := Candidate{ID: 1, Name: "Peter Ramsay", Trigrams: Trigrams("Peter Ramsay")}
	if _, _, ok := Best(m, []Candidate{far}); ok {
		t.Error("Best() merged onto a candidate below the threshold")
	}
}

func TestBestTakesTheCandidateAtTheThreshold(t *testing.T) {
	m := Mention{Name: "GPT 4"}
	same := Candidate{ID: 9, Name: "GPT-4", Trigrams: Trigrams("GPT-4")}
	got, score, ok := Best(m, []Candidate{same})
	if !ok || got.ID != 9 {
		t.Errorf("Best() = %v %v %v, want the entity for one name written two ways", got, score, ok)
	}
}

func TestKeyAndNormalize(t *testing.T) {
	if got := Normalize("  John   Smith \n"); got != "John Smith" {
		t.Errorf("Normalize() = %q", got)
	}
	if got := Key("  John   Smith "); got != "john smith" {
		t.Errorf("Key() = %q", got)
	}
}
