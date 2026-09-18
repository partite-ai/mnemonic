package mnemonic

import (
	"context"
	"time"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mnemonic/page"
	"github.com/partite-ai/mnemonic/store"
)

// A WorkID names one piece of work in the queue. Mnemonic assigns it.
type WorkID int64

// A FailedWork is one piece of work that mnemonic gave up on.
//
// Work is given up when it cannot succeed however many times it runs, such as
// content that a model refuses. It leaves the queue and is kept here with the
// reason, and nothing in mnemonic reads it: an application reads it to see what
// could not run, and puts it back in the queue or removes it for good.
type FailedWork struct {
	ID        WorkID
	Type      WorkType
	Partition Partition

	// Subject is the record the work was about, such as the chunk that
	// extraction was to read.
	Subject RecordRef

	// Attempts is how many times the work ran before it was given up, and
	// FailedAt is when that happened. Reason is what the failure said.
	Attempts int
	FailedAt time.Time
	Reason   string

	// CreatedAt is when the work was queued, and LastRetryAt is when it last
	// failed and went back to the queue before it was given up. LastRetryAt is
	// zero for work that was given up the first time it failed.
	CreatedAt   time.Time
	LastRetryAt time.Time
}

// A FailedWorkSort is what a list of failed work is ordered by.
type FailedWorkSort int

const (
	// FailedWorkByTime orders by when the work was given up. Ascending, the
	// zero order of a list, reads the oldest first, and Descending reads the
	// newest first.
	FailedWorkByTime FailedWorkSort = iota

	// FailedWorkByAttempts orders by how many times the work ran before it was
	// given up.
	FailedWorkByAttempts
)

// A FailedWorkSearch is what a list of failed work takes: where the page
// starts, how many pieces it holds, what they are ordered by, and what narrows
// them.
//
// The search of the parameters matches nothing. What an operator reads failed
// work by is its kind and its partition, and the reason a piece holds is the
// words of a model or of a provider rather than content to search.
type FailedWorkSearch struct {
	page.Parameters[FailedWorkSort]

	// Type narrows the list to one kind of work, and Partition to the work of
	// one partition. A list that sets both returns the work that answers both.
	Type      optional.Optional[WorkType]
	Partition optional.Optional[Partition]
}

// A PartitionSort is what a list of partitions is ordered by.
type PartitionSort int

// PartitionByKey orders a list of partitions by the key of each.
const PartitionByKey PartitionSort = iota

// A PartitionSearch is what a list of partitions takes: where the page starts,
// how many partitions it holds, and which way it reads. The search of the
// parameters matches nothing.
type PartitionSearch = page.Parameters[PartitionSort]

// FailedWork returns one page of the work that mnemonic gave up on, in the
// order the search asks for. The zero search reads the oldest first, and a
// search whose Order is [page.Descending] reads the newest first.
//
// The queue belongs to no partition, so this reads the work of every partition
// the store holds. [FailedWorkSearch] narrows it to one kind of work or to
// one partition.
func (e *Engine) FailedWork(ctx context.Context, s FailedWorkSearch) (page.Set[FailedWork], error) {
	var out page.Set[FailedWork]
	err := e.store.ReadSystem(ctx, func(ctx context.Context, tx store.SystemReadTx) error {
		held, err := tx.ListFailedJobs(ctx, s.toStore())
		if err != nil {
			return err
		}
		out.Cursor, out.Last = held.Cursor, held.Last
		out.Records = make([]FailedWork, len(held.Records))
		for i, f := range held.Records {
			out.Records[i] = FailedWork{
				ID:        WorkID(f.ID),
				Type:      WorkType(f.Type),
				Partition: Partition(f.Partition),
				Subject:   refOf(f.Subject),
				Attempts:  f.Attempts,
				FailedAt:  f.FailedAt,
				Reason:    f.Reason,

				CreatedAt:   f.CreatedAt,
				LastRetryAt: f.LastFailedAt,
			}
		}
		return nil
	})
	return out, translate(err)
}

// CountFailedWork returns how many pieces of failed work the search matches,
// over every page. It reads what narrows the search and nothing else.
func (e *Engine) CountFailedWork(ctx context.Context, s FailedWorkSearch) (int, error) {
	var out int
	err := e.store.ReadSystem(ctx, func(ctx context.Context, tx store.SystemReadTx) error {
		var err error
		out, err = tx.CountFailedJobs(ctx, s.toStore())
		return err
	})
	return out, translate(err)
}

// RequeueWork puts failed work back in the queue, with its attempts reset, and
// takes it out of the failed list.
//
// It is what an application calls once it has repaired whatever broke: a model
// that was refusing, a provider that was misconfigured. The work is claimed
// and run like any other.
//
// The failed list holds only work that nothing else brings back: no
// consolidation pass, and no extraction or merge that failed for a reason
// other than a refusal. [AbandonWork] gives the rule.
func (e *Engine) RequeueWork(ctx context.Context, ids []WorkID) error {
	if len(ids) == 0 {
		return nil
	}
	return translate(e.store.WriteSystem(ctx, func(ctx context.Context, tx store.SystemWriteTx) error {
		return tx.RequeueFailedJobs(ctx, idsOf[store.JobID](ids))
	}))
}

// DiscardWork removes failed work for good.
//
// The work is gone, and what it was to write is never written. An application
// that wants it done after all reaches it through the ordinary path: it
// ingests the content again.
func (e *Engine) DiscardWork(ctx context.Context, ids []WorkID) error {
	if len(ids) == 0 {
		return nil
	}
	return translate(e.store.WriteSystem(ctx, func(ctx context.Context, tx store.SystemWriteTx) error {
		return tx.DiscardFailedJobs(ctx, idsOf[store.JobID](ids))
	}))
}

// CreatePartition writes a partition, which is what an application does for a
// new tenant. A partition holds no scope until the application creates one, and
// [Engine.CreateScope] is what writes each one.
//
// It returns [ErrPartitionExists] when the store already holds that partition,
// and it writes nothing in that case. No other call creates a partition: an
// ingest, a written fact and a new scope each return [ErrNotFound] when the
// partition does not exist, so a mistake in a partition key never writes one.
func (e *Engine) CreatePartition(ctx context.Context, p Partition) error {
	return translate(e.store.Write(ctx, store.Partition(p), func(ctx context.Context, tx store.WriteTx) error {
		return tx.CreatePartition(ctx)
	}))
}

// Partitions returns one page of the partitions of the store.
//
// A partition holds the memory of one tenant, and [Engine.CreatePartition]
// writes one. The store holds the key of a partition and nothing else, so this
// is the list of tenants that the store holds memory for.
func (e *Engine) Partitions(ctx context.Context, s PartitionSearch) (page.Set[Partition], error) {
	var out page.Set[Partition]
	err := e.store.ReadSystem(ctx, func(ctx context.Context, tx store.SystemReadTx) error {
		held, err := tx.ListPartitions(ctx, parametersOf[store.PartitionSort](s))
		out = setOf(held, func(p store.Partition) Partition { return Partition(p) })
		return err
	})
	return out, translate(err)
}

// CountPartitions returns how many partitions the store holds.
func (e *Engine) CountPartitions(ctx context.Context) (int, error) {
	var out int
	err := e.store.ReadSystem(ctx, func(ctx context.Context, tx store.SystemReadTx) error {
		var err error
		out, err = tx.CountPartitions(ctx)
		return err
	})
	return out, translate(err)
}

// DeletePartition removes a partition and everything it holds: its scopes, its
// documents and the chunks they were cut into, its facts, its observations and
// the states it archived of them, its entities, and the work that its records
// were waiting for.
//
// This is how an application forgets a tenant. Nothing of that partition
// remains, and no other partition is touched.
//
// It returns [ErrNotFound] when the store holds no such partition. An
// application removes a partition that nothing writes to. An ingest that this
// removal passed fails, because mnemonic writes no partition record on its own.
func (e *Engine) DeletePartition(ctx context.Context, p Partition) error {
	return translate(e.store.WriteSystem(ctx, func(ctx context.Context, tx store.SystemWriteTx) error {
		return tx.DeletePartition(ctx, store.Partition(p))
	}))
}

// toStore turns a search into what the store reads.
func (s FailedWorkSearch) toStore() store.FailedJobSearch {
	return store.FailedJobSearch{
		Parameters: parametersOf[store.FailedJobSort](s.Parameters),
		Type:       optionalOf(s.Type, func(t WorkType) store.JobType { return store.JobType(t) }),
		Partition: optionalOf(s.Partition, func(p Partition) store.Partition {
			return store.Partition(p)
		}),
	}
}
