package sqlite

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/partite-ai/mnemonic"
	"github.com/partite-ai/mnemonic/page"
	"github.com/partite-ai/mnemonic/store"
)

// partitionWithScope writes a partition and the unsliced scope of these tests
// if they are absent, and returns that scope. A write needs both: a partition
// comes from a call of its own, and it holds no scope until one is created.
func partitionWithScope(t *testing.T, s *Store, p store.Partition) store.ScopeID {
	t.Helper()
	var id store.ScopeID
	if err := s.Write(t.Context(), p, func(ctx context.Context, tx store.WriteTx) error {
		if err := tx.CreatePartition(ctx); err != nil && !errors.Is(err, store.ErrPartitionExists) {
			return err
		}
		held, err := tx.Scopes(ctx)
		if err != nil {
			return err
		}
		if len(held) > 0 {
			id = held[0].ID
			return nil
		}
		id, err = tx.CreateScope(ctx, store.Scope{
			Name: "All", Kind: store.ScopeUnsliced,
			Key: allScopeKey, Value: allScopeValue,
		})
		return err
	}); err != nil {
		t.Fatalf("prepare the partition %q: %v", p, err)
	}
	return id
}

// createPartition writes one partition, which every write into it needs. It
// passes over a partition that is there already, so a test calls it for each
// write it makes and never has to know which call wrote the record.
func createPartition(t *testing.T, s *Store, p store.Partition) {
	t.Helper()
	err := s.Write(t.Context(), p, func(ctx context.Context, tx store.WriteTx) error {
		return tx.CreatePartition(ctx)
	})
	if err != nil && !errors.Is(err, store.ErrPartitionExists) {
		t.Fatalf("CreatePartition(%q) = %v", p, err)
	}
}

// factIn writes one fact in the unsliced scope of a partition and returns its
// identity. It writes the partition and that scope if they are absent.
func factIn(t *testing.T, s *Store, p store.Partition, text string) store.FactID {
	t.Helper()
	scope := partitionWithScope(t, s, p)
	var id store.FactID
	if err := s.Write(t.Context(), p, func(ctx context.Context, tx store.WriteTx) error {
		made, err := tx.PutFacts(ctx, scope, []store.FactInput{{
			Text: text, Class: store.ClassWorld, Origin: store.OriginStated, Tokens: 4,
		}})
		if err != nil {
			return err
		}
		id = made[0]
		return nil
	}); err != nil {
		t.Fatalf("write a fact in %q: %v", p, err)
	}
	return id
}

// observationIn writes one observation over the facts named, in the unsliced
// scope of a partition, and returns its identity.
func observationIn(t *testing.T, s *Store, p store.Partition, topic, text string, facts []store.FactID) store.ObservationID {
	t.Helper()
	scope := partitionWithScope(t, s, p)
	var id store.ObservationID
	if err := s.Write(t.Context(), p, func(ctx context.Context, tx store.WriteTx) error {
		var err error
		id, err = tx.CreateObservation(ctx, store.ObservationCreate{
			Scope: scope, ScopeTag: allTag, Topic: topic,
			Text: text, Class: store.ClassWorld, Facts: facts, Tokens: 6,
		})
		return err
	}); err != nil {
		t.Fatalf("write an observation in %q: %v", p, err)
	}
	return id
}

// A partition is a hard boundary, so an identity of one partition names no
// record in another, whether the caller reads it or removes it.
func TestARecordOfOnePartitionIsNotReachedFromAnother(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	ctx := t.Context()

	fact := factIn(t, s, "alice", "Alice ships on Friday")
	obs := observationIn(t, s, "alice", "when Alice ships",
		"Alice ships on Friday.", []store.FactID{fact})

	// bravo holds records of its own, so the partition exists and the reads
	// below test the predicate rather than a partition that is absent.
	factIn(t, s, "bravo", "Bravo ships on Monday")

	if _, err := e.Fact(ctx, "bravo", mnemonic.FactID(fact)); !errors.Is(err, mnemonic.ErrNotFound) {
		t.Errorf("Fact() of another partition's fact = %v, want ErrNotFound", err)
	}
	if _, err := e.Observation(ctx, "bravo", mnemonic.ObservationID(obs)); !errors.Is(err, mnemonic.ErrNotFound) {
		t.Errorf("Observation() of another partition's observation = %v, want ErrNotFound", err)
	}
	if err := e.DeleteFact(ctx, "bravo", mnemonic.FactID(fact)); !errors.Is(err, mnemonic.ErrNotFound) {
		t.Errorf("DeleteFact() of another partition's fact = %v, want ErrNotFound", err)
	}
	if err := e.DeleteObservation(ctx, "bravo", mnemonic.ObservationID(obs)); !errors.Is(err, mnemonic.ErrNotFound) {
		t.Errorf("DeleteObservation() of another partition's observation = %v, want ErrNotFound", err)
	}

	// Neither removal reached the records, and their own partition still
	// reads them.
	if _, err := e.Fact(ctx, "alice", mnemonic.FactID(fact)); err != nil {
		t.Errorf("Fact() of its own partition = %v, want the fact", err)
	}
	if _, err := e.Observation(ctx, "alice", mnemonic.ObservationID(obs)); err != nil {
		t.Errorf("Observation() of its own partition = %v, want the observation", err)
	}
}

// A removal a partition issues for a record it does not hold changes nothing:
// no observation of the owner is marked dirty, and no state of it is archived.
func TestARemovalFromAnotherPartitionLeavesTheRecordUntouched(t *testing.T) {
	s := open(t)
	ctx := t.Context()

	fact := factIn(t, s, "alice", "Alice ships on Friday")
	obs := observationIn(t, s, "alice", "when Alice ships",
		"Alice ships on Friday.", []store.FactID{fact})
	factIn(t, s, "bravo", "Bravo ships on Monday")

	if err := s.Write(ctx, "bravo", func(ctx context.Context, tx store.WriteTx) error {
		if err := tx.DeleteFacts(ctx, []store.FactID{fact}); err != nil {
			return err
		}
		return tx.DeleteObservations(ctx, []store.ObservationID{obs})
	}); err != nil {
		t.Fatalf("Write() = %v", err)
	}

	if n := count(t, s, `SELECT count(*) FROM observations WHERE removals <> 0`); n != 0 {
		t.Errorf("observations marked dirty = %d, want 0", n)
	}
	if n := count(t, s, `SELECT count(*) FROM observation_archive`); n != 0 {
		t.Errorf("archive rows = %d, want 0", n)
	}
	if n := count(t, s, `SELECT count(*) FROM facts WHERE id = ?`, int64(fact)); n != 1 {
		t.Errorf("rows of the fact = %d, want the fact to remain", n)
	}
	if n := count(t, s, `SELECT count(*) FROM observations WHERE id = ?`, int64(obs)); n != 1 {
		t.Errorf("rows of the observation = %d, want the observation to remain", n)
	}

	var held map[store.FactID][]store.ObservationID
	if err := s.Read(ctx, "bravo", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		held, err = tx.ObservationsOfFacts(ctx, []store.FactID{fact})
		return err
	}); err != nil {
		t.Fatalf("Read() = %v", err)
	}
	if len(held) != 0 {
		t.Errorf("ObservationsOfFacts() of another partition's fact = %v, want none", held)
	}
}

// The list of partitions reads a page of the default size when it names no
// limit, which is the list that the system transaction reads.
func TestAListOfPartitionsWithNoLimitReadsAPageOfTheDefaultSize(t *testing.T) {
	s := open(t)
	for i := range DefaultPageSize + 1 {
		p := store.Partition(fmt.Sprintf("tenant-%03d", i))
		if err := s.Write(t.Context(), p, func(ctx context.Context, tx store.WriteTx) error {
			return tx.CreatePartition(ctx)
		}); err != nil {
			t.Fatalf("CreatePartition() = %v", err)
		}
	}
	var got page.Set[store.Partition]
	if err := s.ReadSystem(t.Context(), func(ctx context.Context, tx store.SystemReadTx) error {
		var err error
		got, err = tx.ListPartitions(ctx, store.PartitionSearch{})
		return err
	}); err != nil {
		t.Fatalf("ListPartitions() = %v", err)
	}
	if len(got.Records) != DefaultPageSize || got.Last {
		t.Errorf("the page holds %d partitions and last = %v, want %d and a page after it",
			len(got.Records), got.Last, DefaultPageSize)
	}
}

// Mnemonic writes no partition on its own. Every write into a partition the
// store does not hold fails, a read of one writes nothing, and a create of a
// partition the store holds already reports that it wrote nothing.
func TestAWriteNeedsThePartitionToExist(t *testing.T) {
	s := open(t)
	e := newBareEngine(t, s)
	ctx := t.Context()

	if _, err := e.Ingest(ctx, "tenant", mnemonic.DocumentInput{},
		strings.NewReader("a turn")); !errors.Is(err, mnemonic.ErrNotFound) {
		t.Errorf("Ingest() = %v, want ErrNotFound", err)
	}
	if _, err := e.CreateScope(ctx, "tenant", mnemonic.ScopeCreateInput{
		Name: "Team", Key: "team",
	}); !errors.Is(err, mnemonic.ErrNotFound) {
		t.Errorf("CreateScope() = %v, want ErrNotFound", err)
	}
	if err := e.WriteFact(ctx, "tenant", mnemonic.WrittenFact{
		Text: "Bob ships on Friday", Class: mnemonic.ClassWorld,
	}); !errors.Is(err, mnemonic.ErrNotFound) {
		t.Errorf("WriteFact() = %v, want ErrNotFound", err)
	}
	got, err := e.Recall(ctx, "tenant", mnemonic.RecallQuery{Query: "Bob", Budget: 500})
	if err != nil || len(got.Records) != 0 {
		t.Errorf("Recall() of a partition that does not exist = %d records, %v, want none and no error",
			len(got.Records), err)
	}
	if n, err := e.CountPartitions(ctx); err != nil || n != 0 {
		t.Fatalf("CountPartitions() = %d, %v, want none after calls that each failed", n, err)
	}

	if err := e.CreatePartition(ctx, "tenant"); err != nil {
		t.Fatalf("CreatePartition() = %v", err)
	}
	if err := e.CreatePartition(ctx, "tenant"); !errors.Is(err, mnemonic.ErrPartitionExists) {
		t.Errorf("a second CreatePartition() = %v, want ErrPartitionExists", err)
	}
	if n, err := e.CountPartitions(ctx); err != nil || n != 1 {
		t.Errorf("CountPartitions() = %d, %v, want the one that was written", n, err)
	}

	// The new partition holds no scope. It takes a document and cuts it into
	// chunks, and it holds no fact until the application declares a scope.
	held, err := e.Scopes(ctx, "tenant", mnemonic.ScopeSearch{})
	if err != nil || len(held.Records) != 0 {
		t.Errorf("Scopes() = %v, %v, want none for a new partition", scopeNames(held), err)
	}
	if _, err := e.Ingest(ctx, "tenant", mnemonic.DocumentInput{},
		strings.NewReader("a turn")); err != nil {
		t.Errorf("Ingest() into a partition with no scope = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM chunks`); got != 1 {
		t.Errorf("%d chunks after the ingest, want the one it cut", got)
	}
	if got := count(t, s, `SELECT count(*) FROM pending_extraction`); got != 0 {
		t.Errorf("%d chunks wait for extraction, want none where no scope selects them", got)
	}
	// A partition that declares no scope still keeps what it is told to keep.
	// Nothing distills it, which is what declaring no scope asks for.
	if err := e.WriteFact(ctx, "tenant", mnemonic.WrittenFact{
		Text: "Bob ships on Friday", Class: mnemonic.ClassWorld,
	}); err != nil {
		t.Errorf("WriteFact() into a partition with no scope = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM facts WHERE scope_id IS NULL`); got != 1 {
		t.Errorf("%d facts of no scope, want the one that was written", got)
	}
}
