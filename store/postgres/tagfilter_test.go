package postgres

import (
	"context"
	"slices"
	"testing"

	"github.com/partite-ai/mnemonic"
	"github.com/partite-ai/mnemonic/store"
)

// A filter returns a record that matches every key it names, and a record
// matches a key when it has that key with any one of the listed values. So the
// values of one key are alternatives and the keys are all required, which is
// the shape a caller needs: a request tagged team:engineering and team:ui reads
// either team, and a request tagged company:acme and user:bob reads what has
// both.
func TestAFilterIsEveryKeyAndAnyValueOfEach(t *testing.T) {
	s := open(t)
	chunk, _ := factPartition(t, s)
	var ids []store.FactID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		audience := store.ScopeID(declareScope(t, "tenant",
			mnemonic.Scope{Key: "audience", Match: "team"}).ID)
		of := func(text string, vector []float32, tags ...store.Tag) store.FactInput {
			in := fact(text, vector)
			in.Tags = tags
			return in
		}
		var err error
		ids, err = putFacts(ctx, tx, chunk, audience, []store.FactInput{
			of("engineering", near,
				store.Tag{Key: "team", Value: "engineering"},
				store.Tag{Key: "company", Value: "acme"}),
			of("ui", []float32{0.95, 0.05, 0},
				store.Tag{Key: "team", Value: "ui"},
				store.Tag{Key: "company", Value: "acme"}),
			of("sales", far,
				store.Tag{Key: "team", Value: "sales"},
				store.Tag{Key: "company", Value: "widgets"}),
		})
		return err
	}); err != nil {
		t.Fatalf("write the facts: %v", err)
	}
	facts := []store.RecordType{store.RecordFact}

	// Two values of one key read either.
	got := nearestOf(t, s, store.RecallFilter{
		Types: facts,
		Tags:  []store.TagMatch{store.MatchTag("team", "engineering", "ui")},
	}, 10)
	if want := []int64{int64(ids[0]), int64(ids[1])}; !slices.Equal(got, want) {
		t.Errorf("the search of either team found %v, want %v", got, want)
	}

	// Two keys read what carries both.
	got = nearestOf(t, s, store.RecallFilter{
		Types: facts,
		Tags: []store.TagMatch{
			store.MatchTag("company", "acme"),
			store.MatchTag("team", "sales"),
		},
	}, 10)
	if len(got) != 0 {
		t.Errorf("the search of acme and sales found %v, want none: no fact carries both", got)
	}
	got = nearestOf(t, s, store.RecallFilter{
		Types: facts,
		Tags: []store.TagMatch{
			store.MatchTag("company", "acme"),
			store.MatchTag("team", "engineering", "ui"),
		},
	}, 10)
	if want := []int64{int64(ids[0]), int64(ids[1])}; !slices.Equal(got, want) {
		t.Errorf("the search of acme and either team found %v, want %v", got, want)
	}

	// A match with no values reads nothing.
	got = nearestOf(t, s, store.RecallFilter{
		Types: facts,
		Tags:  []store.TagMatch{store.MatchTag("team")},
	}, 10)
	if len(got) != 0 {
		t.Errorf("the search of a key with no value found %v, want none", got)
	}
}

// A fact holds one row of fact_tags for each pair, so it holds as many values
// of one key as its source did. An intersection over that key is therefore
// satisfiable: the facts that hold every value the filter names come back.
//
// The key that the scope writes is the exception. The tag of a pass replaced
// what the source held under that key, so a record holds one value of it and a
// filter that names two matches nothing.
func TestAFilterOfTwoValuesOfOneKey(t *testing.T) {
	s := open(t)
	chunk, _ := factPartition(t, s)
	var ids []store.FactID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		audience := store.ScopeID(declareScope(t, "tenant",
			mnemonic.Scope{Key: "audience", Match: "team"}).ID)
		both := fact("Bob moved", near)
		both.Tags = []store.Tag{
			{Key: "team", Value: "engineering"},
			{Key: "team", Value: "ui"},
			{Key: "audience", Value: "engineering"},
		}
		one := fact("Alice moved", far)
		one.Tags = []store.Tag{
			{Key: "team", Value: "engineering"},
			{Key: "audience", Value: "engineering"},
		}
		var err error
		ids, err = putFacts(ctx, tx, chunk, audience, []store.FactInput{both, one})
		return err
	}); err != nil {
		t.Fatalf("write the facts: %v", err)
	}

	// Both values of the team key: only the fact that holds both comes back.
	got := nearestOf(t, s, store.RecallFilter{
		Types: []store.RecordType{store.RecordFact},
		Tags:  []store.TagMatch{store.MatchTag("team", "engineering"), store.MatchTag("team", "ui")},
	}, 10)
	if want := []int64{int64(ids[0])}; !slices.Equal(got, want) {
		t.Errorf("the search of both values found %v, want the fact that holds both %v", got, want)
	}

	// Two values of the key the scope writes: a record holds one, so nothing.
	got = nearestOf(t, s, store.RecallFilter{
		Types: []store.RecordType{store.RecordFact},
		Tags:  []store.TagMatch{store.MatchTag("audience", "engineering"), store.MatchTag("audience", "ui")},
	}, 10)
	if len(got) != 0 {
		t.Errorf("the search of two values of the key the scope writes found %v, want none", got)
	}
}
