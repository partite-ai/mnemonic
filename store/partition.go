package store

import (
	"context"

	"github.com/partite-ai/mnemonic/page"
)

// A Partition is a hard logical boundary in a store, and the unit of
// multi-tenancy. No operation crosses one. The application creates a partition
// before it ingests into that partition, and mnemonic creates none on its own.
type Partition string

// A PartitionReader reads the partition of a transaction.
type PartitionReader interface {
	// PartitionExists reports whether the store holds the partition of this
	// transaction. It creates nothing.
	//
	// A write into a partition the store does not hold fails, so mnemonic reads
	// this where a write would otherwise report the state of an empty partition
	// rather than a partition that is absent.
	PartitionExists(ctx context.Context) (bool, error)
}

// A PartitionWriter creates partitions.
type PartitionWriter interface {
	// CreatePartition writes the partition of this transaction. It writes no
	// scope: a new partition holds none, and the application declares each one
	// it wants.
	//
	// It returns [ErrPartitionExists] when the store already holds that
	// partition, and it writes nothing in that case. No other call creates a
	// partition, so a mistake in a partition key never writes one.
	CreatePartition(ctx context.Context) error
}

// A PartitionSort is what a list of partitions is ordered by.
type PartitionSort int

// PartitionByKey orders a list of partitions by the key of each, which is what
// a store holds of a partition.
const PartitionByKey PartitionSort = iota

// A PartitionSearch is what a list of partitions takes: where the page starts,
// how many partitions it holds, and which way it reads.
//
// The search of the parameters matches nothing. A partition holds its key and
// nothing else, and a key is what an application named it.
type PartitionSearch = page.Parameters[PartitionSort]
