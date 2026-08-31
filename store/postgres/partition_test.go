package postgres

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/partite-ai/mnemonic"
	"github.com/partite-ai/mnemonic/page"
	"github.com/partite-ai/mnemonic/store"
)

// factIn writes one fact in the global scope of a partition and returns its
// identity. The write creates the partition if it is absent.
func factIn(t *testing.T, s *Store, p store.Partition, text string) store.FactID {
	t.Helper()
	var id store.FactID
	if err := s.Write(t.Context(), p, func(ctx context.Context, tx store.WriteTx) error {
		if err := tx.EnsurePartition(ctx); err != nil {
			return err
		}
		scopes, err := tx.Scopes(ctx)
		if err != nil {
			return err
		}
		made, err := tx.PutFacts(ctx, scopes[0].ID, []store.FactInput{{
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

// observationIn writes one observation over the facts named, in the global
// scope of a partition, and returns its identity.
func observationIn(t *testing.T, s *Store, p store.Partition, topic, text string, facts []store.FactID) store.ObservationID {
	t.Helper()
	var id store.ObservationID
	if err := s.Write(t.Context(), p, func(ctx context.Context, tx store.WriteTx) error {
		if err := tx.EnsurePartition(ctx); err != nil {
			return err
		}
		scopes, err := tx.Scopes(ctx)
		if err != nil {
			return err
		}
		var err2 error
		id, err2 = tx.CreateObservation(ctx, store.ObservationCreate{
			Scope: scopes[0].ID, ScopeTag: globalTag, Topic: topic,
			Text: text, Class: store.ClassWorld, Facts: facts, Tokens: 6,
		})
		return err2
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
	if n := count(t, s, `SELECT count(*) FROM facts WHERE id = $1`, int64(fact)); n != 1 {
		t.Errorf("rows of the fact = %d, want the fact to remain", n)
	}
	if n := count(t, s, `SELECT count(*) FROM observations WHERE id = $1`, int64(obs)); n != 1 {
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
			return tx.EnsurePartition(ctx)
		}); err != nil {
			t.Fatalf("EnsurePartition() = %v", err)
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
