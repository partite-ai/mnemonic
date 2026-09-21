package postgres

import (
	"context"
	"strconv"
	"testing"

	"github.com/partite-ai/mnemonic/store"
)

// claims writes facts and observations that a search over words reads, and
// returns what each one is called.
func claims(t *testing.T, s *Store) map[string]store.RecordRef {
	t.Helper()
	chunk, pass := factPartition(t, s)
	out := make(map[string]store.RecordRef)
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		ids, err := putFacts(ctx, tx, chunk, pass.Scope, []store.FactInput{
			{
				Text:   "Bob mentioned Lisbon once in passing while talking about the weather",
				Class:  store.ClassWorld,
				Origin: store.OriginInferred,
				Tags:   []store.Tag{{Key: allTag.Key, Value: allTag.Value}},
			},
			{
				Text:   "The build pipeline runs on Kubernetes",
				Class:  store.ClassWorld,
				Origin: store.OriginInferred,
				Tags:   []store.Tag{{Key: allTag.Key, Value: allTag.Value}},
			},
		})
		if err != nil {
			return err
		}
		out["passing"] = store.RecordRef{Type: store.RecordFact, ID: int64(ids[0])}
		out["pipeline"] = store.RecordRef{Type: store.RecordFact, ID: int64(ids[1])}

		id, err := tx.CreateObservation(ctx, store.ObservationCreate{
			Scope:    pass.Scope,
			ScopeTag: allTag,
			Class:    store.ClassWorld,
			Text:     "Bob lives in Lisbon",
			Facts:    []store.FactID{ids[0]},
		})
		if err != nil {
			return err
		}
		out["lisbon"] = store.RecordRef{Type: store.RecordObservation, ID: int64(id)}
		return nil
	}); err != nil {
		t.Fatalf("write the claims: %v", err)
	}
	return out
}

func TestTheTextArmRanksAFactAndAnObservationAgainstEachOther(t *testing.T) {
	s := open(t, WithCommonTerms(1))
	ref := claims(t, s)

	got := search(t, s, func(ctx context.Context, tx store.ReadTx) ([]store.RecordRef, error) {
		return refsOf(tx.SearchText(ctx, store.RecallFilter{}, "Lisbon", nil, 10))
	})
	if len(got) < 2 {
		t.Fatalf("a search for Lisbon found %v, want the observation and the fact", got)
	}
	// Both hold the word one time, and the observation is the shorter record,
	// so BM25 puts it first. The two are ranked against each other, which is
	// what one index is for: an order that put every fact ahead of every
	// observation would return the fact first however well it matched.
	if got[0] != ref["lisbon"] {
		t.Errorf("the search returned %v first, want the observation about Lisbon", got[0])
	}
	if !holds2(got, ref["passing"]) {
		t.Errorf("the search returned %v, want the fact that mentions Lisbon as well", got)
	}
	if holds2(got, ref["pipeline"]) {
		t.Error("a search for Lisbon found the Kubernetes fact")
	}
}

func TestTheTextArmSearchesOnlyTheKindsItIsAskedFor(t *testing.T) {
	s := open(t, WithCommonTerms(1))
	ref := claims(t, s)

	facts := search(t, s, func(ctx context.Context, tx store.ReadTx) ([]store.RecordRef, error) {
		return refsOf(tx.SearchText(ctx, store.RecallFilter{Types: []store.RecordType{store.RecordFact}}, "Lisbon", nil, 10))
	})
	if holds2(facts, ref["lisbon"]) {
		t.Errorf("a search of facts returned %v, which holds an observation", facts)
	}
	if !holds2(facts, ref["passing"]) {
		t.Errorf("a search of facts returned %v, want the fact that names Lisbon", facts)
	}

	observations := search(t, s, func(ctx context.Context, tx store.ReadTx) ([]store.RecordRef, error) {
		return refsOf(tx.SearchText(ctx, store.RecallFilter{Types: []store.RecordType{store.RecordObservation}}, "Lisbon", nil, 10))
	})
	if len(observations) != 1 || observations[0] != ref["lisbon"] {
		t.Errorf("a search of observations returned %v, want the one about Lisbon", observations)
	}
}

func TestRemovingARecordTakesItOutOfTheSearchIndex(t *testing.T) {
	s := open(t, WithCommonTerms(1))
	ref := claims(t, s)

	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		if err := tx.DeleteObservations(ctx,
			[]store.ObservationID{store.ObservationID(ref["lisbon"].ID)}); err != nil {
			return err
		}
		return tx.DeleteFacts(ctx, []store.FactID{store.FactID(ref["passing"].ID)})
	}); err != nil {
		t.Fatalf("remove the records: %v", err)
	}

	got := search(t, s, func(ctx context.Context, tx store.ReadTx) ([]store.RecordRef, error) {
		return refsOf(tx.SearchText(ctx, store.RecallFilter{}, "Lisbon", nil, 10))
	})
	if len(got) != 0 {
		t.Errorf("a search for Lisbon found %v, want nothing after both records were removed", got)
	}
	if n := count(t, s, "SELECT count(*) FROM memory_search"); n != 1 {
		t.Errorf("the index holds %d rows, want the one record that remains", n)
	}
}

// holds2 reports whether a set of references holds one reference.
func holds2(refs []store.RecordRef, want store.RecordRef) bool {
	for _, r := range refs {
		if r == want {
			return true
		}
	}
	return false
}

// A column filter binds to the phrase that follows it and no further, so the
// entities of the seeds are written inside one. Without that, every identity
// but the first would be read against each column, and a record whose text
// held the token of an identity would match that identity.
func TestASeedEntityIsReadInTheEntitiesColumnAlone(t *testing.T) {
	s := open(t, WithCommonTerms(1))
	chunk, pass := factPartition(t, s)

	ref := make(map[string]store.RecordRef)
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		ents, err := tx.CreateEntities(ctx, []store.NewEntity{
			{Name: "Bob", Normalized: "bob"},
			{Name: "Lisbon", Normalized: "lisbon"},
		})
		if err != nil {
			return err
		}
		// The token of the second identity. The filter binds to the first, so
		// this is the one a record could match on its text.
		token := "e" + strconv.FormatInt(int64(ents[1]), 10)
		ids, err := putFacts(ctx, tx, chunk, pass.Scope, []store.FactInput{
			{
				Text: "Bob moved to Lisbon", Class: store.ClassWorld,
				Origin: store.OriginInferred, Tags: []store.Tag{{Key: allTag.Key, Value: allTag.Value}},
				Entities: ents,
			},
			{
				Text: "the " + token + " highway is closed", Class: store.ClassWorld,
				Origin: store.OriginInferred, Tags: []store.Tag{{Key: allTag.Key, Value: allTag.Value}},
			},
			{
				Text: "the weather there is mild", Class: store.ClassWorld,
				Origin: store.OriginInferred, Tags: []store.Tag{{Key: allTag.Key, Value: allTag.Value}},
				Entities: ents[1:],
			},
		})
		if err != nil {
			return err
		}
		ref["seed"] = store.RecordRef{Type: store.RecordFact, ID: int64(ids[0])}
		ref["token"] = store.RecordRef{Type: store.RecordFact, ID: int64(ids[1])}
		ref["shares"] = store.RecordRef{Type: store.RecordFact, ID: int64(ids[2])}
		return nil
	}); err != nil {
		t.Fatalf("write the claims: %v", err)
	}

	got := search(t, s, func(ctx context.Context, tx store.ReadTx) ([]store.RecordRef, error) {
		entities, err := seedEntities(ctx, tx, []store.RecordRef{ref["seed"]})
		if err != nil {
			return nil, err
		}
		return refsOf(tx.SearchText(ctx, store.RecallFilter{}, "Lisbon", entities, 10))
	})
	if holds2(got, ref["token"]) {
		t.Errorf("the search returned %v, which holds the record that names the"+
			" identity in its text and links to no entity", got)
	}
	if !holds2(got, ref["shares"]) {
		t.Errorf("the search returned %v, want the record that links to the"+
			" entity of the seed", got)
	}
}
