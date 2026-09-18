package postgres

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mnemonic"
	"github.com/partite-ai/mnemonic/store"
)

// backfilling returns an engine that runs its work on a pool, with a model
// that answers extraction with one fact for each chunk.
func backfilling(t *testing.T, s *Store, x *fakeModel) *mnemonic.Engine {
	t.Helper()
	e, err := mnemonic.New(s,
		extractsWith(x),
		mnemonic.WithExtractionSweep(mnemonic.Schedule{Every: time.Second}),
		mnemonic.WithWorkers(2),
		mnemonic.WithWorkFailurePolicy(quiet))
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	t.Cleanup(func() { e.Close(false) })
	prepare(t, e)
	return e
}

// documents ingests one document for each text, tagged for the user.
func documents(t *testing.T, e *mnemonic.Engine, texts ...string) []mnemonic.DocumentID {
	t.Helper()
	out := make([]mnemonic.DocumentID, 0, len(texts))
	for _, text := range texts {
		id, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{
			Indexing: mnemonic.IndexNone,
			Tags:     []mnemonic.Tag{{Key: "user", Value: "bob"}},
		}, strings.NewReader(text))
		if err != nil {
			t.Fatalf("Ingest() = %v", err)
		}
		out = append(out, id)
	}
	return out
}

func TestBackfillReadsTheContentThatCameBeforeTheScope(t *testing.T) {
	s := open(t)
	e := backfilling(t, s, extracting(
		factOut{Text: "Bob moved to Lisbon", Class: "world"},
	))

	// Three documents, with no scope but the unsliced one. Extraction of the
	// unsliced scope runs on the pool as they arrive.
	documents(t, e, "Bob moved to Lisbon.", "Bob paints.", "Bob runs.")
	waitForIngest(t, s)
	before := count(t, s, `SELECT count(*) FROM facts`)

	made, err := e.CreateScope(t.Context(), "tenant", mnemonic.ScopeCreateInput{Key: "user", Name: "The user"})
	if err != nil {
		t.Fatalf("CreateScope() = %v", err)
	}
	if err := e.Backfill(t.Context(), "tenant", made.ID, 0); err != nil {
		t.Fatalf("Backfill() = %v", err)
	}
	waitForIngest(t, s)

	// One fact for each of the three documents, in the scope that was added.
	if got := count(t, s,
		`SELECT count(*) FROM facts WHERE scope_id = $1`, int64(made.ID)); got != 3 {
		t.Errorf("%d facts of the new scope, want the three documents that came before it", got)
	}
	if got := count(t, s, `SELECT count(*) FROM facts`); got != before+3 {
		t.Errorf("%d facts, want the %d that were there and three more", got, before)
	}

	// The scope records that it is backfilled, and a second call does nothing.
	held := storedScope(t, s, made.ID)
	if held.IngestWatermark == 0 || held.BackfillPosition != held.IngestWatermark {
		t.Errorf("the scope stands at %d of %d, want a backfill that reached its watermark",
			held.BackfillPosition, held.IngestWatermark)
	}
	if err := e.Backfill(t.Context(), "tenant", made.ID, 0); err != nil {
		t.Fatalf("Backfill() = %v", err)
	}
	waitForIngest(t, s)
	if got := count(t, s,
		`SELECT count(*) FROM facts WHERE scope_id = $1`, int64(made.ID)); got != 3 {
		t.Errorf("%d facts after a second call, want the three that were there", got)
	}
}

// From starts the walk above a document, for an application that wants recent
// content and not a long history.
func TestBackfillStartsAboveTheDocumentItIsGiven(t *testing.T) {
	s := open(t)
	e := backfilling(t, s, extracting(
		factOut{Text: "Bob moved to Lisbon", Class: "world"},
	))
	ids := documents(t, e, "one.", "two.", "three.")
	waitForIngest(t, s)

	made, err := e.CreateScope(t.Context(), "tenant", mnemonic.ScopeCreateInput{Key: "user", Name: "The user"})
	if err != nil {
		t.Fatalf("CreateScope() = %v", err)
	}
	// The history below the second document is left alone.
	if err := e.Backfill(t.Context(), "tenant", made.ID, ids[1]); err != nil {
		t.Fatalf("Backfill() = %v", err)
	}
	waitForIngest(t, s)
	if got := count(t, s,
		`SELECT count(*) FROM facts WHERE scope_id = $1`, int64(made.ID)); got != 1 {
		t.Errorf("%d facts, want the one from the document above the point it started", got)
	}

	// A second call that names a lower point reads nothing again: the position
	// only moves forward.
	if err := e.Backfill(t.Context(), "tenant", made.ID, 0); err != nil {
		t.Fatalf("Backfill() = %v", err)
	}
	waitForIngest(t, s)
	if got := count(t, s,
		`SELECT count(*) FROM facts WHERE scope_id = $1`, int64(made.ID)); got != 1 {
		t.Errorf("%d facts after a call from the beginning, want the one that was there", got)
	}
}

func TestBackfillPassesOverAChunkTheScopeDoesNotSelect(t *testing.T) {
	s := open(t)
	e := backfilling(t, s, extracting(
		factOut{Text: "Bob moved to Lisbon", Class: "world"},
	))
	documents(t, e, "Bob moved to Lisbon.")
	waitForIngest(t, s)

	// The documents carry user:bob, and this scope reads a key none of them
	// holds.
	made, err := e.CreateScope(t.Context(), "tenant", mnemonic.ScopeCreateInput{Key: "team", Name: "The team"})
	if err != nil {
		t.Fatalf("CreateScope() = %v", err)
	}
	if err := e.Backfill(t.Context(), "tenant", made.ID, 0); err != nil {
		t.Fatalf("Backfill() = %v", err)
	}
	waitForIngest(t, s)
	if got := count(t, s,
		`SELECT count(*) FROM facts WHERE scope_id = $1`, int64(made.ID)); got != 0 {
		t.Errorf("%d facts, want none: no chunk carries the key of that scope", got)
	}
	held := storedScope(t, s, made.ID)
	if held.BackfillPosition != held.IngestWatermark || held.IngestWatermark == 0 {
		t.Errorf("the scope stands at %d of %d, want a walk that reached the watermark",
			held.BackfillPosition, held.IngestWatermark)
	}
}

func TestBackfillOfAnEmptyPartitionDoesNothing(t *testing.T) {
	s := open(t)
	e := backfilling(t, s, extracting())
	made, err := e.CreateScope(t.Context(), "tenant", mnemonic.ScopeCreateInput{Key: "user", Name: "The user"})
	if err != nil {
		t.Fatalf("CreateScope() = %v", err)
	}
	if err := e.Backfill(t.Context(), "tenant", made.ID, 0); err != nil {
		t.Fatalf("Backfill() = %v", err)
	}
	waitForIngest(t, s)
	held := storedScope(t, s, made.ID)
	if held.IngestWatermark != 0 {
		t.Errorf("the watermark is %d, want none for a partition that holds no document",
			held.IngestWatermark)
	}
}

func TestBackfillOfAScopeThatIsNotThereIsNotFound(t *testing.T) {
	s := open(t)
	e := backfilling(t, s, extracting())
	documents(t, e, "Bob moved to Lisbon.")
	if err := e.Backfill(t.Context(), "tenant", 9999, 0); err == nil {
		t.Error("Backfill() = nil, want ErrNotFound for a scope that is not there")
	}
}

// A reprocess removes the facts of a scope and writes them again, so the count
// of an entity is what it was: the facts that link to it, and none of the ones
// the clear removed.
func TestReprocessLeavesTheCountOfAnEntityAsItWas(t *testing.T) {
	s := open(t)
	e := backfilling(t, s, extracting(
		factOut{Text: "Bob moved to Lisbon", Class: "world", Entities: []string{"Bob"}},
	))
	made, err := e.CreateScope(t.Context(), "tenant", mnemonic.ScopeCreateInput{
		Key: "user", Name: "The user", ExtractionInstructions: "the user's instructions",
	})
	if err != nil {
		t.Fatalf("CreateScope() = %v", err)
	}
	documents(t, e, "Bob moved to Lisbon.")
	waitForIngest(t, s)

	const mentions = `SELECT mentions FROM entities WHERE normalized_name = 'bob'`
	const links = `SELECT count(*) FROM fact_entities fe
		JOIN entities en ON en.id = fe.entity_id WHERE en.normalized_name = 'bob'`
	before := count(t, s, mentions)
	if before == 0 || before != count(t, s, links) {
		t.Fatalf("Bob counts %d mentions over %d facts, want one for each fact", before, count(t, s, links))
	}

	if err := e.ReprocessScope(t.Context(), "tenant", made.ID); err != nil {
		t.Fatalf("ReprocessScope() = %v", err)
	}
	waitForIngest(t, s)
	if got := count(t, s, mentions); got != before {
		t.Errorf("Bob counts %d mentions after a reprocess, want the %d he had", got, before)
	}
	if got, want := count(t, s, mentions), count(t, s, links); got != want {
		t.Errorf("Bob counts %d mentions over %d facts, want one for each fact", got, want)
	}
}

func TestReprocessWritesTheFactsOfAScopeAgain(t *testing.T) {
	s := open(t)
	e := backfilling(t, s, extracting(
		factOut{Text: "Bob moved to Lisbon", Class: "world"},
	))
	made, err := e.CreateScope(t.Context(), "tenant", mnemonic.ScopeCreateInput{
		Key: "user", Name: "The user", ExtractionInstructions: "the first instructions",
	})
	if err != nil {
		t.Fatalf("CreateScope() = %v", err)
	}
	documents(t, e, "Bob moved to Lisbon.", "Bob paints.")
	waitForIngest(t, s)
	first := count(t, s, `SELECT count(*) FROM facts WHERE scope_id = $1`, int64(made.ID))
	if first != 2 {
		t.Fatalf("%d facts of the scope, want the two the ingests produced", first)
	}

	// The instructions change, which does nothing on its own, and the
	// reprocess writes the facts again from the content.
	if _, err := e.UpdateScope(t.Context(), "tenant", made.ID, mnemonic.ScopeUpdate{
		ExtractionInstructions: optional.Of("the second instructions"),
	}); err != nil {
		t.Fatalf("UpdateScope() = %v", err)
	}
	if err := e.ReprocessScope(t.Context(), "tenant", made.ID); err != nil {
		t.Fatalf("ReprocessScope() = %v", err)
	}
	waitForIngest(t, s)
	if got := count(t, s,
		`SELECT count(*) FROM facts WHERE scope_id = $1`, int64(made.ID)); got != 2 {
		t.Errorf("%d facts of the scope, want the two that the reprocess wrote", got)
	}
	// The facts are new rows: the clear removed the ones that were there.
	if got := count(t, s,
		`SELECT count(*) FROM facts WHERE scope_id = $1 AND id <= $2`,
		int64(made.ID), first); got != 0 {
		t.Error("a fact of the first pass stands, and a clear removes every one of them")
	}
	held := storedScope(t, s, made.ID)
	if held.BackfillPosition != held.IngestWatermark || held.IngestWatermark == 0 {
		t.Errorf("the scope stands at %d of %d, want a backfill that reached its watermark",
			held.BackfillPosition, held.IngestWatermark)
	}
}

// A backfill queues its work and returns. The chunks it selects wait in the
// pending set, the scope records that it is backfilled, and a second call
// queues nothing, even after the first work has run.
func TestBackfillQueuesTheWorkAndReturns(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	for _, text := range []string{"one.", "two.", "three."} {
		if _, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{
			Tags: []mnemonic.Tag{{Key: "user", Value: "bob"}},
		}, strings.NewReader(text)); err != nil {
			t.Fatalf("Ingest() = %v", err)
		}
	}
	made, err := e.CreateScope(t.Context(), "tenant", mnemonic.ScopeCreateInput{Key: "user", Name: "The user"})
	if err != nil {
		t.Fatalf("CreateScope() = %v", err)
	}
	waiting := func() int64 {
		t.Helper()
		return count(t, s, `SELECT count(*) FROM pending_extraction WHERE scope_id = $1`, int64(made.ID))
	}

	if err := e.Backfill(t.Context(), "tenant", made.ID, 0); err != nil {
		t.Fatalf("Backfill() = %v", err)
	}
	if got := waiting(); got != 3 {
		t.Errorf("%d chunks wait for the scope, want the three that came before it", got)
	}
	held := storedScope(t, s, made.ID)
	if held.IngestWatermark == 0 || held.BackfillPosition != held.IngestWatermark {
		t.Errorf("the scope stands at %d of %d, want a backfill that reached its watermark",
			held.BackfillPosition, held.IngestWatermark)
	}

	// The work runs and leaves the set, and a second call writes it again for
	// nothing.
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		_, err := tx.(*writeTx).conn.Exec(ctx, `DELETE FROM pending_extraction WHERE scope_id = $1`, int64(made.ID))
		return err
	}); err != nil {
		t.Fatalf("take the work out of the set: %v", err)
	}
	if err := e.Backfill(t.Context(), "tenant", made.ID, 0); err != nil {
		t.Fatalf("Backfill() = %v", err)
	}
	if got := waiting(); got != 0 {
		t.Errorf("%d chunks wait after a second call, want none", got)
	}
}

// A scope that is not enabled is refused, and neither the store operation nor
// the call moves its position, so turning it on and backfilling still reads
// everything.
func TestABackfillOfAScopeThatIsOffQueuesNothingAndKeepsItsPosition(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	if _, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{
		Tags: []mnemonic.Tag{{Key: "user", Value: "bob"}},
	}, strings.NewReader("Bob moved to Lisbon.")); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	made, err := e.CreateScope(t.Context(), "tenant", mnemonic.ScopeCreateInput{Key: "user", Name: "The user"})
	if err != nil {
		t.Fatalf("CreateScope() = %v", err)
	}
	switchScope(t, e, made.ID, false)

	if err := e.Backfill(t.Context(), "tenant", made.ID, 0); !errors.Is(err, mnemonic.ErrScopeDisabled) {
		t.Errorf("Backfill() = %v, want ErrScopeDisabled", err)
	}
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		return tx.BackfillScope(ctx, store.ScopeID(made.ID), 0)
	}); err != nil {
		t.Fatalf("BackfillScope() = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM pending_extraction WHERE scope_id = $1`, int64(made.ID)); got != 0 {
		t.Errorf("%d chunks wait for a scope that is off, want none", got)
	}
	if held := storedScope(t, s, made.ID); held.BackfillPosition != 0 {
		t.Errorf("the scope that is off stands at %d, want its position left at zero", held.BackfillPosition)
	}

	switchScope(t, e, made.ID, true)
	if err := e.Backfill(t.Context(), "tenant", made.ID, 0); err != nil {
		t.Fatalf("Backfill() = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM pending_extraction WHERE scope_id = $1`, int64(made.ID)); got != 1 {
		t.Errorf("%d chunks wait once the scope is on, want the chunk that came before it", got)
	}
}

// waitForIngest waits for the extraction of an ingest to be done: no chunk
// left waiting, and no extraction work left in the queue.
//
// The consolidation of those facts is other work. These engines hold no
// consolidation model, so the passes that the planning queues stay in the
// queue for a process that has one.
func waitForIngest(t *testing.T, s *Store) {
	t.Helper()
	waitFor(t, "the extraction of the ingests to be done", func() bool {
		return count(t, s, `SELECT count(*) FROM pending_extraction`) == 0 &&
			count(t, s, `SELECT count(*) FROM jobs WHERE type IN ('extract', 'merge_facts')`) == 0
	})
}

// A document that arrives after the scope is written is covered by ingest, so
// a backfill that runs later must not read it again. Mnemonic sets the
// watermark when the scope is written, which is what holds that apart.
func TestBackfillReadsNoDocumentThatArrivedAfterTheScope(t *testing.T) {
	s := open(t)
	e := backfilling(t, s, extracting(
		factOut{Text: "Bob moved to Lisbon", Class: "world"},
	))
	documents(t, e, "Bob moved to Lisbon.")
	waitForIngest(t, s)

	made, err := e.CreateScope(t.Context(), "tenant", mnemonic.ScopeCreateInput{Key: "user", Name: "The user"})
	if err != nil {
		t.Fatalf("CreateScope() = %v", err)
	}
	// Two more documents arrive before the backfill runs. The scope already
	// exists, so ingest wrote their pending rows and extraction read them.
	documents(t, e, "Bob paints.", "Bob runs.")
	waitForIngest(t, s)

	after := count(t, s, `SELECT count(*) FROM facts WHERE scope_id = $1`, int64(made.ID))
	if after != 2 {
		t.Fatalf("%d facts of the scope before the backfill, want the two that ingest covered", after)
	}

	if err := e.Backfill(t.Context(), "tenant", made.ID, 0); err != nil {
		t.Fatalf("Backfill() = %v", err)
	}
	waitForIngest(t, s)
	// The one document that came before the scope, and no second reading of
	// the two that came after it.
	if got := count(t, s,
		`SELECT count(*) FROM facts WHERE scope_id = $1`, int64(made.ID)); got != 3 {
		t.Errorf("%d facts of the scope, want one for each document and no document twice", got)
	}
	// The same read a second way: no chunk of the scope holds two facts.
	if got := count(t, s, `SELECT count(*) FROM (
		SELECT chunk_id FROM facts WHERE scope_id = $1 AND chunk_id IS NOT NULL
		GROUP BY chunk_id HAVING count(*) > 1)`, int64(made.ID)); got != 0 {
		t.Errorf("%d chunks hold more than one fact of the scope, want none", got)
	}
}

// storedScope reads a scope as the store holds it, with the state of its
// backfill, which an engine keeps to itself.
func storedScope(t *testing.T, s *Store, id mnemonic.ScopeID) store.Scope {
	t.Helper()
	var out store.Scope
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		out, err = tx.Scope(ctx, store.ScopeID(id))
		return err
	}); err != nil {
		t.Fatalf("Scope() = %v", err)
	}
	return out
}
