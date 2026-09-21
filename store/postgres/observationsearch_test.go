package postgres

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/partite-ai/mnemonic/store"
)

// The vector and the format that every observation of these tests holds. A
// search by meaning returns them all, so the number of facts under each one is
// what separates them.
var (
	minFactsFormat = store.EmbeddingFormat{Model: "test", Dimensions: 3}
	minFactsVector = []float32{1, 0, 0}
)

// minFactsDay is the period of both observations.
var minFactsDay = time.Date(2024, 3, 15, 0, 0, 0, 0, time.UTC)

// observationsUnderFacts writes one observation under a single fact and one
// under two. They hold the same word, the same vector and the same period, so
// every arm returns both.
func observationsUnderFacts(t *testing.T, s *Store) (single, pair store.ObservationID) {
	t.Helper()
	facts, pass := consolidated(t, s,
		"Bob mentioned Lisbon", "Bob moved to Lisbon", "Bob lives in Lisbon")
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		var err error
		single, err = tx.CreateObservation(ctx, store.ObservationCreate{
			Scope: pass.Scope, ScopeTag: allTag, Class: store.ClassWorld,
			Topic: "what Bob said", Text: "Bob mentioned Lisbon.",
			Facts: facts[:1], Tokens: 8,
			Period:     store.TimeRange{Start: minFactsDay, End: minFactsDay},
			Embeddings: []store.Embedding{{Format: minFactsFormat, Vector: minFactsVector}},
		})
		if err != nil {
			return err
		}
		pair, err = tx.CreateObservation(ctx, store.ObservationCreate{
			Scope: pass.Scope, ScopeTag: allTag, Class: store.ClassWorld,
			Topic: "where Bob lives", Text: "Bob moved to Lisbon and lives there.",
			Facts: facts[1:], Tokens: 8,
			Period:     store.TimeRange{Start: minFactsDay, End: minFactsDay},
			Embeddings: []store.Embedding{{Format: minFactsFormat, Vector: minFactsVector}},
		})
		return err
	}); err != nil {
		t.Fatalf("write the observations: %v", err)
	}
	return single, pair
}

// observationRefs returns the observations of a search, in its order.
func observationRefs(refs []store.RecordRef) []int64 {
	var out []int64
	for _, r := range refs {
		if r.Type == store.RecordObservation {
			out = append(out, r.ID)
		}
	}
	return out
}

// A fact and an observation hold the tag of their scope beside their vectors,
// and every tag they carry.
func TestAVectorHoldsTheScopeTagOfItsRecord(t *testing.T) {
	s := open(t)
	facts, pass := consolidated(t, s, "Bob moved to Lisbon", "Bob rents a flat")
	bob := store.Tag{Key: "user", Value: "bob"}
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		if err := tx.PutEmbeddings(ctx, []store.RecordEmbedding{{
			Ref:       store.RecordRef{Type: store.RecordFact, ID: int64(facts[0])},
			Embedding: store.Embedding{Format: minFactsFormat, Vector: minFactsVector},
		}}); err != nil {
			return err
		}
		_, err := tx.CreateObservation(ctx, store.ObservationCreate{
			Scope: pass.Scope, ScopeTag: bob, Class: store.ClassWorld,
			Topic: "where Bob lives", Text: "Bob moved to Lisbon and rents a flat.",
			Facts: facts, Tokens: 8,
			Embeddings: []store.Embedding{{Format: minFactsFormat, Vector: minFactsVector}},
		})
		return err
	}); err != nil {
		t.Fatalf("write the vectors: %v", err)
	}

	if got := vectors(t, s, 3, "subject_type = 'fact' AND scope_key = $2 AND scope_value = $3",
		allTag.Key, allTag.Value); got != 1 {
		t.Errorf("%d vectors of facts hold the tag of the unsliced scope, want the one written", got)
	}
	if got := vectors(t, s, 3, "subject_type = 'observation' AND scope_key = 'user' AND scope_value = 'bob'"); got != 1 {
		t.Errorf("%d vectors of observations hold user:bob, want the one written", got)
	}
	// The tags of a row are every tag of its record, and a tag it does not hold
	// matches nothing.
	if got := vectors(t, s, 3, "subject_type = 'fact' AND tags @> jsonb_build_array(jsonb_build_array(CAST($2 AS text), CAST($3 AS text)))",
		allTag.Key, allTag.Value); got != 1 {
		t.Errorf("%d vectors of facts carry the all tag, want the one written", got)
	}
	if got := vectors(t, s, 3, "tags @> jsonb_build_array(jsonb_build_array('user', 'bo'))"); got != 0 {
		t.Errorf("%d vectors match a part of a tag, want none", got)
	}
}

// A search of the observations of one scope tag returns the nearest of that
// tag. The nearest vectors of the whole partition belong to other tags here,
// and a search that took them first and narrowed them after would find nothing.
func TestASearchOfObservationsByTagReadsTheVectorsOfThatTag(t *testing.T) {
	s := open(t)
	facts, pass := consolidated(t, s, "one", "two", "three", "four")
	alice := store.Tag{Key: "user", Value: "alice"}
	bob := store.Tag{Key: "user", Value: "bob"}
	var wanted store.ObservationID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		// Three observations of alice lie exactly on the query.
		for i := range 3 {
			if _, err := tx.CreateObservation(ctx, store.ObservationCreate{
				Scope: pass.Scope, ScopeTag: alice, Class: store.ClassWorld,
				Topic: "alice", Text: "an observation of alice", Facts: facts[i : i+1], Tokens: 8,
				Embeddings: []store.Embedding{{Format: minFactsFormat, Vector: minFactsVector}},
			}); err != nil {
				return err
			}
		}
		// The observation of bob lies a little further away.
		var err error
		wanted, err = tx.CreateObservation(ctx, store.ObservationCreate{
			Scope: pass.Scope, ScopeTag: bob, Class: store.ClassWorld,
			Topic: "bob", Text: "an observation of bob", Facts: facts[3:], Tokens: 8,
			Embeddings: []store.Embedding{{Format: minFactsFormat, Vector: []float32{0.9, 0.1, 0}}},
		})
		return err
	}); err != nil {
		t.Fatalf("write the observations: %v", err)
	}

	got := search(t, s, func(ctx context.Context, tx store.ReadTx) ([]store.RecordRef, error) {
		return nearestRefs(ctx, tx, store.RecallFilter{
			Types: []store.RecordType{store.RecordObservation}, Tags: []store.TagMatch{store.MatchTag(bob.Key, bob.Value)},
		}, store.Embedding{Format: minFactsFormat, Vector: minFactsVector}, 2)
	})
	if want := []int64{int64(wanted)}; !slices.Equal(observationRefs(got), want) {
		t.Errorf("the search of user:bob found %v, want the observation of bob", got)
	}
}

func TestTheSearchByMeaningLeavesOutAnObservationUnderOneFact(t *testing.T) {
	s := open(t)
	_, pair := observationsUnderFacts(t, s)

	got := search(t, s, func(ctx context.Context, tx store.ReadTx) ([]store.RecordRef, error) {
		return nearestRefs(ctx, tx, store.RecallFilter{
			Types: []store.RecordType{store.RecordObservation}, MinFacts: 2,
		}, store.Embedding{Format: minFactsFormat, Vector: minFactsVector}, 10)
	})
	if want := []int64{int64(pair)}; !slices.Equal(observationRefs(got), want) {
		t.Errorf("the search by meaning found %v, want only the observation under two facts", got)
	}

	every := search(t, s, func(ctx context.Context, tx store.ReadTx) ([]store.RecordRef, error) {
		return nearestRefs(ctx, tx, store.RecallFilter{
			Types: []store.RecordType{store.RecordObservation},
		}, store.Embedding{Format: minFactsFormat, Vector: minFactsVector}, 10)
	})
	if len(observationRefs(every)) != 2 {
		t.Errorf("a search that names no floor found %v, want both observations", every)
	}
}

func TestTheSearchOverWordsLeavesOutAnObservationUnderOneFact(t *testing.T) {
	s := open(t, WithCommonTerms(1))
	_, pair := observationsUnderFacts(t, s)

	got := search(t, s, func(ctx context.Context, tx store.ReadTx) ([]store.RecordRef, error) {
		return refsOf(tx.SearchText(ctx, store.RecallFilter{Types: []store.RecordType{store.RecordObservation}, MinFacts: 2}, "Lisbon", nil, 10))
	})
	if want := []int64{int64(pair)}; !slices.Equal(observationRefs(got), want) {
		t.Errorf("the search over words found %v, want only the observation under two facts", got)
	}
}
