package postgres

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"testing"
	"time"

	"github.com/partite-ai/mnemonic"
	"github.com/partite-ai/mnemonic/provider"

	"github.com/partite-ai/mnemonic/store"
)

// runPass consolidates one scope, which writes again the observations of it
// that lost a fact before it reads anything else.
func runPass(t *testing.T, s *Store, scope store.ScopeID, opts ...mnemonic.Option) *mnemonic.ConsolidationResult {
	t.Helper()
	e := consolidating(t, s, opts...)
	got, err := e.ConsolidateScope(t.Context(), "tenant", mnemonic.ScopeID(scope))
	if err != nil {
		t.Fatalf("ConsolidateScope() = %v", err)
	}
	return got
}

// anObservation writes one observation over the facts given.
func anObservation(t *testing.T, s *Store, pass store.ScopePass, facts []store.FactID) store.ObservationID {
	t.Helper()
	var id store.ObservationID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		var err error
		id, err = tx.CreateObservation(ctx, store.ObservationCreate{
			Scope: pass.Scope, ScopeTag: globalTag, Class: store.ClassWorld,
			Topic: "Bob", Text: "Bob lives in Lisbon.", Facts: facts, Tokens: 8,
		})
		return err
	}); err != nil {
		t.Fatalf("CreateObservation() = %v", err)
	}
	return id
}

// A document delete marks the observations of its facts, and nothing is queued:
// the next pass of that scope reads the marks.
func TestRemovingADocumentMarksTheObservationsOfItsFacts(t *testing.T) {
	s := open(t)
	facts, pass := consolidated(t, s, "Bob moved to Lisbon", "Bob lives there")
	id := anObservation(t, s, pass, facts)

	var docs []store.DocumentID
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		for row, err := range tx.(*readTx).conn.Query(ctx, "SELECT id FROM documents") {
			if err != nil {
				return err
			}
			var d int64
			if err := row.Scan(&d); err != nil {
				return err
			}
			docs = append(docs, store.DocumentID(d))
		}
		return nil
	}); err != nil {
		t.Fatalf("read documents: %v", err)
	}
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		for _, d := range docs {
			if err := tx.DeleteDocument(ctx, d); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("DeleteDocument() = %v", err)
	}

	var dirty []store.Observation
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		dirty, err = tx.DirtyObservations(ctx, globalGroup(pass.Scope), 10)
		return err
	}); err != nil {
		t.Fatalf("DirtyObservations() = %v", err)
	}
	if len(dirty) != 1 || dirty[0].ID != id {
		t.Errorf("the delete left %d dirty observations, want the one it emptied", len(dirty))
	}
	if got := count(t, s, `SELECT count(*) FROM jobs`); got != 0 {
		t.Errorf("%d jobs, want none: a pass reads the marks", got)
	}
}

// The pass writes again what lost a fact, before it reads anything else.
func TestAPassWritesAgainWhatLostAFact(t *testing.T) {
	s := open(t)
	facts, pass := consolidated(t, s, "Bob moved to Lisbon", "Bob lives there")
	anObservation(t, s, pass, facts)
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		return tx.DeleteFacts(ctx, facts[:1])
	}); err != nil {
		t.Fatalf("DeleteFacts() = %v", err)
	}
	if dirty := dirtyCount(t, s, pass.Scope); dirty != 1 {
		t.Fatalf("%d observations are dirty, want the one that lost a fact", dirty)
	}

	called := 0
	c := &fakeModel{answer: func(a *ask) (any, error) {
		called++
		return actionsOut{Dispositions: opens("CREATED-1", "Bob",
			"Bob lives in Lisbon.", []string{a.Facts()[0]})}, nil
	}}
	got := runPass(t, s, pass.Scope, mnemonic.WithConsolidationModel(c))

	if got.Rebuilt != 1 || got.Stale != 0 {
		t.Errorf("the pass rebuilt %d and left %d stale, want the one it wrote again",
			got.Rebuilt, got.Stale)
	}
	if called == 0 {
		t.Error("the pass made no call, want the one that writes the observation again")
	}
	if dirty := dirtyCount(t, s, pass.Scope); dirty != 0 {
		t.Errorf("%d observations are still dirty, want none", dirty)
	}
}

// A rebuild whose one create names only some of the facts that remain takes the
// others out from under the observation and puts them back in the pending set,
// and the period of the observation is the period of the facts it still holds.
func TestARebuildGivesBackTheFactsItsTextLeftOut(t *testing.T) {
	s := open(t)
	chunk, pass := factPartition(t, s)
	lisbon := store.TimeRange{
		Start: time.Date(2015, 3, 1, 0, 0, 0, 0, time.UTC),
		End:   time.Date(2015, 3, 31, 0, 0, 0, 0, time.UTC),
	}
	var facts []store.FactID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		in := func(text string, period store.TimeRange) store.FactInput {
			return store.FactInput{
				Text: text, Class: store.ClassWorld, Origin: store.OriginInferred,
				ObservedAt: time.Date(2024, 3, 15, 12, 0, 0, 0, time.UTC),
				Tags:       []store.Tag{globalTag}, Tokens: 8, Period: period,
			}
		}
		var err error
		facts, err = putFacts(ctx, tx, chunk, pass.Scope, []store.FactInput{
			in("Bob moved to Lisbon", lisbon),
			in("Bob lives in Lisbon", lisbon),
			in("Bob played football", store.TimeRange{
				Start: time.Date(2020, 6, 1, 0, 0, 0, 0, time.UTC),
				End:   time.Date(2020, 6, 30, 0, 0, 0, 0, time.UTC),
			}),
		})
		if err != nil {
			return err
		}
		return tx.MarkConsolidated(ctx, facts)
	}); err != nil {
		t.Fatalf("write the facts: %v", err)
	}
	id := anObservation(t, s, pass, facts)
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		return tx.DeleteFacts(ctx, facts[:1])
	}); err != nil {
		t.Fatalf("DeleteFacts() = %v", err)
	}

	// The rebuild reads both facts that remain and writes a text from one of
	// them. A later call reads only the fact it left out, and places nothing.
	named := regexp.MustCompile(`<new_fact id="([^"]+)"[^>]*>Bob lives in Lisbon</new_fact>`)
	c := &fakeModel{answer: func(a *ask) (any, error) {
		key := named.FindStringSubmatch(a.Input)
		if key == nil {
			return nil, nil
		}
		return actionsOut{Dispositions: opens("CREATED-1", "Bob",
			"Bob lives in Lisbon.", []string{key[1]})}, nil
	}}
	got := runPass(t, s, pass.Scope, mnemonic.WithConsolidationModel(c))

	if got.Rebuilt != 1 || got.Restored != 1 {
		t.Errorf("the pass rebuilt %d and restored %d, want the one observation and the fact its text left out",
			got.Rebuilt, got.Restored)
	}
	var held store.Observation
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		obs, err := tx.Observations(ctx, []store.ObservationID{id})
		if err != nil || len(obs) != 1 {
			return fmt.Errorf("read %d observations: %w", len(obs), err)
		}
		held = obs[0]
		return nil
	}); err != nil {
		t.Fatalf("Observations() = %v", err)
	}
	if len(held.Facts) != 1 || held.Facts[0] != facts[1] {
		t.Errorf("the observation holds facts %v, want only %d, the fact its text came from",
			held.Facts, facts[1])
	}
	if !held.Period.Start.Equal(lisbon.Start) || !held.Period.End.Equal(lisbon.End) {
		t.Errorf("the observation holds period %v, want %v, the period of the fact it holds",
			held.Period, lisbon)
	}
	if n := count(t, s, `SELECT count(*) FROM facts WHERE id = $1 AND consolidated_at IS NULL`,
		int64(facts[2])); n != 1 {
		t.Errorf("the fact the text left out is not pending, want it back in the pending set")
	}
}

// An observation that lost its last fact is archived rather than written again.
func TestAnObservationThatLostEveryFactIsArchived(t *testing.T) {
	s := open(t)
	facts, pass := consolidated(t, s, "Bob moved to Lisbon")
	anObservation(t, s, pass, facts)
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		return tx.DeleteFacts(ctx, facts)
	}); err != nil {
		t.Fatalf("DeleteFacts() = %v", err)
	}

	called := 0
	c := &fakeModel{answer: func(*ask) (any, error) {
		called++
		return nil, nil
	}}
	got := runPass(t, s, pass.Scope, mnemonic.WithConsolidationModel(c))
	if got.Archived != 1 {
		t.Errorf("the pass archived %d observations, want the one that was left empty", got.Archived)
	}
	if called != 0 {
		t.Errorf("the pass made %d calls, want none: nothing remained to write from", called)
	}
	if n := count(t, s, `SELECT count(*) FROM observations`); n != 0 {
		t.Errorf("%d observations, want none", n)
	}
}

// An observation the model will not write again keeps its mark, and the next
// pass reads it.
func TestAnObservationThatIsRefusedStaysDirty(t *testing.T) {
	s := open(t)
	facts, pass := consolidated(t, s, "Bob moved to Lisbon", "Bob lives there")
	anObservation(t, s, pass, facts)
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		return tx.DeleteFacts(ctx, facts[:1])
	}); err != nil {
		t.Fatalf("DeleteFacts() = %v", err)
	}

	c := &fakeModel{answer: func(*ask) (any, error) {
		return nil, &provider.Refusal{Reason: "the content was refused"}
	}}
	got := runPass(t, s, pass.Scope, mnemonic.WithConsolidationModel(c))
	if got.Stale != 1 || got.Rebuilt != 0 {
		t.Errorf("the pass rebuilt %d and left %d stale, want the one it could not write",
			got.Rebuilt, got.Stale)
	}
	if dirty := dirtyCount(t, s, pass.Scope); dirty != 1 {
		t.Errorf("%d observations are dirty, want the one the model refused", dirty)
	}
}

// A fact removed while a rebuild calls a model makes that rebuild write
// nothing. The pass reads the observation again and writes it from the facts
// that remain, whether the answer writes it again in place or splits it.
func TestARebuildWritesNothingFromAFactRemovedDuringItsCall(t *testing.T) {
	for name, answer := range map[string]func(call int, keys []string) actionsOut{
		"in place": func(call int, keys []string) actionsOut {
			return actionsOut{Dispositions: opens("CREATED-1", "Bob",
				fmt.Sprintf("written by call %d", call), keys)}
		},
		// The removed fact is under no part, so no foreign key fails the
		// write of the first call.
		"split": func(call int, keys []string) actionsOut {
			last, before := keys[len(keys)-1], keys[len(keys)-2]
			return actionsOut{Dispositions: append(
				opens("CREATED-1", "Bob", fmt.Sprintf("written by call %d", call), []string{last}),
				opens("CREATED-2", "Bob paints", fmt.Sprintf("written by call %d", call), []string{before})...)}
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := open(t)
			facts, pass := consolidated(t, s,
				"Bob moved to Lisbon", "Bob works at Figma", "Bob paints", "Bob cooks")
			anObservation(t, s, pass, facts)
			// The facts are under the observation, so no wave reads them.
			if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
				if err := tx.MarkConsolidated(ctx, facts); err != nil {
					return err
				}
				return tx.DeleteFacts(ctx, facts[:1])
			}); err != nil {
				t.Fatalf("remove a fact: %v", err)
			}

			calls := 0
			c := &fakeModel{answer: func(a *ask) (any, error) {
				calls++
				if calls == 1 {
					if err := s.Write(context.Background(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
						return tx.DeleteFacts(ctx, facts[1:2])
					}); err != nil {
						return nil, err
					}
				}
				return answer(calls, a.Facts()), nil
			}}
			runPass(t, s, pass.Scope, mnemonic.WithConsolidationModel(c))

			if calls != 2 {
				t.Errorf("the pass made %d calls, want one that wrote nothing and one that wrote", calls)
			}
			if got := dirtyCount(t, s, pass.Scope); got != 0 {
				t.Errorf("%d observations are dirty, want none", got)
			}
			if got := count(t, s, `SELECT count(*) FROM observations WHERE text <> 'written by call 2'`); got != 0 {
				t.Errorf("%d observations hold text the first call wrote, want none", got)
			}
			if got := count(t, s, `SELECT count(*) FROM observation_facts WHERE fact_id IN ($1, $2)`,
				int64(facts[0]), int64(facts[1])); got != 0 {
				t.Errorf("%d links to removed facts, want none", got)
			}
		})
	}
}

// A rebuild whose embedder fails fails the pass. The observation keeps its mark
// and the text it held, and the next pass writes it again.
func TestARebuildThatCannotEmbedFailsThePass(t *testing.T) {
	s := open(t)
	facts, pass := consolidated(t, s, "Bob moved to Lisbon", "Bob lives there")
	anObservation(t, s, pass, facts)
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		if err := tx.MarkConsolidated(ctx, facts); err != nil {
			return err
		}
		return tx.DeleteFacts(ctx, facts[:1])
	}); err != nil {
		t.Fatalf("remove a fact: %v", err)
	}

	c := &fakeModel{answer: func(a *ask) (any, error) {
		return actionsOut{Dispositions: opens("CREATED-1", "Bob", "Bob lives there.", a.Facts())}, nil
	}}
	e := consolidating(t, s, mnemonic.WithConsolidationModel(c),
		mnemonic.WithEmbedder(&haltingEmbedder{stopped: true}))
	if _, err := e.ConsolidateScope(t.Context(), "tenant", mnemonic.ScopeID(pass.Scope)); !errors.Is(err, mnemonic.ErrPassFailed) {
		t.Fatalf("ConsolidateScope() = %v, want ErrPassFailed", err)
	}
	if got := dirtyCount(t, s, pass.Scope); got != 1 {
		t.Errorf("%d observations are dirty, want the one the pass could not embed", got)
	}
	if got := count(t, s, `SELECT count(*) FROM observations WHERE text = 'Bob lives in Lisbon.'`); got != 1 {
		t.Errorf("the observation lost the text it held, want it kept until a rebuild writes it")
	}
}

// dirtyCount is how many observations of a scope are waiting to be written
// again.
func dirtyCount(t *testing.T, s *Store, scope store.ScopeID) int {
	t.Helper()
	var held []store.Observation
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		held, err = tx.DirtyObservations(ctx, globalGroup(scope), 32)
		return err
	}); err != nil {
		t.Fatalf("DirtyObservations() = %v", err)
	}
	return len(held)
}

// A removal marks an observation dirty and queues nothing itself. The periodic
// sweep is what queues the pass that writes the observation again, so a scope
// whose only work is a dirty observation has to reach the planner.
func TestThePlannerQueuesAPassForAScopeThatHoldsOnlyADirtyObservation(t *testing.T) {
	s := open(t)
	facts, pass := consolidated(t, s, "Bob moved to Lisbon", "Bob lives there")
	anObservation(t, s, pass, facts)

	// Every fact has been read by a pass, so nothing is pending and the scope
	// holds no work but the mark that the removal leaves.
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		return tx.MarkConsolidated(ctx, facts)
	}); err != nil {
		t.Fatalf("MarkConsolidated() = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM facts
		WHERE scope_id IS NOT NULL AND consolidated_at IS NULL AND refused_reason IS NULL`); got != 0 {
		t.Fatalf("%d facts wait for a pass, want none", got)
	}

	e := consolidating(t, s)
	if err := e.PlanConsolidation(t.Context()); err != nil {
		t.Fatalf("PlanConsolidation() = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM jobs`); got != 0 {
		t.Fatalf("%d jobs before the removal, want none", got)
	}

	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		return tx.DeleteFacts(ctx, facts[:1])
	}); err != nil {
		t.Fatalf("DeleteFacts() = %v", err)
	}
	if dirty := dirtyCount(t, s, pass.Scope); dirty != 1 {
		t.Fatalf("%d observations are dirty, want the one that lost a fact", dirty)
	}

	if err := e.PlanConsolidation(t.Context()); err != nil {
		t.Fatalf("PlanConsolidation() = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM jobs WHERE type = 'consolidate'`); got != 1 {
		t.Errorf("%d consolidation jobs, want the pass that writes the observation again", got)
	}
}
