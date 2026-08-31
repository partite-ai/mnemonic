package recall

import (
	"testing"

	"github.com/partite-ai/mnemonic/store"
)

func TestTheGraphIsSeededByMeaningAlone(t *testing.T) {
	ref := func(id int64) store.RecordRef {
		return store.RecordRef{Type: store.RecordFact, ID: id}
	}
	f := newFusion(20)
	// The words found 1 and 2; the meaning found 3, 2 and 4, in that order.
	f.add(armText, []store.RecordRef{ref(1), ref(2)})
	f.add(armMeaning, []store.RecordRef{ref(3), ref(2), ref(4)})

	got := f.seedsOf(armMeaning)
	want := []store.RecordRef{ref(3), ref(2), ref(4)}
	if len(got) != len(want) {
		t.Fatalf("seedsOf(meaning) = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			// The order is the order that arm put them in, not the order the
			// records were first seen.
			t.Errorf("seed %d is %v, want %v", i, got[i], want[i])
		}
	}
	// A record only the words found is not a seed.
	for _, s := range got {
		if s == ref(1) {
			t.Error("a record that only the words found was used as a seed")
		}
	}
	// Every record either arm found is in the set the arms have reached.
	if len(f.seeds()) != 4 {
		t.Errorf("seeds() = %d records, want all four", len(f.seeds()))
	}
}
