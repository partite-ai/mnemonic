package postgres

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/partite-ai/mnemonic/store"
)

// searchFormat is the format of every vector these tests write, and near and
// far are the two vectors they write: a query of near finds a record of near
// before a record of far.
var (
	searchFormat = store.EmbeddingFormat{Model: "test", Dimensions: 3}
	near         = []float32{1, 0, 0}
	far          = []float32{0.9, 0.1, 0}
)

// factsWith writes one fact for each input in one scope, with a vector each.
func factsWith(t *testing.T, s *Store, chunk store.ChunkID, scope store.ScopeID, in ...store.FactInput) []store.FactID {
	t.Helper()
	var ids []store.FactID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		var err error
		ids, err = putFacts(ctx, tx, chunk, scope, in)
		return err
	}); err != nil {
		t.Fatalf("write the facts: %v", err)
	}
	return ids
}

// fact returns a fact of the global scope with a vector and the tags given.
func fact(text string, vector []float32, tags ...store.Tag) store.FactInput {
	return store.FactInput{
		Text: text, Class: store.ClassWorld, Origin: store.OriginStated,
		ObservedAt: time.Date(2024, 3, 15, 12, 0, 0, 0, time.UTC),
		Tags:       append([]store.Tag{globalTag}, tags...), Tokens: 4,
		Embeddings: []store.Embedding{{Format: searchFormat, Vector: vector}},
	}
}

// nearestOf returns the identities that a search by meaning of near found, in
// its order.
func nearestOf(t *testing.T, s *Store, f store.RecallFilter, limit int) []int64 {
	t.Helper()
	var out []int64
	for _, ref := range search(t, s, func(ctx context.Context, tx store.ReadTx) ([]store.RecordRef, error) {
		return nearestRefs(ctx, tx, f, store.Embedding{Format: searchFormat, Vector: near}, limit)
	}) {
		out = append(out, ref.ID)
	}
	return out
}

// A tag filter is in the search, so the nearest facts that carry the tag come
// back however many nearer facts carry none.
func TestASearchByMeaningFindsATaggedFactBehindNearerOnes(t *testing.T) {
	s := open(t)
	chunk, pass := factPartition(t, s)
	var in []store.FactInput
	for range 5 {
		in = append(in, fact("a fact of no project", near))
	}
	in = append(in, fact("a fact of the project", far, store.Tag{Key: "project", Value: "x"}))
	ids := factsWith(t, s, chunk, pass.Scope, in...)

	got := nearestOf(t, s, store.RecallFilter{
		Types: []store.RecordType{store.RecordFact},
		Tags:  []store.Tag{{Key: "project", Value: "x"}},
	}, 2)
	if want := []int64{int64(ids[5])}; !slices.Equal(got, want) {
		t.Errorf("the search of project:x found %v, want %v", got, want)
	}
}

// A fact that another fact replaced is left out of a search by meaning, and it
// comes back once the fact that replaced it is removed.
func TestASearchByMeaningLeavesOutAMergedFactUntilItStandsAgain(t *testing.T) {
	s := open(t)
	chunk, pass := factPartition(t, s)
	ids := factsWith(t, s, chunk, pass.Scope,
		fact("Bob moved to Lisbon", near), fact("Bob moved to Lisbon in March", far))
	facts := store.RecallFilter{Types: []store.RecordType{store.RecordFact}}

	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		return tx.MarkMerged(ctx, []store.FactMerge{{Fact: ids[0], Into: ids[1]}})
	}); err != nil {
		t.Fatalf("MarkMerged() = %v", err)
	}
	if got, want := nearestOf(t, s, facts, 10), []int64{int64(ids[1])}; !slices.Equal(got, want) {
		t.Errorf("the search found %v after the merge, want only the fact that stands %v", got, want)
	}

	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		return tx.DeleteFacts(ctx, ids[1:])
	}); err != nil {
		t.Fatalf("DeleteFacts() = %v", err)
	}
	if got, want := nearestOf(t, s, facts, 10), []int64{int64(ids[0])}; !slices.Equal(got, want) {
		t.Errorf("the search found %v once the fact stood again, want %v", got, want)
	}
}

// The count of the facts under an observation follows the facts that join it
// and leave it, and a search that asks for a floor reads that count.
func TestASearchByMeaningReadsHowManyFactsAnObservationHolds(t *testing.T) {
	s := open(t)
	facts, pass := consolidated(t, s, "Bob moved to Lisbon", "Bob rents a flat", "Bob paints")
	var id store.ObservationID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		var err error
		id, err = tx.CreateObservation(ctx, store.ObservationCreate{
			Scope: pass.Scope, ScopeTag: globalTag, Class: store.ClassWorld,
			Topic: "Bob", Text: "Bob moved to Lisbon.", Facts: facts[:1], Tokens: 8,
			Embeddings: []store.Embedding{{Format: searchFormat, Vector: near}},
		})
		return err
	}); err != nil {
		t.Fatalf("CreateObservation() = %v", err)
	}
	floor := store.RecallFilter{Types: []store.RecordType{store.RecordObservation}, MinFacts: 2}
	if got := nearestOf(t, s, floor, 10); len(got) != 0 {
		t.Errorf("the search found %v under one fact, want nothing below the floor", got)
	}

	// A fact joins the observation, and its vector is not written again.
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		_, err := tx.(*writeTx).conn.Exec(ctx,
			`INSERT INTO observation_facts (observation_id, fact_id) VALUES ($1, $2)`, int64(id), int64(facts[1]))
		return err
	}); err != nil {
		t.Fatalf("link a fact: %v", err)
	}
	if got, want := nearestOf(t, s, floor, 10), []int64{int64(id)}; !slices.Equal(got, want) {
		t.Errorf("the search found %v under two facts, want %v", got, want)
	}

	// A fact under it is removed.
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		return tx.DeleteFacts(ctx, facts[1:2])
	}); err != nil {
		t.Fatalf("DeleteFacts() = %v", err)
	}
	if got := nearestOf(t, s, floor, 10); len(got) != 0 {
		t.Errorf("the search found %v once a fact left, want nothing below the floor", got)
	}
}

// A time window is read from the record, and the search returns the nearest of
// the records in the window.
func TestASearchByMeaningReadsTheTimeWindowFromTheRecord(t *testing.T) {
	s := open(t)
	chunk, pass := factPartition(t, s)
	old := fact("Bob lived in Porto", near)
	old.ObservedAt = time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	recent := fact("Bob lives in Lisbon", far)
	recent.ObservedAt = time.Date(2024, 6, 1, 0, 0, 0, 0, time.UTC)
	ids := factsWith(t, s, chunk, pass.Scope, old, recent)

	got := nearestOf(t, s, store.RecallFilter{
		Types:      []store.RecordType{store.RecordFact},
		TimeWindow: store.TimeWindow{From: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)},
	}, 1)
	if want := []int64{int64(ids[1])}; !slices.Equal(got, want) {
		t.Errorf("the search of 2024 found %v, want %v", got, want)
	}
}

// ScopeTags narrows to the facts a scope produced for one value, and Tags
// matches any tag a fact carries. A fact of the global scope that came from a
// document tagged user:bob carries user:bob, so Tags returns it and ScopeTags
// does not. Every arm and the measure agree.
func TestScopeTagsNarrowToTheFactsThatAScopeProduced(t *testing.T) {
	s := open(t)
	chunk, pass := factPartition(t, s)
	var user store.ScopeID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		var err error
		user, err = tx.CreateScope(ctx, store.Scope{Key: "user", Name: "The user"})
		return err
	}); err != nil {
		t.Fatalf("CreateScope() = %v", err)
	}
	bob := store.Tag{Key: "user", Value: "bob"}
	global := factsWith(t, s, chunk, pass.Scope, fact("Bob moved to Lisbon", near, bob))
	scoped := fact("Bob moved to Lisbon", far)
	scoped.Tags = []store.Tag{bob}
	ofUser := factsWith(t, s, chunk, user, scoped)

	facts := []store.RecordType{store.RecordFact}
	byScope := store.RecallFilter{Types: facts, ScopeTags: []store.Tag{bob}}
	byTag := store.RecallFilter{Types: facts, Tags: []store.Tag{bob}}

	if got, want := nearestOf(t, s, byScope, 10), []int64{int64(ofUser[0])}; !slices.Equal(got, want) {
		t.Errorf("the search by meaning of the scope found %v, want %v", got, want)
	}
	if got, want := nearestOf(t, s, byTag, 10), []int64{int64(global[0]), int64(ofUser[0])}; !slices.Equal(got, want) {
		t.Errorf("the search by meaning of the tag found %v, want %v", got, want)
	}

	words := search(t, s, func(ctx context.Context, tx store.ReadTx) ([]store.RecordRef, error) {
		return tx.SearchText(ctx, byScope, "Lisbon", nil, 10)
	})
	if len(words) != 1 || words[0].ID != int64(ofUser[0]) {
		t.Errorf("the search over words of the scope found %v, want the fact of the user scope", words)
	}

	// A fact keeps its scope tag when the scope is removed, and every arm
	// still reads it.
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		return tx.DeleteScope(ctx, user)
	}); err != nil {
		t.Fatalf("DeleteScope() = %v", err)
	}
	if got, want := nearestOf(t, s, byScope, 10), []int64{int64(ofUser[0])}; !slices.Equal(got, want) {
		t.Errorf("the search by meaning of a removed scope found %v, want %v", got, want)
	}
	words = search(t, s, func(ctx context.Context, tx store.ReadTx) ([]store.RecordRef, error) {
		return tx.SearchText(ctx, byScope, "Lisbon", nil, 10)
	})
	if len(words) != 1 || words[0].ID != int64(ofUser[0]) {
		t.Errorf("the search over words of a removed scope found %v, want the fact it produced", words)
	}
}

// A search by meaning returns the entities of its seeds: the first records of
// the kind it is given, nearest first, each entity one time. A fact seed links
// to its own entities and an observation seed to those of the facts under it.
func TestASearchByMeaningReturnsTheEntitiesOfItsSeeds(t *testing.T) {
	s := open(t)
	chunk, pass := factPartition(t, s)
	var people []store.EntityID
	var ids []store.FactID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		var err error
		people, err = tx.CreateEntities(ctx, []store.NewEntity{
			{Name: "Ann", Normalized: "ann"}, {Name: "Ben", Normalized: "ben"},
			{Name: "Cy", Normalized: "cy"}, {Name: "Di", Normalized: "di"},
		})
		if err != nil {
			return err
		}
		nearest := fact("Ann and Ben", near)
		nearest.Entities = []store.EntityID{people[0], people[1]}
		next := fact("Ben and Cy", far)
		next.Entities = []store.EntityID{people[1], people[2]}
		farthest := fact("Di", []float32{0.5, 0.5, 0})
		farthest.Entities = []store.EntityID{people[3]}
		ids, err = putFacts(ctx, tx, chunk, pass.Scope, []store.FactInput{nearest, next, farthest})
		if err != nil {
			return err
		}
		_, err = tx.CreateObservation(ctx, store.ObservationCreate{
			Scope: pass.Scope, ScopeTag: globalTag, Class: store.ClassWorld,
			Topic: "Ann", Text: "Ann and Di.", Facts: []store.FactID{ids[0], ids[2]}, Tokens: 4,
			Embeddings: []store.Embedding{{Format: searchFormat, Vector: near}},
		})
		return err
	}); err != nil {
		t.Fatalf("write the records: %v", err)
	}

	query := store.Embedding{Format: searchFormat, Vector: near}
	seeded := func(f store.RecallFilter, seeds store.GraphSeeds) []store.EntityID {
		t.Helper()
		var got []store.EntityID
		if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
			var err error
			_, got, err = tx.SearchEmbedding(ctx, f, query, 10, seeds)
			return err
		}); err != nil {
			t.Fatalf("SearchEmbedding() = %v", err)
		}
		slices.Sort(got)
		return got
	}
	facts := store.RecallFilter{Types: []store.RecordType{store.RecordFact}}
	observations := store.RecallFilter{Types: []store.RecordType{store.RecordObservation}}

	if got, want := seeded(facts, store.GraphSeeds{Kind: store.RecordFact, Count: 2}),
		[]store.EntityID{people[0], people[1], people[2]}; !slices.Equal(got, want) {
		t.Errorf("the two nearest facts seed %v, want %v", got, want)
	}
	if got, want := seeded(observations, store.GraphSeeds{Kind: store.RecordObservation, Count: 1}),
		[]store.EntityID{people[0], people[1], people[3]}; !slices.Equal(got, want) {
		t.Errorf("the nearest observation seeds %v, want the entities of the facts under it %v", got, want)
	}
	if got := seeded(facts, store.GraphSeeds{}); len(got) != 0 {
		t.Errorf("a search with no seeds returned the entities %v, want none", got)
	}
	if got := seeded(facts, store.GraphSeeds{Kind: store.RecordObservation, Count: 5}); len(got) != 0 {
		t.Errorf("a search of facts seeded from observations returned %v, want none", got)
	}
}

// A search that names two scope tags runs one search for each and merges them,
// and the seeds are the first of the merged order.
func TestTheSeedsOfASearchOfTwoScopeTagsAreTheNearestOfBoth(t *testing.T) {
	s := open(t)
	chunk, _ := factPartition(t, s)
	var people []store.EntityID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		user, err := tx.CreateScope(ctx, store.Scope{Key: "user", Name: "The user"})
		if err != nil {
			return err
		}
		people, err = tx.CreateEntities(ctx, []store.NewEntity{
			{Name: "Ann", Normalized: "ann"}, {Name: "Ben", Normalized: "ben"},
		})
		if err != nil {
			return err
		}
		ofBob := fact("Ben", far)
		ofBob.Tags, ofBob.Entities = []store.Tag{{Key: "user", Value: "bob"}}, []store.EntityID{people[1]}
		ofAlice := fact("Ann", near)
		ofAlice.Tags, ofAlice.Entities = []store.Tag{{Key: "user", Value: "alice"}}, []store.EntityID{people[0]}
		_, err = putFacts(ctx, tx, chunk, user, []store.FactInput{ofBob, ofAlice})
		return err
	}); err != nil {
		t.Fatalf("write the facts: %v", err)
	}

	var got []store.EntityID
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		_, got, err = tx.SearchEmbedding(ctx, store.RecallFilter{
			Types:     []store.RecordType{store.RecordFact},
			ScopeTags: []store.Tag{{Key: "user", Value: "bob"}, {Key: "user", Value: "alice"}},
		}, store.Embedding{Format: searchFormat, Vector: near}, 10,
			store.GraphSeeds{Kind: store.RecordFact, Count: 1})
		return err
	}); err != nil {
		t.Fatalf("SearchEmbedding() = %v", err)
	}
	if want := []store.EntityID{people[0]}; !slices.Equal(got, want) {
		t.Errorf("the nearest fact of either scope tag seeds %v, want %v", got, want)
	}
}

// A search that names two scope tags returns the records of both in one order,
// nearest first, and none of a scope it does not name.
func TestASearchByMeaningOfTwoScopeTagsReadsBothAndNoOther(t *testing.T) {
	s := open(t)
	chunk, _ := factPartition(t, s)
	var ids []store.FactID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		user, err := tx.CreateScope(ctx, store.Scope{Key: "user", Name: "The user"})
		if err != nil {
			return err
		}
		of := func(text, who string, vector []float32) store.FactInput {
			in := fact(text, vector)
			in.Tags = []store.Tag{{Key: "user", Value: who}}
			return in
		}
		ids, err = putFacts(ctx, tx, chunk, user, []store.FactInput{
			of("Bob moved", "bob", far),
			of("Alice moved", "alice", []float32{0.95, 0.05, 0}),
			of("Carol moved", "carol", near),
		})
		return err
	}); err != nil {
		t.Fatalf("write the facts: %v", err)
	}

	got := nearestOf(t, s, store.RecallFilter{
		Types:     []store.RecordType{store.RecordFact},
		ScopeTags: []store.Tag{{Key: "user", Value: "bob"}, {Key: "user", Value: "alice"}},
	}, 10)
	if want := []int64{int64(ids[1]), int64(ids[0])}; !slices.Equal(got, want) {
		t.Errorf("the search of bob and alice found %v, want alice then bob %v", got, want)
	}
}
