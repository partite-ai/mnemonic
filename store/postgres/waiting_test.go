package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/partite-ai/mnemonic/store"
)

// enqueueIn queues one job of a type in a partition.
func enqueueIn(t *testing.T, s *Store, p store.Partition, kind store.JobType) {
	t.Helper()
	if err := s.Write(t.Context(), p, func(ctx context.Context, tx store.WriteTx) error {
		return tx.Enqueue(ctx, []store.JobSpec{{
			Type:    kind,
			Subject: store.JobSubject{Type: store.RecordChunk, ID: "1"},
		}})
	}); err != nil {
		t.Fatalf("Enqueue() = %v", err)
	}
}

func waitingPartitions(t *testing.T, s *Store, types []store.JobType, after int64, limit int) []store.WaitingPartition {
	t.Helper()
	var out []store.WaitingPartition
	if err := s.ReadSystem(t.Context(), func(ctx context.Context, tx store.SystemReadTx) error {
		var err error
		out, err = tx.WaitingPartitions(ctx, types, time.Now(), after, limit)
		return err
	}); err != nil {
		t.Fatalf("WaitingPartitions() = %v", err)
	}
	return out
}

func partitionsOf(waiting []store.WaitingPartition) []store.Partition {
	out := make([]store.Partition, len(waiting))
	for i, w := range waiting {
		out[i] = w.Partition
	}
	return out
}

// The partitions with work ready are listed in order, a page at a time. A
// partition whose work is claimed, or whose work is of another type, is not
// listed.
func TestWaitingPartitionsListsThePartitionsWithWorkReady(t *testing.T) {
	s := open(t)
	enqueueIn(t, s, "a", store.JobEmbed)
	enqueueIn(t, s, "b", store.JobEmbed)
	enqueueIn(t, s, "c", store.JobEmbed)
	enqueueIn(t, s, "d", store.JobExtract)

	c, err := s.Claimant(t.Context())
	if err != nil {
		t.Fatalf("Claimant() = %v", err)
	}
	defer c.Close(t.Context())
	if _, err := c.Claim(t.Context(), store.ClaimFilter{Partitions: []store.Partition{"b"}}, 1); err != nil {
		t.Fatalf("Claim() = %v", err)
	}

	embed := []store.JobType{store.JobEmbed}
	if got := partitionsOf(waitingPartitions(t, s, embed, 0, 10)); len(got) != 2 || got[0] != "a" || got[1] != "c" {
		t.Fatalf("WaitingPartitions() = %v, want a and c", got)
	}
	if got := partitionsOf(waitingPartitions(t, s, nil, 0, 10)); len(got) != 3 || got[2] != "d" {
		t.Fatalf("WaitingPartitions() of every type = %v, want a, c and d", got)
	}

	first := waitingPartitions(t, s, embed, 0, 1)
	if got := partitionsOf(first); len(got) != 1 || got[0] != "a" {
		t.Fatalf("the first page = %v, want a", got)
	}
	second := waitingPartitions(t, s, embed, first[0].Position, 1)
	if got := partitionsOf(second); len(got) != 1 || got[0] != "c" {
		t.Fatalf("the second page = %v, want c", got)
	}
	if got := waitingPartitions(t, s, embed, second[0].Position, 1); len(got) != 0 {
		t.Errorf("the page after the last = %v, want none", partitionsOf(got))
	}
}
