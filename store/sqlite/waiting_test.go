package sqlite

import (
	"context"
	"testing"

	"github.com/partite-ai/mnemonic"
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

func waitingPartitions(t *testing.T, e *mnemonic.Engine, types []mnemonic.WorkType, after int64, limit int) []mnemonic.WaitingPartition {
	t.Helper()
	got, err := e.WaitingPartitions(t.Context(), types, after, limit)
	if err != nil {
		t.Fatalf("WaitingPartitions() = %v", err)
	}
	return got
}

func partitionsOf(waiting []mnemonic.WaitingPartition) []mnemonic.Partition {
	out := make([]mnemonic.Partition, len(waiting))
	for i, w := range waiting {
		out[i] = w.Partition
	}
	return out
}

// The partitions with work ready are listed in order, a page at a time. A
// partition whose work is claimed, or whose work is of a kind the engine
// cannot run, is not listed.
func TestWaitingPartitionsListsThePartitionsWithWorkReady(t *testing.T) {
	s := open(t)
	e := newEngine(t, s, mnemonic.WithEmbedder(namedEmbedder{"first", 3}))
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

	all := waitingPartitions(t, e, nil, 0, 10)
	if got := partitionsOf(all); len(got) != 2 || got[0] != "a" || got[1] != "c" {
		t.Fatalf("WaitingPartitions() = %v, want a and c", got)
	}

	first := waitingPartitions(t, e, nil, 0, 1)
	if got := partitionsOf(first); len(got) != 1 || got[0] != "a" {
		t.Fatalf("the first page = %v, want a", got)
	}
	second := waitingPartitions(t, e, nil, first[0].Position, 1)
	if got := partitionsOf(second); len(got) != 1 || got[0] != "c" {
		t.Fatalf("the second page = %v, want c", got)
	}
	if got := waitingPartitions(t, e, nil, second[0].Position, 1); len(got) != 0 {
		t.Errorf("the page after the last = %v, want none", partitionsOf(got))
	}

	if got := waitingPartitions(t, e, []mnemonic.WorkType{mnemonic.WorkTypeExtract}, 0, 10); len(got) != 0 {
		t.Errorf("waiting extraction = %v, want none from an engine that cannot extract", partitionsOf(got))
	}
}
