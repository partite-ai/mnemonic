package postgres

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/partite-ai/mnemonic/store"
)

// globalTag is the tag that every record of the global scope carries.
var globalTag = store.Tag{Key: store.ScopeTagKey, Value: store.ScopeGlobal}

// globalGroup is the group of a scope that the world facts of these tests and
// the observations over them belong to.
func globalGroup(scope store.ScopeID) store.ConsolidationGroup {
	return store.ConsolidationGroup{Scope: scope, Tag: globalTag, Class: store.ClassWorld}
}

// consolidated writes facts to consolidate and returns them with the scope that
// produced them.
func consolidated(t *testing.T, s *Store, texts ...string) ([]store.FactID, store.ScopePass) {
	t.Helper()
	chunk, pass := factPartition(t, s)
	var ids []store.FactID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		made, err := tx.CreateEntities(ctx, []store.NewEntity{{Name: "Bob", Normalized: "bob"}})
		if err != nil {
			return err
		}
		in := make([]store.FactInput, len(texts))
		for i, text := range texts {
			in[i] = store.FactInput{
				Text:       text,
				Class:      store.ClassWorld,
				Origin:     store.OriginInferred,
				ObservedAt: time.Date(2024, 3, 15, 12, 0, 0, 0, time.UTC),
				Tags:       []store.Tag{globalTag},
				Entities:   []store.EntityID{made[0]},
				Tokens:     8,
			}
		}
		ids, err = putFacts(ctx, tx, chunk, pass.Scope, in)
		return err
	}); err != nil {
		t.Fatalf("write the facts: %v", err)
	}
	return ids, pass
}

func TestCreateObservationWritesEveryPartOfIt(t *testing.T) {
	s := open(t)
	facts, pass := consolidated(t, s, "Bob moved to San Francisco", "Bob lives in San Francisco")
	start := time.Date(2015, 3, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2015, 3, 31, 0, 0, 0, 0, time.UTC)

	var id store.ObservationID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		var err error
		id, err = tx.CreateObservation(ctx, store.ObservationCreate{
			Scope:    pass.Scope,
			ScopeTag: globalTag,
			Text:     "Bob moved to San Francisco in March 2015 and lives there.",
			Class:    store.ClassWorld,
			Facts:    facts,
			Period:   store.TimeRange{Start: start, End: end},
			Tokens:   14,
		})
		return err
	}); err != nil {
		t.Fatalf("CreateObservation() = %v", err)
	}

	var got []store.Observation
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		got, err = tx.Observations(ctx, []store.ObservationID{id})
		return err
	}); err != nil {
		t.Fatalf("Observations() = %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("read %d observations, want 1", len(got))
	}
	o := got[0]
	if o.Text != "Bob moved to San Francisco in March 2015 and lives there." {
		t.Errorf("text = %q", o.Text)
	}
	if o.Class != store.ClassWorld {
		t.Errorf("class = %q, want world", o.Class)
	}
	if o.Scope != pass.Scope || o.ScopeTag != globalTag {
		t.Errorf("scope = %d tag = %v, want %d and %v", o.Scope, o.ScopeTag, pass.Scope, globalTag)
	}
	if !slices.Equal(o.Facts, facts) {
		t.Errorf("facts = %v, want %v", o.Facts, facts)
	}
	if !o.Period.Start.Equal(start) || !o.Period.End.Equal(end) {
		t.Errorf("period = %v..%v, want %v..%v", o.Period.Start, o.Period.End, start, end)
	}
	if o.Tokens != 14 {
		t.Errorf("tokens = %d, want 14", o.Tokens)
	}
	if o.UpdatedAt.IsZero() {
		t.Error("the observation has no time of last change")
	}
}

func TestUpdateObservationArchivesWhatItReplaced(t *testing.T) {
	s := open(t)
	facts, pass := consolidated(t, s, "Bob moved to San Francisco", "Bob works at Figma")

	var id store.ObservationID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		var err error
		id, err = tx.CreateObservation(ctx, store.ObservationCreate{
			Scope: pass.Scope, ScopeTag: globalTag, Class: store.ClassWorld,
			Text: "Bob lives in San Francisco.", Facts: facts[:1],
		})
		return err
	}); err != nil {
		t.Fatalf("CreateObservation() = %v", err)
	}
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		return tx.UpdateObservation(ctx, store.ObservationUpdate{
			ID:       id,
			Text:     "Bob lives in San Francisco and works at Figma.",
			AddFacts: facts[1:],
			Tokens:   11,
		})
	}); err != nil {
		t.Fatalf("UpdateObservation() = %v", err)
	}

	var got []store.Observation
	var history []store.ArchivedObservation
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		if got, err = tx.Observations(ctx, []store.ObservationID{id}); err != nil {
			return err
		}
		history, err = tx.ObservationHistory(ctx, id, 10)
		return err
	}); err != nil {
		t.Fatalf("read back: %v", err)
	}
	if len(got) != 1 || got[0].Text != "Bob lives in San Francisco and works at Figma." {
		t.Fatalf("observation = %v, want the new text", got)
	}
	if !slices.Equal(got[0].Facts, facts) {
		t.Errorf("facts = %v, want both %v", got[0].Facts, facts)
	}
	if len(history) != 1 {
		t.Fatalf("history holds %d states, want the one that was replaced", len(history))
	}
	if history[0].Text != "Bob lives in San Francisco." {
		t.Errorf("archived text = %q", history[0].Text)
	}
	if !slices.Equal(history[0].Facts, facts[:1]) {
		t.Errorf("archived facts = %v, want %v", history[0].Facts, facts[:1])
	}
}

func TestTheHistoryOfAnObservationOutlivesTheObservation(t *testing.T) {
	s := open(t)
	facts, pass := consolidated(t, s, "Bob moved to San Francisco")

	var id store.ObservationID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		var err error
		id, err = tx.CreateObservation(ctx, store.ObservationCreate{
			Scope: pass.Scope, ScopeTag: globalTag, Class: store.ClassWorld,
			Text: "Bob lives in Denver.", Facts: facts,
		})
		if err != nil {
			return err
		}
		return tx.UpdateObservation(ctx, store.ObservationUpdate{
			ID: id, Text: "Bob lives in San Francisco.",
		})
	}); err != nil {
		t.Fatalf("the writes of an observation = %v", err)
	}
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		return tx.DeleteObservations(ctx, []store.ObservationID{id})
	}); err != nil {
		t.Fatalf("DeleteObservations() = %v", err)
	}

	// A limit of zero is every state the archive holds, and the archive holds
	// the state of an observation that is gone. This is how a person asks
	// where an observation went.
	var history []store.ArchivedObservation
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		history, err = tx.ObservationHistory(ctx, id, 0)
		return err
	}); err != nil {
		t.Fatalf("ObservationHistory() = %v", err)
	}
	if len(history) != 2 {
		t.Fatalf("history holds %d states, want the one an update replaced and the one a removal took", len(history))
	}
	if history[0].Text != "Bob lives in San Francisco." || history[1].Text != "Bob lives in Denver." {
		t.Errorf("history = %v, want the newest state first", history)
	}

	// The identity comes from an application, so a partition reads its own
	// rows alone.
	if err := s.Write(t.Context(), "other", func(ctx context.Context, tx store.WriteTx) error {
		return tx.EnsurePartition(ctx)
	}); err != nil {
		t.Fatalf("EnsurePartition() = %v", err)
	}
	if err := s.Read(t.Context(), "other", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		history, err = tx.ObservationHistory(ctx, id, 0)
		return err
	}); err != nil {
		t.Fatalf("ObservationHistory() = %v", err)
	}
	if len(history) != 0 {
		t.Errorf("history of another partition = %v, want nothing", history)
	}
}

func TestTheArchiveOfOneObservationStaysAtTheCap(t *testing.T) {
	s := open(t)
	facts, pass := consolidated(t, s, "Bob moved to San Francisco")

	var id store.ObservationID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		var err error
		id, err = tx.CreateObservation(ctx, store.ObservationCreate{
			Scope: pass.Scope, ScopeTag: globalTag, Class: store.ClassWorld,
			Text: "state 0", Facts: facts,
		})
		return err
	}); err != nil {
		t.Fatalf("CreateObservation() = %v", err)
	}
	for i := 1; i <= archiveCap+3; i++ {
		text := "state " + string(rune('a'+i%26))
		if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
			return tx.UpdateObservation(ctx, store.ObservationUpdate{ID: id, Text: text})
		}); err != nil {
			t.Fatalf("UpdateObservation() = %v", err)
		}
	}

	var history []store.ArchivedObservation
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		history, err = tx.ObservationHistory(ctx, id, archiveCap*2)
		return err
	}); err != nil {
		t.Fatalf("ObservationHistory() = %v", err)
	}
	if len(history) != archiveCap {
		t.Fatalf("history holds %d states, want the cap of %d", len(history), archiveCap)
	}
	// The oldest states go first, so the first state is gone.
	for _, h := range history {
		if h.Text == "state 0" {
			t.Errorf("the first state is still in the archive, above the cap")
		}
	}
}

func TestDeleteObservationArchivesItAndTakesItOutOfEveryRead(t *testing.T) {
	s := open(t)
	facts, pass := consolidated(t, s, "Bob moved to San Francisco")

	var id store.ObservationID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		var err error
		id, err = tx.CreateObservation(ctx, store.ObservationCreate{
			Scope: pass.Scope, ScopeTag: globalTag, Class: store.ClassWorld,
			Text: "Bob lives in San Francisco.", Facts: facts,
		})
		return err
	}); err != nil {
		t.Fatalf("CreateObservation() = %v", err)
	}
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		return tx.DeleteObservations(ctx, []store.ObservationID{id})
	}); err != nil {
		t.Fatalf("DeleteObservations() = %v", err)
	}

	var got []store.Observation
	var history []store.ArchivedObservation
	var facts2 []store.Fact
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		if got, err = tx.Observations(ctx, []store.ObservationID{id}); err != nil {
			return err
		}
		if history, err = tx.ObservationHistory(ctx, id, 10); err != nil {
			return err
		}
		facts2, err = tx.Facts(ctx, facts)
		return err
	}); err != nil {
		t.Fatalf("read back: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("Observations() = %v, want nothing for one that was removed", got)
	}
	if len(history) != 1 {
		t.Errorf("history holds %d states, want the one that was ended", len(history))
	}
	if len(facts2) != 1 {
		t.Errorf("read %d facts, want the fact of the observation to remain", len(facts2))
	}
}

// watermark admits every fact a test wrote. A consolidation pass reads its own
// from the store, and a test that reads the pending set wants no ceiling.
const watermark = store.FactID(1 << 30)

func TestUnconsolidatedFactsHoldsTheFactsConsolidationHasNotRead(t *testing.T) {
	s := open(t)
	facts, pass := consolidated(t, s, "Bob moved to San Francisco", "Bob works at Figma")

	var got []store.UnconsolidatedFact
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		got, err = tx.UnconsolidatedFacts(ctx, globalGroup(pass.Scope), 0, watermark, 8, store.EmbeddingFormat{})
		return err
	}); err != nil {
		t.Fatalf("UnconsolidatedFacts() = %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("UnconsolidatedFacts() returned %d facts, want 2", len(got))
	}
	if len(got[0].Tags) == 0 || got[0].Tags[0] != globalTag {
		t.Errorf("tags = %v, want the scope tag", got[0].Tags)
	}

	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		return tx.MarkConsolidated(ctx, facts[:1])
	}); err != nil {
		t.Fatalf("MarkConsolidated() = %v", err)
	}
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		return tx.RefuseFactConsolidation(ctx, facts[1], "the model refused it")
	}); err != nil {
		t.Fatalf("RefuseFactConsolidation() = %v", err)
	}

	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		got, err = tx.UnconsolidatedFacts(ctx, globalGroup(pass.Scope), 0, watermark, 8, store.EmbeddingFormat{})
		return err
	}); err != nil {
		t.Fatalf("UnconsolidatedFacts() = %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("UnconsolidatedFacts() returned %v, want nothing", got)
	}

	// A fact that a model refused goes back to the pending set when the
	// application asks for it. The fact that consolidation read stays out of
	// the set, because a reset of the refused facts covers that one alone.
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		n, err := tx.ResetConsolidationStatus(ctx, store.ResetRefused)
		if err == nil && n != 1 {
			t.Errorf("ResetConsolidationStatus() returned %d, want 1", n)
		}
		return err
	}); err != nil {
		t.Fatalf("ResetConsolidationStatus() = %v", err)
	}
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		got, err = tx.UnconsolidatedFacts(ctx, globalGroup(pass.Scope), 0, watermark, 8, store.EmbeddingFormat{})
		return err
	}); err != nil {
		t.Fatalf("UnconsolidatedFacts() = %v", err)
	}
	if len(got) != 1 || got[0].ID != facts[1] {
		t.Errorf("UnconsolidatedFacts() = %v, want the fact that was returned to the set", got)
	}
}

func TestRemovingAFactMarksItsObservationDirtyAndARebuildClearsIt(t *testing.T) {
	s := open(t)
	facts, pass := consolidated(t, s, "Bob moved to San Francisco", "Bob works at Figma")

	var id store.ObservationID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		var err error
		id, err = tx.CreateObservation(ctx, store.ObservationCreate{
			Scope: pass.Scope, ScopeTag: globalTag, Class: store.ClassWorld,
			Text: "Bob lives in San Francisco and works at Figma.", Facts: facts,
		})
		return err
	}); err != nil {
		t.Fatalf("CreateObservation() = %v", err)
	}
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		return tx.DeleteFacts(ctx, facts[1:])
	}); err != nil {
		t.Fatalf("DeleteFacts() = %v", err)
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
		t.Fatalf("DirtyObservations() = %v, want the observation that lost a fact", dirty)
	}
	if !slices.Equal(dirty[0].Facts, facts[:1]) {
		t.Errorf("facts = %v, want the fact that remains", dirty[0].Facts)
	}

	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		if err := tx.MarkRebuilt(ctx, id, dirty[0].Removals); err != nil {
			return err
		}
		return tx.UpdateObservation(ctx, store.ObservationUpdate{
			ID: id, Text: "Bob lives in San Francisco.",
		})
	}); err != nil {
		t.Fatalf("rebuild the observation: %v", err)
	}
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		dirty, err = tx.DirtyObservations(ctx, globalGroup(pass.Scope), 10)
		return err
	}); err != nil {
		t.Fatalf("DirtyObservations() = %v", err)
	}
	if len(dirty) != 0 {
		t.Errorf("DirtyObservations() = %v, want nothing after the rebuild", dirty)
	}
}

// A removal that commits after a rebuild read the observation raises its count,
// so the rebuild clears nothing and the observation stays dirty.
func TestARemovalDuringARebuildKeepsTheObservationDirty(t *testing.T) {
	s := open(t)
	facts, pass := consolidated(t, s, "Bob moved to San Francisco", "Bob works at Figma", "Bob paints")
	id := anObservation(t, s, pass, facts)
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		return tx.DeleteFacts(ctx, facts[:1])
	}); err != nil {
		t.Fatalf("DeleteFacts() = %v", err)
	}
	var read []store.Observation
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		read, err = tx.DirtyObservations(ctx, globalGroup(pass.Scope), 10)
		return err
	}); err != nil {
		t.Fatalf("DirtyObservations() = %v", err)
	}
	if len(read) != 1 || read[0].Removals != 1 {
		t.Fatalf("DirtyObservations() = %+v, want the observation with one removal", read)
	}

	// A second removal commits while the rebuild calls a model.
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		return tx.DeleteFacts(ctx, facts[1:2])
	}); err != nil {
		t.Fatalf("DeleteFacts() = %v", err)
	}
	err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		return tx.MarkRebuilt(ctx, id, read[0].Removals)
	})
	if !errors.Is(err, store.ErrObservationChanged) {
		t.Errorf("MarkRebuilt() = %v, want ErrObservationChanged", err)
	}
	if got := dirtyCount(t, s, pass.Scope); got != 1 {
		t.Errorf("%d observations are dirty, want the one that lost a fact during the rebuild", got)
	}

	// An observation that is gone matches no count.
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		return tx.DeleteObservations(ctx, []store.ObservationID{id})
	}); err != nil {
		t.Fatalf("DeleteObservations() = %v", err)
	}
	err = s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		return tx.MarkRebuilt(ctx, id, 2)
	})
	if !errors.Is(err, store.ErrObservationChanged) {
		t.Errorf("MarkRebuilt() of a removed observation = %v, want ErrObservationChanged", err)
	}
}

// The watermark of a pass is the highest fact of the scope, over every fact and
// not the pending ones alone: a fact that consolidation returns to the pending
// set keeps the id it always had, and a watermark taken over the pending set
// would shut it out.
func TestHighestFactCoversTheFactsAlreadyConsolidated(t *testing.T) {
	s := open(t)
	facts, pass := consolidated(t, s, "Bob moved to San Francisco", "Bob works at Figma")

	var top store.FactID
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		top, err = tx.HighestFact(ctx, pass.Scope)
		return err
	}); err != nil {
		t.Fatalf("HighestFact() = %v", err)
	}
	var want store.FactID
	for _, id := range facts {
		if id > want {
			want = id
		}
	}
	if top != want {
		t.Errorf("HighestFact() = %d, want %d", top, want)
	}
}

// A watermark below a fact holds it back for the next pass, which is what lets
// a pass over a store that is still being written to end.
func TestUnconsolidatedFactsStopAtTheWatermark(t *testing.T) {
	s := open(t)
	facts, pass := consolidated(t, s, "Bob moved to San Francisco", "Bob works at Figma")

	var got []store.UnconsolidatedFact
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		got, err = tx.UnconsolidatedFacts(ctx, globalGroup(pass.Scope), 0, facts[0], 8, store.EmbeddingFormat{})
		return err
	}); err != nil {
		t.Fatalf("UnconsolidatedFacts() = %v", err)
	}
	if len(got) == 0 {
		t.Fatal("UnconsolidatedFacts() returned nothing at a watermark that admits one fact")
	}
	for _, f := range got {
		if f.ID > facts[0] {
			t.Errorf("UnconsolidatedFacts() returned fact %d, above the watermark %d", f.ID, facts[0])
		}
	}
}

// The holders of facts come back under each fact, in one read for all of them.
func TestTheHoldersOfFactsComeBackUnderEachFact(t *testing.T) {
	s := open(t)
	facts, pass := consolidated(t, s, "Bob moved to Lisbon", "Bob rents a flat", "Bob paints")
	var both, one store.ObservationID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		var err error
		both, err = tx.CreateObservation(ctx, store.ObservationCreate{
			Scope: pass.Scope, ScopeTag: globalTag, Class: store.ClassWorld,
			Topic: "Bob", Text: "Bob lives in Lisbon.", Facts: facts[:2], Tokens: 4,
		})
		if err != nil {
			return err
		}
		one, err = tx.CreateObservation(ctx, store.ObservationCreate{
			Scope: pass.Scope, ScopeTag: globalTag, Class: store.ClassWorld,
			Topic: "Lisbon", Text: "Bob moved to Lisbon.", Facts: facts[:1], Tokens: 4,
		})
		return err
	}); err != nil {
		t.Fatalf("CreateObservation() = %v", err)
	}

	var got map[store.FactID][]store.ObservationID
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		got, err = tx.ObservationsOfFacts(ctx, facts)
		return err
	}); err != nil {
		t.Fatalf("ObservationsOfFacts() = %v", err)
	}
	want := map[store.FactID][]store.ObservationID{
		facts[0]: {both, one},
		facts[1]: {both},
	}
	if len(got) != len(want) {
		t.Fatalf("ObservationsOfFacts() = %v, want %v", got, want)
	}
	for f, held := range want {
		if !slices.Equal(got[f], held) {
			t.Errorf("fact %d is under %v, want %v", f, got[f], held)
		}
	}
}

// A fact comes back with the vector it holds in the format the read asks for,
// so a pass reads the vectors of a page with the page. A fact that holds no
// vector in that format comes back without one.
func TestUnconsolidatedFactsHoldTheVectorOfTheFormatAsked(t *testing.T) {
	s := open(t)
	chunk, pass := factPartition(t, s)
	held := store.EmbeddingFormat{Model: "one", Dimensions: 3}
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		in := func(text string, vectors ...store.Embedding) store.FactInput {
			return store.FactInput{
				Text: text, Class: store.ClassWorld, Origin: store.OriginInferred,
				ObservedAt: time.Now(), Tags: []store.Tag{globalTag}, Tokens: 4,
				Embeddings: vectors,
			}
		}
		_, err := putFacts(ctx, tx, chunk, pass.Scope, []store.FactInput{
			in("Bob moved to Lisbon", store.Embedding{Format: held, Vector: []float32{1, 2, 3}}),
			in("Bob keeps bees"),
		})
		return err
	}); err != nil {
		t.Fatalf("write the facts: %v", err)
	}

	read := func(f store.EmbeddingFormat) []store.UnconsolidatedFact {
		t.Helper()
		var got []store.UnconsolidatedFact
		if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
			var err error
			got, err = tx.UnconsolidatedFacts(ctx, globalGroup(pass.Scope), 0, watermark, 8, f)
			return err
		}); err != nil {
			t.Fatalf("UnconsolidatedFacts() = %v", err)
		}
		if len(got) != 2 {
			t.Fatalf("UnconsolidatedFacts() returned %d facts, want 2", len(got))
		}
		return got
	}

	got := read(held)
	if !slices.Equal(got[0].Embedding.Vector, []float32{1, 2, 3}) || got[0].Embedding.Format != held {
		t.Errorf("the first fact holds %+v, want the vector it was written with", got[0].Embedding)
	}
	if len(got[1].Embedding.Vector) != 0 {
		t.Errorf("the fact that holds no vector came back with %v", got[1].Embedding.Vector)
	}

	// A format nothing was written in, and a zero format, read no vector.
	for _, f := range []store.EmbeddingFormat{{Model: "other", Dimensions: 3}, {}} {
		for _, fact := range read(f) {
			if len(fact.Embedding.Vector) != 0 {
				t.Errorf("fact %d holds a vector of format %+v", fact.ID, f)
			}
		}
	}
}
