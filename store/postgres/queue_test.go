package postgres

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mnemonic"
	"github.com/partite-ai/mnemonic/store"
)

// abandoned gives up on a number of pieces of work and returns the engine that
// reads them.
func abandoned(t *testing.T, s *Store, kinds ...store.JobType) *mnemonic.Engine {
	t.Helper()
	e := newEngine(t, s, mnemonic.WithoutSweeps())
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		return tx.EnsurePartition(ctx)
	}); err != nil {
		t.Fatalf("EnsurePartition() = %v", err)
	}
	specs := make([]store.JobSpec, len(kinds))
	for i, kind := range kinds {
		specs[i] = store.JobSpec{
			Type:    kind,
			Subject: store.RecordRef{Type: store.RecordChunk, ID: int64(i + 1)},
		}
	}
	enqueue(t, s, specs...)

	c, err := s.Claimant(t.Context())
	if err != nil {
		t.Fatalf("Claimant() = %v", err)
	}
	defer c.Close(t.Context())
	for _, job := range claim(t, c, len(kinds)) {
		if err := c.Abandon(t.Context(), job, "the model refused it"); err != nil {
			t.Fatalf("Abandon() = %v", err)
		}
	}
	return e
}

func TestFailedWorkReadsWhatWasGivenUpOn(t *testing.T) {
	s := open(t)
	e := abandoned(t, s, store.JobEmbed, store.JobExtract)

	got, err := e.FailedWork(t.Context(), mnemonic.FailedWorkSearch{})
	if err != nil {
		t.Fatalf("FailedWork() = %v", err)
	}
	if len(got.Records) != 2 || !got.Last {
		t.Fatalf("FailedWork() returned %d pieces, want both", len(got.Records))
	}
	one := got.Records[0]
	if one.Partition != "tenant" || one.Reason != "the model refused it" || one.FailedAt.IsZero() {
		t.Errorf("the first piece reads %+v, want the work of that partition and why it stopped", one)
	}
	if one.Subject.Type != mnemonic.RecordChunk {
		t.Errorf("the subject is %v, want the record the work was about", one.Subject)
	}

	// The kind narrows it, and the count reads the same filter.
	held, err := e.FailedWork(t.Context(), mnemonic.FailedWorkSearch{
		Type: optional.Of(mnemonic.WorkTypeEmbed),
	})
	if err != nil {
		t.Fatalf("FailedWork() = %v", err)
	}
	if len(held.Records) != 1 || held.Records[0].Type != mnemonic.WorkTypeEmbed {
		t.Errorf("a list of embedding work returned %v", held.Records)
	}
	if n, err := e.CountFailedWork(t.Context(), mnemonic.FailedWorkSearch{
		Type: optional.Of(mnemonic.WorkTypeEmbed),
	}); err != nil || n != 1 {
		t.Errorf("CountFailedWork() = %d, %v, want the one piece of embedding work", n, err)
	}
	if n, err := e.CountFailedWork(t.Context(), mnemonic.FailedWorkSearch{
		Partition: optional.Of(mnemonic.Partition("other")),
	}); err != nil || n != 0 {
		t.Errorf("CountFailedWork() = %d, %v, want none for a partition that failed nothing", n, err)
	}
}

func TestFailedWorkReadsOnePageAtATime(t *testing.T) {
	s := open(t)
	e := abandoned(t, s, store.JobEmbed, store.JobEmbed, store.JobEmbed)

	first, err := e.FailedWork(t.Context(), mnemonic.FailedWorkSearch{})
	if err != nil {
		t.Fatalf("FailedWork() = %v", err)
	}
	if len(first.Records) != 3 {
		t.Fatalf("a list with no limit returned %d pieces, want all three", len(first.Records))
	}

	var seen []mnemonic.WorkID
	cursor := ""
	for range 3 {
		page, err := e.FailedWork(t.Context(), pagedFailed(cursor))
		if err != nil {
			t.Fatalf("FailedWork() = %v", err)
		}
		if len(page.Records) != 1 {
			t.Fatalf("a page of one holds %d pieces", len(page.Records))
		}
		seen = append(seen, page.Records[0].ID)
		cursor = page.Cursor
	}
	if len(seen) != 3 || seen[0] == seen[1] || seen[1] == seen[2] {
		t.Errorf("the pages returned %v, want each piece one time", seen)
	}
}

func TestRequeueWorkPutsItBackAndDiscardRemovesIt(t *testing.T) {
	s := open(t)
	e := abandoned(t, s, store.JobEmbed, store.JobExtract)

	got, err := e.FailedWork(t.Context(), mnemonic.FailedWorkSearch{})
	if err != nil {
		t.Fatalf("FailedWork() = %v", err)
	}
	first, second := got.Records[0].ID, got.Records[1].ID

	if err := e.RequeueWork(t.Context(), []mnemonic.WorkID{first}); err != nil {
		t.Fatalf("RequeueWork() = %v", err)
	}
	if n := count(t, s, `SELECT count(*) FROM jobs WHERE attempts = 0`); n != 1 {
		t.Errorf("%d jobs are in the queue with their attempts reset, want the one put back", n)
	}
	if n, err := e.CountFailedWork(t.Context(), mnemonic.FailedWorkSearch{}); err != nil || n != 1 {
		t.Errorf("CountFailedWork() = %d, %v, want the one that is left", n, err)
	}

	if err := e.DiscardWork(t.Context(), []mnemonic.WorkID{second}); err != nil {
		t.Fatalf("DiscardWork() = %v", err)
	}
	if n, err := e.CountFailedWork(t.Context(), mnemonic.FailedWorkSearch{}); err != nil || n != 0 {
		t.Errorf("CountFailedWork() = %d, %v, want none", n, err)
	}
	if n := count(t, s, `SELECT count(*) FROM jobs`); n != 1 {
		t.Errorf("%d jobs in the queue, want the one that was put back", n)
	}
}

// A consolidation pass that is abandoned leaves the queue and is not kept in
// the failed list. Its facts stay pending, and the next sweep queues the pass
// again.
func TestAnAbandonedConsolidationPassIsNotKept(t *testing.T) {
	s := open(t)
	c := &fakeModel{answer: func(*ask) (any, error) {
		return nil, errors.New("the service is down")
	}}
	queue := make(chan mnemonic.WorkQueue, 1)
	e, err := mnemonic.New(s,
		mnemonic.WithConsolidationModel(c),
		mnemonic.WithoutSweeps(),
		mnemonic.WithWorkDispatcher(func(_ context.Context, q mnemonic.WorkQueue) { queue <- q }),
		mnemonic.WithWorkFailurePolicy(func(context.Context, mnemonic.WorkFailure) mnemonic.WorkAction {
			return mnemonic.AbandonWork()
		}),
	)
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	t.Cleanup(func() { e.Close(false) })
	if err := e.WriteFact(t.Context(), "tenant", mnemonic.WrittenFact{
		Text: "Bob moved to Lisbon", Class: mnemonic.ClassWorld,
	}); err != nil {
		t.Fatalf("WriteFact() = %v", err)
	}
	if err := e.PlanConsolidation(t.Context()); err != nil {
		t.Fatalf("PlanConsolidation() = %v", err)
	}

	items, err := (<-queue).TakeWork(t.Context(), 10, mnemonic.WorkFilter{
		Types: []mnemonic.WorkType{mnemonic.WorkTypeConsolidate},
	})
	if err != nil {
		t.Fatalf("TakeWork() = %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("took %d consolidation passes, want 1", len(items))
	}
	if err := items[0].Run(t.Context()); err != nil {
		t.Fatalf("Run() = %v", err)
	}
	if n := count(t, s, `SELECT count(*) FROM jobs`); n != 0 {
		t.Errorf("%d jobs in the queue, want the abandoned pass gone", n)
	}
	if n, err := e.CountFailedWork(t.Context(), mnemonic.FailedWorkSearch{}); err != nil || n != 0 {
		t.Errorf("CountFailedWork() = %d, %v, want no pass in the failed list", n, err)
	}

	if err := e.PlanConsolidation(t.Context()); err != nil {
		t.Fatalf("PlanConsolidation() = %v", err)
	}
	if n := count(t, s, `SELECT count(*) FROM jobs WHERE type = $1`, string(store.JobConsolidate)); n != 1 {
		t.Errorf("the sweep queued %d passes, want the pass over the facts that are still pending", n)
	}
}

func TestRequeueAndDiscardOfNothingDoNothing(t *testing.T) {
	s := open(t)
	e := abandoned(t, s, store.JobEmbed)
	if err := errors.Join(
		e.RequeueWork(t.Context(), nil),
		e.DiscardWork(t.Context(), nil),
	); err != nil {
		t.Errorf("a call that names no work returned %v", err)
	}
	if n, err := e.CountFailedWork(t.Context(), mnemonic.FailedWorkSearch{}); err != nil || n != 1 {
		t.Errorf("CountFailedWork() = %d, %v, want the piece that was there", n, err)
	}
}

// pagedFailed reads one piece of failed work from a cursor.
func pagedFailed(cursor string) mnemonic.FailedWorkSearch {
	var s mnemonic.FailedWorkSearch
	s.Cursor, s.Limit = cursor, 1
	return s
}

func TestPartitionsListsWhatTheStoreHoldsAndRemovesOne(t *testing.T) {
	s := open(t)
	e := newEngine(t, s, mnemonic.WithoutSweeps())
	for _, p := range []mnemonic.Partition{"alice", "bob", "carol"} {
		if _, err := e.Ingest(t.Context(), p, mnemonic.DocumentInput{
			Tags: []mnemonic.Tag{{Key: "user", Value: string(p)}},
		}, strings.NewReader("a turn of "+string(p))); err != nil {
			t.Fatalf("Ingest() = %v", err)
		}
	}

	got, err := e.Partitions(t.Context(), mnemonic.PartitionSearch{})
	if err != nil {
		t.Fatalf("Partitions() = %v", err)
	}
	want := []mnemonic.Partition{"alice", "bob", "carol"}
	if !slices.Equal(got.Records, want) {
		t.Errorf("Partitions() = %v, want %v", got.Records, want)
	}
	if n, err := e.CountPartitions(t.Context()); err != nil || n != 3 {
		t.Errorf("CountPartitions() = %d, %v, want 3", n, err)
	}

	// One page at a time, and the cursor names where the next page starts.
	first, err := e.Partitions(t.Context(), mnemonic.PartitionSearch{Limit: 2})
	if err != nil {
		t.Fatalf("Partitions() = %v", err)
	}
	if len(first.Records) != 2 || first.Last {
		t.Fatalf("the first page holds %v", first.Records)
	}
	next, err := e.Partitions(t.Context(), mnemonic.PartitionSearch{Limit: 2, Cursor: first.Cursor})
	if err != nil {
		t.Fatalf("Partitions() = %v", err)
	}
	if len(next.Records) != 1 || next.Records[0] != "carol" || !next.Last {
		t.Errorf("the second page holds %v, want the last partition", next.Records)
	}
}

func TestRemovingAPartitionTakesEverythingItHolds(t *testing.T) {
	s := open(t)
	e := engineWith(t, s, namedEmbedder{"old", 3}, nil)
	for _, p := range []mnemonic.Partition{"alice", "bob"} {
		ingested(t, s, e, "a turn of "+string(p), p)
	}
	if err := s.Write(t.Context(), "alice", func(ctx context.Context, tx store.WriteTx) error {
		_, err := tx.CreateScope(ctx, store.Scope{Key: "user", Name: "The user"})
		return err
	}); err != nil {
		t.Fatalf("CreateScope() = %v", err)
	}
	before := count(t, s, `SELECT count(*) FROM chunks`)
	if before != 2 {
		t.Fatalf("%d chunks, want one for each partition", before)
	}

	if err := e.DeletePartition(t.Context(), "alice"); err != nil {
		t.Fatalf("DeletePartition() = %v", err)
	}
	for _, q := range []string{
		`SELECT count(*) FROM documents d JOIN partitions p ON p.id = d.partition_id WHERE p.key = 'alice'`,
		`SELECT count(*) FROM scopes s JOIN partitions p ON p.id = s.partition_id WHERE p.key = 'alice'`,
		`SELECT count(*) FROM partitions WHERE key = 'alice'`,
	} {
		if n := count(t, s, q); n != 0 {
			t.Errorf("%d rows left for the partition that went: %s", n, q)
		}
	}
	// The chunk of that partition went with its document, and its vector with
	// the chunk.
	if n := count(t, s, `SELECT count(*) FROM chunks`); n != 1 {
		t.Errorf("%d chunks, want the one of the partition that stays", n)
	}
	if n := count(t, s, `SELECT count(*) FROM embeddings`); n != 1 {
		t.Errorf("%d embeddings, want the one of the partition that stays", n)
	}
	if n := vectors(t, s, 3, ""); n != 1 {
		t.Errorf("%d vectors, want the one of the partition that stays", n)
	}
	// The partition that stays is untouched.
	if n := count(t, s,
		`SELECT count(*) FROM documents d JOIN partitions p ON p.id = d.partition_id WHERE p.key = 'bob'`); n != 1 {
		t.Errorf("%d documents of the other partition, want the one it holds", n)
	}
	if err := e.DeletePartition(t.Context(), "alice"); !errors.Is(err, mnemonic.ErrNotFound) {
		t.Errorf("DeletePartition() of a partition that is gone = %v, want ErrNotFound", err)
	}
}

func TestRemovingAPartitionTakesTheWorkItGaveUpOn(t *testing.T) {
	s := open(t)
	e := abandoned(t, s, store.JobEmbed)
	if n, err := e.CountFailedWork(t.Context(), mnemonic.FailedWorkSearch{}); err != nil || n != 1 {
		t.Fatalf("CountFailedWork() = %d, %v, want the piece that was given up on", n, err)
	}
	if err := e.DeletePartition(t.Context(), "tenant"); err != nil {
		t.Fatalf("DeletePartition() = %v", err)
	}
	// The failed table holds no key of its own, so the removal takes its rows.
	if n := count(t, s, `SELECT count(*) FROM failed_jobs`); n != 0 {
		t.Errorf("%d rows of failed work, want none", n)
	}
}

func TestRemovingAPartitionTakesTheStatesItArchived(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	ctx := t.Context()

	for _, p := range []store.Partition{"alice", "bob"} {
		fact := factIn(t, s, p, "a claim of "+string(p))
		obs := observationIn(t, s, p, "a topic", "a text of "+string(p),
			[]store.FactID{fact})
		// Removing an observation archives the state it was in.
		if err := s.Write(ctx, p, func(ctx context.Context, tx store.WriteTx) error {
			return tx.DeleteObservations(ctx, []store.ObservationID{obs})
		}); err != nil {
			t.Fatalf("DeleteObservations() = %v", err)
		}
	}
	if n := count(t, s, `SELECT count(*) FROM observation_archive`); n != 2 {
		t.Fatalf("%d archived states, want one for each partition", n)
	}

	if err := e.DeletePartition(ctx, "alice"); err != nil {
		t.Fatalf("DeletePartition() = %v", err)
	}
	// The archive holds no key of its own, so the removal takes its rows.
	if n := count(t, s, `SELECT count(*) FROM observation_archive`); n != 1 {
		t.Errorf("%d archived states, want the one of the partition that stays", n)
	}
	if n := count(t, s, `SELECT count(*) FROM observation_archive oa
		JOIN partitions p ON p.id = oa.partition_id WHERE p.key = 'bob'`); n != 1 {
		t.Errorf("%d archived states of the other partition, want the one it holds", n)
	}
}
