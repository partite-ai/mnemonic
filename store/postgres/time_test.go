package postgres

import (
	"context"
	"sort"
	"testing"
	"time"

	"github.com/partite-ai/mnemonic/page"
	"github.com/partite-ai/mnemonic/store"
)

// A list ordered by time compares a key written from the time, so the order of
// two rows is the order of two strings. The times here are the ones that puts
// under strain: a moment with no fraction beside the same moment with one,
// fractions of different lengths, a second boundary, and a year of three
// digits.
//
// The store holds a time to the microsecond, which is what PostgreSQL holds, so
// the closest two of these lie one microsecond apart.
func times() []time.Time {
	base := time.Date(2025, 3, 4, 10, 0, 0, 0, time.UTC)
	return []time.Time{
		base,
		base.Add(time.Microsecond),
		base.Add(50 * time.Millisecond),
		base.Add(100 * time.Millisecond),
		base.Add(900 * time.Millisecond),
		base.Add(time.Second),
		base.Add(-time.Microsecond),
		time.Date(999, 1, 1, 0, 0, 0, 0, time.UTC),
	}
}

func TestAListOrderedByTimeReadsTheTimesInOrder(t *testing.T) {
	s := open(t)
	want := times()
	sort.Slice(want, func(i, j int) bool { return want[i].Before(want[j]) })
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		if err := tx.EnsurePartition(ctx); err != nil {
			return err
		}
		// Written in an order that is not the order of the times, so the
		// result is the order of the column and not the order of the writes.
		for _, i := range []int{3, 7, 0, 5, 2, 6, 4, 1} {
			if _, err := tx.PutDocument(ctx, store.DocumentInput{Time: times()[i]}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("write the documents: %v", err)
	}

	// Two at a time, so every page but the last starts from a cursor.
	var got []time.Time
	search := store.DocumentSearch{Parameters: page.Parameters[store.DocumentSort]{
		Limit: 2, Sort: store.DocumentByTime,
	}}
	for range len(want) {
		var set page.Set[store.Document]
		if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
			var err error
			set, err = tx.ListDocuments(ctx, search)
			return err
		}); err != nil {
			t.Fatalf("ListDocuments() = %v", err)
		}
		for _, d := range set.Records {
			got = append(got, d.Time)
		}
		if set.Last {
			break
		}
		search.Cursor = set.Cursor
	}

	if len(got) != len(want) {
		t.Fatalf("the pages held %d documents, want %d", len(got), len(want))
	}
	for i := range want {
		if !got[i].Equal(want[i]) {
			t.Errorf("document %d is at %s, want %s", i,
				got[i].Format(time.RFC3339Nano), want[i].Format(time.RFC3339Nano))
		}
	}
}

// A time that an application gives in another offset is the same moment as the
// one it gives in UTC. The store keeps the moment, so the two read back equal
// and a list orders them by when they happened.
func TestATimeInAnotherZoneIsTheMomentItNames(t *testing.T) {
	s := open(t)
	zone := time.FixedZone("west", -8*60*60)
	local := time.Date(2025, 3, 4, 0, 0, 0, 0, zone)
	utc := time.Date(2025, 3, 4, 9, 0, 0, 0, time.UTC)
	if !local.Before(utc) {
		t.Fatalf("the fixture is wrong: %s is not before %s", local, utc)
	}

	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		if err := tx.EnsurePartition(ctx); err != nil {
			return err
		}
		if _, err := tx.PutDocument(ctx, store.DocumentInput{Time: utc, ExternalID: "utc"}); err != nil {
			return err
		}
		_, err := tx.PutDocument(ctx, store.DocumentInput{Time: local, ExternalID: "local"})
		return err
	}); err != nil {
		t.Fatalf("write the documents: %v", err)
	}

	var set page.Set[store.Document]
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		set, err = tx.ListDocuments(ctx, store.DocumentSearch{Parameters: page.Parameters[store.DocumentSort]{Sort: store.DocumentByTime}})
		return err
	}); err != nil {
		t.Fatalf("ListDocuments() = %v", err)
	}
	if len(set.Records) != 2 {
		t.Fatalf("the list held %d documents, want 2", len(set.Records))
	}
	if set.Records[0].ExternalID != "local" {
		t.Errorf("the first document is %q, want the one the other zone names first",
			set.Records[0].ExternalID)
	}
	if !set.Records[0].Time.Equal(local) {
		t.Errorf("the time reads %s, want the moment %s names", set.Records[0].Time, local)
	}
}
