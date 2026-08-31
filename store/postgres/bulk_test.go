package postgres

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/partite-ai/mnemonic"
	"github.com/partite-ai/mnemonic/store"
)

// TestForgettingAPersonTakesTheContentAndWhatCameFromIt is the path that
// ingest.md gives: the documents tagged for a person, then the facts that carry
// the tag, then the observations of that scope tag value.
func TestForgettingAPersonTakesTheContentAndWhatCameFromIt(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	bob := mnemonic.Tag{Key: "user", Value: "bob"}
	jane := mnemonic.Tag{Key: "user", Value: "jane"}

	// Two documents of Bob and one of Jane.
	var ofBob []mnemonic.DocumentID
	for _, text := range []string{"Bob said one thing", "Bob said another"} {
		id, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{Tags: []mnemonic.Tag{bob}},
			strings.NewReader(text))
		if err != nil {
			t.Fatalf("Ingest() = %v", err)
		}
		ofBob = append(ofBob, id)
	}
	hers, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{Tags: []mnemonic.Tag{jane}},
		strings.NewReader("Jane said something"))
	if err != nil {
		t.Fatalf("Ingest() = %v", err)
	}

	// A fact of each of Bob's documents, and one he wrote himself.
	var global store.ScopeID
	held, err := e.Scopes(t.Context(), "tenant", mnemonic.ScopeSearch{})
	if err != nil {
		t.Fatalf("Scopes() = %v", err)
	}
	global = store.ScopeID(held.Records[0].ID)
	for _, id := range ofBob {
		factOfChunk(t, s, id, global, "a fact of Bob", store.Tag(bob))
	}
	factOfChunk(t, s, hers, global, "a fact of Jane", store.Tag(jane))
	if err := e.WriteFact(t.Context(), "tenant", mnemonic.WrittenFact{
		Text: "Bob prefers mornings", Class: mnemonic.ClassWorld, Tags: []mnemonic.Tag{bob},
	}); err != nil {
		t.Fatalf("WriteFact() = %v", err)
	}

	// The documents of Bob go, with the facts they produced. The fact he wrote
	// has no document, so it stays until the facts are removed by the tag.
	n, err := e.DeleteDocumentsByTag(t.Context(), "tenant", bob)
	if err != nil {
		t.Fatalf("DeleteDocumentsByTag() = %v", err)
	}
	if n != 2 {
		t.Errorf("DeleteDocumentsByTag() removed %d documents, want the two of Bob", n)
	}
	if got := count(t, s, `SELECT count(*) FROM documents`); got != 1 {
		t.Errorf("%d documents remain, want the one of Jane", got)
	}
	if got := count(t, s, `SELECT count(*) FROM facts WHERE chunk_id IS NOT NULL`); got != 1 {
		t.Errorf("%d facts of content remain, want the one of Jane", got)
	}
	if got := count(t, s, `SELECT count(*) FROM facts WHERE chunk_id IS NULL`); got != 1 {
		t.Errorf("%d written facts remain, want the one Bob wrote", got)
	}

	// The facts tagged for him go, which reaches the one he wrote.
	n, err = e.DeleteFactsByTag(t.Context(), "tenant", bob)
	if err != nil {
		t.Fatalf("DeleteFactsByTag() = %v", err)
	}
	if n != 1 {
		t.Errorf("DeleteFactsByTag() removed %d facts, want the one he wrote", n)
	}
	if got := count(t, s, `SELECT count(*) FROM facts`); got != 1 {
		t.Errorf("%d facts remain, want the one of Jane", got)
	}

	// Jane keeps hers.
	if _, err := e.Document(t.Context(), "tenant", hers); err != nil {
		t.Errorf("Jane lost her document: %v", err)
	}
	if n, err := e.DeleteFactsByTag(t.Context(), "tenant", jane); err != nil || n != 1 {
		t.Errorf("DeleteFactsByTag() for Jane = %d, %v, want her one fact", n, err)
	}
}

func TestARemovalByTagKeepsTheChainOfMergedFactsWhole(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	kept := mnemonic.Tag{Key: "user", Value: "jane"}
	going := mnemonic.Tag{Key: "user", Value: "bob"}

	doc, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{Tags: []mnemonic.Tag{kept}},
		strings.NewReader("a turn that stays"))
	if err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	held, err := e.Scopes(t.Context(), "tenant", mnemonic.ScopeSearch{})
	if err != nil {
		t.Fatalf("Scopes() = %v", err)
	}
	stays := factOfChunk(t, s, doc, store.ScopeID(held.Records[0].ID), "the claim, once")

	// A fact tagged for Bob replaced the fact that stays.
	if err := e.WriteFact(t.Context(), "tenant", mnemonic.WrittenFact{
		Text: "the claim, in full", Class: mnemonic.ClassWorld, Tags: []mnemonic.Tag{going},
	}); err != nil {
		t.Fatalf("WriteFact() = %v", err)
	}
	var fuller store.FactID
	for _, f := range factsIn(t, s) {
		if f.Text == "the claim, in full" {
			fuller = f.ID
		}
	}
	markMerged(t, s, stays, fuller)

	if _, err := e.DeleteFactsByTag(t.Context(), "tenant", going); err != nil {
		t.Fatalf("DeleteFactsByTag() = %v", err)
	}
	if state, into := factState(t, s, stays); state != store.FactActive || into != 0 {
		t.Errorf("the fact that stayed is %q and names %d, want it active and naming nothing",
			state, into)
	}
}

// One removal takes two links of a chain at once. The fact in front of them
// names the first fact behind them that stays, and keeps its reason.
func TestARemovalWalksTheChainOfMergedFactsPastEveryFactItTakes(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	going := mnemonic.Tag{Key: "user", Value: "bob"}

	// Four documents, one fact each, and each fact replaced by the next. The
	// two in the middle are tagged for Bob.
	var facts []store.FactID
	for i := range 4 {
		var tags []mnemonic.Tag
		if i == 1 || i == 2 {
			tags = []mnemonic.Tag{going}
		}
		id, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{Tags: tags},
			strings.NewReader(fmt.Sprintf("turn %d about the elephant", i)))
		if err != nil {
			t.Fatalf("Ingest() = %v", err)
		}
		facts = append(facts, writtenFact(t, s, id, fmt.Sprintf("the elephant, take %d", i)))
	}
	for i := range 3 {
		markMerged(t, s, facts[i], facts[i+1])
	}

	if n, err := e.DeleteDocumentsByTag(t.Context(), "tenant", going); err != nil || n != 2 {
		t.Fatalf("DeleteDocumentsByTag() = %d, %v, want the two documents of Bob", n, err)
	}
	var held []store.Fact
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		held, err = tx.Facts(ctx, facts)
		return err
	}); err != nil {
		t.Fatalf("Facts() = %v", err)
	}
	if len(held) != 2 {
		t.Fatalf("Facts() = %d facts, want the first and the last", len(held))
	}
	at := slices.IndexFunc(held, func(f store.Fact) bool { return f.ID == facts[0] })
	if at < 0 {
		t.Fatalf("Facts() = %v, want the first fact among them", held)
	}
	first := held[at]
	if first.State != store.FactMerged || first.MergedInto != facts[3] {
		t.Errorf("the first fact is %q and names %d, want it merged into %d",
			first.State, first.MergedInto, facts[3])
	}
	if first.MergedReason != "the fuller one" {
		t.Errorf("the first fact holds the reason %q, want the reason of its merge", first.MergedReason)
	}
}

// A removal binds a list of identities as one value, so it names more of them
// than SQLite binds in one statement.
func TestARemovalNamesMoreRecordsThanAStatementBinds(t *testing.T) {
	s := open(t)
	facts, pass := consolidated(t, s, "Bob moved to Lisbon", "Bob rents a flat")
	const many = 40_000

	var obs store.ObservationID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		var err error
		obs, err = tx.CreateObservation(ctx, store.ObservationCreate{
			Scope: pass.Scope, ScopeTag: globalTag, Class: store.ClassWorld,
			Text: "Bob moved to Lisbon.", Facts: facts,
		})
		return err
	}); err != nil {
		t.Fatalf("CreateObservation() = %v", err)
	}

	factIDs := []store.FactID{facts[0]}
	obsIDs := []store.ObservationID{obs}
	for i := range many {
		factIDs = append(factIDs, store.FactID(1_000_000+i))
		obsIDs = append(obsIDs, store.ObservationID(1_000_000+i))
	}
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		if err := tx.DeleteFacts(ctx, factIDs); err != nil {
			return fmt.Errorf("DeleteFacts() = %w", err)
		}
		if err := tx.DeleteObservations(ctx, obsIDs); err != nil {
			return fmt.Errorf("DeleteObservations() = %w", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if got := count(t, s, `SELECT count(*) FROM facts`); got != 1 {
		t.Errorf("%d facts remain, want the one the removal did not name", got)
	}
	if got := count(t, s, `SELECT count(*) FROM observations`); got != 0 {
		t.Errorf("%d observations remain, want none", got)
	}
	if got := count(t, s, `SELECT count(*) FROM observation_archive`); got != 1 {
		t.Errorf("the archive holds %d states, want the one of the removed observation", got)
	}
}
