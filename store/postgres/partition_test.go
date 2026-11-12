package postgres

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/partite-ai/mnemonic"
	"github.com/partite-ai/mnemonic/store"
)

// partitionWithScope returns the unsliced scope of these tests, and declares it
// if the partition has none. A write needs a scope to tag what it writes, and
// it writes the partition key it names on its own.
func partitionWithScope(t *testing.T, s *Store, p store.Partition) store.ScopeID {
	t.Helper()
	return store.ScopeID(declareScope(t, mnemonic.Partition(p), mnemonic.Scope{
		Kind: mnemonic.ScopeUnsliced,
		Key:  allScopeKey, Value: allScopeValue,
	}).ID)
}

// factIn writes one fact in the unsliced scope of a partition and returns its
// identity. It writes the partition and that scope if they are absent.
func factIn(t *testing.T, s *Store, p store.Partition, text string) store.FactID {
	t.Helper()
	scope := partitionWithScope(t, s, p)
	var id store.FactID
	if err := s.Write(t.Context(), p, func(ctx context.Context, tx store.WriteTx) error {
		made, err := tx.PutFacts(ctx, scopeNamed(scope), []store.FactInput{{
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

// A partition is a hard boundary, so an identity of one partition has no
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

// A partition is a key: the first write that names one writes it, and a read of
// a key that nothing has written returns nothing.
func TestTheFirstWriteWritesThePartition(t *testing.T) {
	s := open(t)
	e := newBareEngine(t, s)
	ctx := t.Context()

	got, err := e.Recall(ctx, "tenant", mnemonic.RecallQuery{Query: "Bob", Budget: 500})
	if err != nil || len(got.Records) != 0 {
		t.Errorf("Recall() of a key nothing has written = %d records, %v, want none and no error",
			len(got.Records), err)
	}
	if n := count(t, s, `SELECT count(*) FROM partitions`); n != 0 {
		t.Fatalf("%d partitions after a read, want none: a read writes nothing", n)
	}

	// The application declares no scope for this partition. It takes a document
	// and cuts it into chunks, and it has no fact.
	if _, err := e.Ingest(ctx, "tenant", mnemonic.DocumentInput{},
		strings.NewReader("a turn")); err != nil {
		t.Errorf("Ingest() into a key nothing has written = %v", err)
	}
	if n := count(t, s, `SELECT count(*) FROM partitions`); n != 1 {
		t.Errorf("%d partitions after the ingest, want the one it wrote", n)
	}
	if got := count(t, s, `SELECT count(*) FROM chunks`); got != 1 {
		t.Errorf("%d chunks after the ingest, want the one it cut", got)
	}
	if got := count(t, s, `SELECT count(*) FROM pending_extraction`); got != 0 {
		t.Errorf("%d chunks wait for extraction, want none until a planning run", got)
	}

	// A partition that declares no scope still keeps what it is told to keep.
	// Nothing distills it, which is what declaring no scope asks for.
	if err := e.WriteFact(ctx, "tenant", scopesOf("tenant"), mnemonic.WrittenFact{
		Text: "Bob ships on Friday", Class: mnemonic.ClassWorld,
	}); err != nil {
		t.Errorf("WriteFact() into a partition with no scope = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM facts WHERE scope_id IS NULL`); got != 1 {
		t.Errorf("%d facts of no scope, want the one that was written", got)
	}
}

// A partition's records are its active facts, its observations and its
// chunks. A merged fact is not counted, and neither is a partition's record in
// another.
func TestRecordCountsCountEachPartition(t *testing.T) {
	s := open(t)
	e := newBareEngine(t, s)
	ctx := t.Context()

	if _, err := e.Ingest(ctx, "a", mnemonic.DocumentInput{}, strings.NewReader("a turn")); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	kept := factIn(t, s, "a", "Bob ships on Friday")
	merged := factIn(t, s, "a", "Bob ships Friday")
	if err := s.Write(ctx, "a", func(ctx context.Context, tx store.WriteTx) error {
		return tx.MarkMerged(ctx, []store.FactMerge{{Fact: merged, Into: kept}})
	}); err != nil {
		t.Fatalf("MarkMerged() = %v", err)
	}
	fact := factIn(t, s, "b", "Ann leads the team")
	observationIn(t, s, "b", "team", "Ann leads the team", []store.FactID{fact})

	counts, err := e.RecordCounts(ctx)
	if err != nil {
		t.Fatalf("RecordCounts() = %v", err)
	}
	got := map[mnemonic.Partition]int64{}
	for _, c := range counts {
		got[c.Partition] = c.Records
	}
	if got["a"] != 2 {
		t.Errorf("partition a has %d records, want its chunk and the fact that was not merged", got["a"])
	}
	if got["b"] != 2 {
		t.Errorf("partition b has %d records, want its fact and its observation", got["b"])
	}
}
