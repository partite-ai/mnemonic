package postgres

import (
	"strings"
	"testing"
	"time"

	"github.com/partite-ai/mnemonic"
)

// backfilling returns an engine that runs its work on a pool, with a model
// that answers extraction with one fact for each chunk.
func backfilling(t *testing.T, s *Store, x *fakeModel) *mnemonic.Engine {
	t.Helper()
	e, err := mnemonic.New(s,
		extractsWith(x),
		mnemonic.WithWorkFailurePolicy(quiet))
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	t.Cleanup(func() { e.Close(false) })
	prepare(t)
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
		factOut{Text: "Bob moved to Lisbon", Class: "world"}))

	// Three documents, with no scope but the unsliced one. Extraction of the
	// unsliced scope runs on the pool as they arrive.
	documents(t, e, "Bob moved to Lisbon.", "Bob paints.", "Bob runs.")
	waitForIngest(t, s, e)
	before := count(t, s, `SELECT count(*) FROM facts`)

	made := declareScope(t, "tenant", mnemonic.Scope{Key: "user", Match: "user"})
	if err := e.Backfill(t.Context(), "tenant", made, time.Time{}); err != nil {
		t.Fatalf("Backfill() = %v", err)
	}
	waitForIngest(t, s, e)

	// One fact for each of the three documents, in the scope that was added.
	if got := count(t, s,
		`SELECT count(*) FROM facts WHERE scope_id = $1`, string(made.ID)); got != 3 {
		t.Errorf("%d facts of the new scope, want the three documents that came before it", got)
	}
	if got := count(t, s, `SELECT count(*) FROM facts`); got != before+3 {
		t.Errorf("%d facts, want the %d that were there and three more", got, before)
	}

}

// From starts the walk at a day, for an application that wants recent content
// and not a long history.
func TestBackfillStartsAtTheDayItIsGiven(t *testing.T) {
	s := open(t)
	e := backfilling(t, s, extracting(
		factOut{Text: "Bob moved to Lisbon", Class: "world"}))
	old := time.Date(2025, 1, 1, 12, 0, 0, 0, time.UTC)
	recent := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	for _, held := range []struct {
		text string
		at   time.Time
	}{{"one.", old}, {"two.", recent}, {"three.", recent}} {
		if _, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{
			Time: held.at,
			Tags: []mnemonic.Tag{{Key: "user", Value: "bob"}},
		}, strings.NewReader(held.text)); err != nil {
			t.Fatalf("Ingest() = %v", err)
		}
	}
	waitForIngest(t, s, e)

	made := declareScope(t, "tenant", mnemonic.Scope{Key: "user", Match: "user"})
	// The history before the day it starts at is left alone.
	if err := e.Backfill(t.Context(), "tenant", made, recent); err != nil {
		t.Fatalf("Backfill() = %v", err)
	}
	waitForIngest(t, s, e)
	if got := count(t, s,
		`SELECT count(*) FROM facts WHERE scope_id = $1`, string(made.ID)); got != 2 {
		t.Errorf("%d facts, want the two said on or after the day it started at", got)
	}
}

func TestBackfillPassesOverAChunkTheScopeDoesNotSelect(t *testing.T) {
	s := open(t)
	e := backfilling(t, s, extracting(
		factOut{Text: "Bob moved to Lisbon", Class: "world"}))
	documents(t, e, "Bob moved to Lisbon.")
	waitForIngest(t, s, e)

	// The documents carry user:bob, and this scope reads a key none of them
	// holds.
	made := declareScope(t, "tenant", mnemonic.Scope{Key: "team", Match: "team"})
	if err := e.Backfill(t.Context(), "tenant", made, time.Time{}); err != nil {
		t.Fatalf("Backfill() = %v", err)
	}
	waitForIngest(t, s, e)
	if got := count(t, s,
		`SELECT count(*) FROM facts WHERE scope_id = $1`, string(made.ID)); got != 0 {
		t.Errorf("%d facts, want none: no chunk carries the key of that scope", got)
	}
}

func TestBackfillOfAnEmptyPartitionDoesNothing(t *testing.T) {
	s := open(t)
	e := backfilling(t, s, extracting())
	made := declareScope(t, "tenant", mnemonic.Scope{Key: "user", Match: "user"})
	if err := e.Backfill(t.Context(), "tenant", made, time.Time{}); err != nil {
		t.Fatalf("Backfill() = %v", err)
	}
	waitForIngest(t, s, e)
	if got := count(t, s, `SELECT count(*) FROM pending_extraction`); got != 0 {
		t.Errorf("%d chunks wait, want none for a partition that holds no document", got)
	}
}

// A backfill queues the work and returns: the chunks it covers wait in the
// pending set, and nothing has run when it comes back.
//
// A row that is already waiting stands, so a second call while the first has
// not run queues nothing new. Once that work has run and left the set, a second
// call queues it again: a backfill does not record how far it reached.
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
	// A planning run reads the documents first: a backfill covers what planning
	// has already passed over.
	if err := e.PlanExtract(t.Context(), "tenant", scopesOf("tenant")); err != nil {
		t.Fatalf("PlanExtract() = %v", err)
	}
	made := declareScope(t, "tenant", mnemonic.Scope{Key: "user", Match: "user"})
	waiting := func() int64 {
		t.Helper()
		return count(t, s, `SELECT count(*) FROM pending_extraction WHERE scope_id = $1`, string(made.ID))
	}

	if err := e.Backfill(t.Context(), "tenant", made, time.Time{}); err != nil {
		t.Fatalf("Backfill() = %v", err)
	}
	if got := waiting(); got != 3 {
		t.Errorf("%d chunks wait for the scope, want the three that came before it", got)
	}
	if got := count(t, s, `SELECT count(*) FROM facts`); got != 0 {
		t.Errorf("%d facts, want none until the work runs", got)
	}

	// A second call while the work is still waiting queues nothing new.
	if err := e.Backfill(t.Context(), "tenant", made, time.Time{}); err != nil {
		t.Fatalf("Backfill() = %v", err)
	}
	if got := waiting(); got != 3 {
		t.Errorf("%d chunks wait after a second call, want the three that were there", got)
	}
}

// A scope the application does not pass gets no work: a planning run and a
// backfill read the scopes they are given, so a scope an application stops
// declaring simply stops being read.
func TestAScopeThatIsNotPassedTakesNoWork(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	if _, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{
		Tags: []mnemonic.Tag{{Key: "user", Value: "bob"}},
	}, strings.NewReader("Bob moved to Lisbon.")); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	user := mnemonic.Scope{ID: "99", Key: "user", Match: "user"}

	// A planning run that does not name it queues nothing for it.
	if err := e.PlanExtract(t.Context(), "tenant", scopesOf("tenant")); err != nil {
		t.Fatalf("PlanExtract() = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM pending_extraction WHERE scope_id = $1`, string(user.ID)); got != 0 {
		t.Errorf("%d chunks wait for a scope that was not passed, want none", got)
	}

	// A backfill that names it reads what came before it.
	if err := e.Backfill(t.Context(), "tenant", user, time.Time{}); err != nil {
		t.Fatalf("Backfill() = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM pending_extraction WHERE scope_id = $1`, string(user.ID)); got != 1 {
		t.Errorf("%d chunks wait once the scope is backfilled, want the chunk that came before it", got)
	}
}

// waitForIngest waits for the extraction of an ingest to be done: no chunk
// left waiting, and no extraction work left in the queue.
//
// The consolidation of those facts is other work. These engines hold no
// consolidation model, so the passes that the planning queues stay in the
// queue for a process that has one.
func waitForIngest(t *testing.T, s *Store, e *mnemonic.Engine) {
	t.Helper()
	waitFor(t, e, "the extraction of the ingests to be done", func() bool {
		return count(t, s, `SELECT count(*) FROM pending_extraction`) == 0 &&
			count(t, s, `SELECT count(*) FROM jobs WHERE type IN ('extract', 'merge_facts')`) == 0
	})
}

// An application backfills a scope before it declares that scope to its
// planner, and the two then cover disjoint sets: the backfill takes the
// documents a planning run has already read, and the planning runs that follow
// take the rest. No document is read twice, and none is passed over.
func TestABackfillBeforeTheScopeIsPlannedReadsEachDocumentOneTime(t *testing.T) {
	s := open(t)
	e := backfilling(t, s, extracting(
		factOut{Text: "Bob moved to Lisbon", Class: "world"}))
	documents(t, e, "Bob moved to Lisbon.")
	waitForIngest(t, s, e)

	// The scope is backfilled while no planning run holds it, and declared
	// after. The rows the backfill wrote wait for the first run that holds it.
	user := mnemonic.Scope{ID: "4242", Key: "user", Match: "user"}
	if err := e.Backfill(t.Context(), "tenant", user, time.Time{}); err != nil {
		t.Fatalf("Backfill() = %v", err)
	}
	declareScope(t, "tenant", user)
	waitForIngest(t, s, e)

	// Two more documents arrive, and the planning runs that read them hold the
	// scope, so the backfill has nothing to do with them.
	documents(t, e, "Bob paints.", "Bob runs.")
	waitForIngest(t, s, e)

	if got := count(t, s,
		`SELECT count(*) FROM facts WHERE scope_id = $1`, string(user.ID)); got != 3 {
		t.Errorf("%d facts of the scope, want one for each of the three documents", got)
	}
	// The same read a second way: no chunk of the scope holds two facts.
	if got := count(t, s, `SELECT count(*) FROM (
		SELECT chunk_id FROM facts WHERE scope_id = $1 AND chunk_id IS NOT NULL
		GROUP BY chunk_id HAVING count(*) > 1) AS held`, string(user.ID)); got != 0 {
		t.Errorf("%d chunks hold more than one fact of the scope, want none", got)
	}
}

// A backfill covers every document a planning run has read, and does not record
// record of how far it reached. A document that a planning run already covered
// for this scope is therefore read a second time, and the scope holds two facts
// of it.
//
// This is the cost of holding no state for a scope, and the ordering above is
// what avoids it.
func TestBackfillReadsAgainWhatAPlanningRunAlreadyCovered(t *testing.T) {
	s := open(t)
	e := backfilling(t, s, extracting(
		factOut{Text: "Bob moved to Lisbon", Class: "world"}))
	documents(t, e, "Bob moved to Lisbon.")
	waitForIngest(t, s, e)

	made := declareScope(t, "tenant", mnemonic.Scope{Key: "user", Match: "user"})
	// Two more documents arrive, and a planning run covers them for the scope
	// that is declared now.
	documents(t, e, "Bob paints.", "Bob runs.")
	waitForIngest(t, s, e)

	after := count(t, s, `SELECT count(*) FROM facts WHERE scope_id = $1`, string(made.ID))
	if after != 2 {
		t.Fatalf("%d facts of the scope before the backfill, want the two the planning run covered", after)
	}

	if err := e.Backfill(t.Context(), "tenant", made, time.Time{}); err != nil {
		t.Fatalf("Backfill() = %v", err)
	}
	waitForIngest(t, s, e)
	// One fact for the document that came before the scope, and a second fact
	// for each of the two the planning run had covered.
	if got := count(t, s,
		`SELECT count(*) FROM facts WHERE scope_id = $1`, string(made.ID)); got != 5 {
		t.Errorf("%d facts of the scope, want one for the document that came before it and two for each of the rest", got)
	}
}
