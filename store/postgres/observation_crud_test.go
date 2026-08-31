package postgres

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mnemonic"
	"github.com/partite-ai/mnemonic/store"
)

// observed writes one observation of the global scope, the way consolidation
// writes one.
func observed(t *testing.T, s *Store, scope store.ScopeID, tag store.Tag, class store.Class,
	topic, text string, facts []store.FactID) store.ObservationID {
	t.Helper()
	var id store.ObservationID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		var err error
		id, err = tx.CreateObservation(ctx, store.ObservationCreate{
			Scope: scope, ScopeTag: tag, Topic: topic, Text: text,
			Class: class, Facts: facts, Tokens: 8,
		})
		return err
	}); err != nil {
		t.Fatalf("CreateObservation() = %v", err)
	}
	return id
}

func TestAListOfObservationsPagesFiltersAndSearches(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	doc, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{},
		strings.NewReader("a turn about Bob"))
	if err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	held, err := e.Scopes(t.Context(), "tenant", mnemonic.ScopeSearch{})
	if err != nil {
		t.Fatalf("Scopes() = %v", err)
	}
	global := held.Records[0]
	tag := store.Tag{Key: store.ScopeTagKey, Value: store.ScopeGlobal}
	fact := factOfChunk(t, s, doc, store.ScopeID(global.ID), "Bob works on localization")

	first := observed(t, s, store.ScopeID(global.ID), tag, store.ClassWorld, "Bob",
		"Bob works on localization", []store.FactID{fact})
	observed(t, s, store.ScopeID(global.ID), tag, store.ClassWorld, "the release",
		"The release went out in March", nil)
	mine := observed(t, s, store.ScopeID(global.ID), tag, store.ClassExperience, "what I did",
		"I read the release notes", nil)

	all, err := e.Observations(t.Context(), "tenant", mnemonic.ObservationSearch{})
	if err != nil {
		t.Fatalf("Observations() = %v", err)
	}
	if len(all.Records) != 3 || !all.Last {
		t.Fatalf("Observations() returned %d, want the three that were written", len(all.Records))
	}
	if n, err := e.CountObservations(t.Context(), "tenant", mnemonic.ObservationSearch{}); err != nil || n != 3 {
		t.Errorf("CountObservations() = %d, %v, want 3", n, err)
	}
	for _, o := range all.Records {
		if o.Topic == "" || o.Text == "" || o.ScopeTag.Key != store.ScopeTagKey {
			t.Errorf("observation = %+v, want its topic, its text and its scope tag", o)
		}
	}

	// One page at a time reads each observation once.
	var walked int
	var q mnemonic.ObservationSearch
	q.Limit = 2
	for {
		got, err := e.Observations(t.Context(), "tenant", q)
		if err != nil {
			t.Fatalf("Observations() = %v", err)
		}
		walked += len(got.Records)
		if got.Last {
			break
		}
		q.Cursor = got.Cursor
		if walked > 3 {
			t.Fatal("the pages do not end")
		}
	}
	if walked != 3 {
		t.Errorf("the pages read %d observations, want 3", walked)
	}

	narrow := func(with func(*mnemonic.ObservationSearch)) []mnemonic.Observation {
		t.Helper()
		var f mnemonic.ObservationSearch
		with(&f)
		got, err := e.Observations(t.Context(), "tenant", f)
		if err != nil {
			t.Fatalf("Observations() = %v", err)
		}
		return got.Records
	}

	if got := narrow(func(f *mnemonic.ObservationSearch) { f.Search = "localization" }); len(got) != 1 {
		t.Errorf("a search for localization returned %d, want the one that says it", len(got))
	}
	if got := narrow(func(f *mnemonic.ObservationSearch) {
		f.Class = optional.Of(mnemonic.ClassExperience)
	}); len(got) != 1 || got[0].ID != mnemonic.ObservationID(mine) {
		t.Errorf("the experience observations are %v, want the one about what the agent did", got)
	}
	if got := narrow(func(f *mnemonic.ObservationSearch) {
		f.Fact = optional.Of(mnemonic.FactID(fact))
	}); len(got) != 1 || got[0].ID != mnemonic.ObservationID(first) {
		t.Errorf("the observations holding the fact are %v, want the one built from it", got)
	}
	if got := narrow(func(f *mnemonic.ObservationSearch) {
		f.Tag = optional.Of(mnemonic.Tag(tag))
	}); len(got) != 3 {
		t.Errorf("the observations of the global scope are %d, want all three", len(got))
	}
	if got := narrow(func(f *mnemonic.ObservationSearch) {
		f.Tag = optional.Of(mnemonic.Tag{Key: "user", Value: "bob"})
	}); len(got) != 0 {
		t.Errorf("a tag that names content returned %d observations, want none", len(got))
	}
}

func TestAnObservationIsReadAndRemovedByIdentity(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	doc, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{},
		strings.NewReader("a turn about Bob"))
	if err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	held, _ := e.Scopes(t.Context(), "tenant", mnemonic.ScopeSearch{})
	global := held.Records[0]
	fact := factOfChunk(t, s, doc, store.ScopeID(global.ID), "Bob works on localization")
	id := observed(t, s, store.ScopeID(global.ID), store.Tag{Key: store.ScopeTagKey, Value: store.ScopeGlobal},
		store.ClassWorld, "Bob", "Bob works on localization", []store.FactID{fact})

	got, err := e.Observation(t.Context(), "tenant", mnemonic.ObservationID(id))
	if err != nil {
		t.Fatalf("Observation() = %v", err)
	}
	if got.Topic != "Bob" || len(got.Facts) != 1 || got.Facts[0] != mnemonic.FactID(fact) {
		t.Errorf("Observation() = %+v, want its topic and the fact under it", got)
	}

	if err := e.DeleteObservation(t.Context(), "tenant", mnemonic.ObservationID(id)); err != nil {
		t.Fatalf("DeleteObservation() = %v", err)
	}
	if _, err := e.Observation(t.Context(), "tenant", mnemonic.ObservationID(id)); !errors.Is(err, mnemonic.ErrNotFound) {
		t.Errorf("reading a removed observation = %v, want ErrNotFound", err)
	}
	// Its fact stays, and it was consolidated one time, so no pass writes the
	// observation again.
	if got := count(t, s, `SELECT count(*) FROM facts WHERE id = $1`, int64(fact)); got != 1 {
		t.Error("removing an observation took the fact under it")
	}
	if err := e.DeleteObservation(t.Context(), "tenant", mnemonic.ObservationID(id)); !errors.Is(err, mnemonic.ErrNotFound) {
		t.Errorf("removing it again = %v, want ErrNotFound", err)
	}
}

func TestReconsolidateClearsTheObservationsAndMakesTheFactsPending(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	doc, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{},
		strings.NewReader("a turn about Bob"))
	if err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	held, _ := e.Scopes(t.Context(), "tenant", mnemonic.ScopeSearch{})
	global := held.Records[0]
	read := factOfChunk(t, s, doc, store.ScopeID(global.ID), "Bob works on localization")
	refused := factOfChunk(t, s, doc, store.ScopeID(global.ID), "something a model refused")
	observed(t, s, store.ScopeID(global.ID), store.Tag{Key: store.ScopeTagKey, Value: store.ScopeGlobal},
		store.ClassWorld, "Bob", "Bob works on localization", []store.FactID{read})
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		if err := tx.MarkConsolidated(ctx, []store.FactID{read}); err != nil {
			return err
		}
		return tx.RefuseFactConsolidation(ctx, refused, "the model refused it")
	}); err != nil {
		t.Fatalf("mark the facts: %v", err)
	}

	// Only the refused fact comes back, and the observations stay.
	n, err := e.RetryRefusedFacts(t.Context(), "tenant")
	if err != nil {
		t.Fatalf("RetryRefusedFacts() = %v", err)
	}
	if n != 1 {
		t.Errorf("RetryRefusedFacts() returned %d facts, want the one that was refused", n)
	}
	if got := count(t, s, `SELECT count(*) FROM observations`); got != 1 {
		t.Errorf("%d observations after a retry, want the one that was written", got)
	}
	if got := count(t, s, `SELECT count(*) FROM facts WHERE consolidated_at IS NULL`); got != 1 {
		t.Errorf("%d facts are pending, want the one that was refused", got)
	}

	// A reconsolidation takes the observations and makes every fact pending.
	got, err := e.Reconsolidate(t.Context(), "tenant")
	if err != nil {
		t.Fatalf("Reconsolidate() = %v", err)
	}
	if got.Observations != 1 || got.Facts != 1 {
		t.Errorf("Reconsolidate() = %+v, want the one observation and the one fact it had read", got)
	}
	if n := count(t, s, `SELECT count(*) FROM observations`); n != 0 {
		t.Errorf("%d observations remain, want none", n)
	}
	if n := count(t, s, `SELECT count(*) FROM facts WHERE consolidated_at IS NULL`); n != 2 {
		t.Errorf("%d facts are pending, want both", n)
	}
	if n := count(t, s, `SELECT count(*) FROM facts`); n != 2 {
		t.Error("a reconsolidation removed a fact")
	}
}
