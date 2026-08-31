package postgres

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/partite-ai/mnemonic"
	"github.com/partite-ai/mnemonic/store"
)

// groupedFacts writes the facts of a user scope in three groups: two values of
// the scope tag in the world class, and one of those values in the experience
// class. It returns the scope.
func groupedFacts(t *testing.T, s *Store) store.ScopeID {
	t.Helper()
	chunk, _ := factPartition(t, s)
	var user store.ScopeID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		var err error
		if user, err = tx.CreateScope(ctx, store.Scope{Key: "user", Name: "The user"}); err != nil {
			return err
		}
		_, err = putFacts(ctx, tx, chunk, user, []store.FactInput{
			groupFact("Bob moved to Lisbon", store.ClassWorld, "bob"),
			groupFact("Alice moved to Porto", store.ClassWorld, "alice"),
			groupFact("Bob went to a concert", store.ClassExperience, "bob"),
		})
		return err
	}); err != nil {
		t.Fatalf("write the facts: %v", err)
	}
	return user
}

// groupFact returns a fact of a class that the user scope produced for one
// user.
func groupFact(text string, class store.Class, user string) store.FactInput {
	return store.FactInput{
		Text: text, Class: class, Origin: store.OriginStated,
		ObservedAt: time.Date(2024, 3, 15, 12, 0, 0, 0, time.UTC),
		Tags:       []store.Tag{{Key: "user", Value: user}}, Tokens: 4,
	}
}

// The planning queues one pass for each group of a scope, and planning again
// queues no second pass for a group that has one.
func TestThePlanningQueuesAPassForEachGroupOfAScope(t *testing.T) {
	s := open(t)
	groupedFacts(t, s)
	e := newEngine(t, s, mnemonic.WithConsolidationModel(&fakeModel{answer: createEach}), mnemonic.WithoutSweeps())

	for range 2 {
		if err := e.PlanConsolidation(t.Context()); err != nil {
			t.Fatalf("PlanConsolidation() = %v", err)
		}
	}
	if got := count(t, s, `SELECT count(*) FROM jobs WHERE type = 'consolidate'`); got != 3 {
		t.Errorf("%d consolidation jobs, want one for each of the three groups", got)
	}
}

// A consolidation of a scope runs a pass for each group. No call reads the
// facts of two groups, each pass records what it did, and the result adds the
// passes up as one scope.
func TestAConsolidationOfAScopeRunsEachGroupApart(t *testing.T) {
	s := open(t)
	user := groupedFacts(t, s)
	var mixed atomic.Int32
	c := &fakeModel{answer: func(a *ask) (any, error) {
		if len(a.Facts()) > 1 {
			mixed.Add(1)
		}
		return createEach(a)
	}}
	got := runPass(t, s, user, mnemonic.WithConsolidationModel(c))

	if got.Facts != 3 || got.Scopes != 1 {
		t.Errorf("the result holds %d facts over %d scopes, want 3 over 1", got.Facts, got.Scopes)
	}
	if n := mixed.Load(); n != 0 {
		t.Errorf("%d calls read the facts of more than one group, want none", n)
	}
	if n := count(t, s, `SELECT count(*) FROM consolidation_runs
		WHERE scope_id = $1 AND scope_tag_key = 'user'`, int64(user)); n != 3 {
		t.Errorf("%d runs recorded, want one for each group", n)
	}
	if n := count(t, s, `SELECT count(DISTINCT class || ':' || scope_tag_value) FROM observations`); n != 3 {
		t.Errorf("the observations cover %d groups, want 3", n)
	}
}
