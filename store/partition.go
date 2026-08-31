package store

import (
	"context"

	"github.com/partite-ai/mnemonic/page"
)

// A Partition is a hard logical boundary in a store, and the unit of
// multi-tenancy. No operation crosses one. Mnemonic creates a partition when it
// first ingests into it, so an application declares none in advance.
type Partition string

// A PartitionWriter creates partitions.
type PartitionWriter interface {
	// EnsurePartition creates the partition of this transaction and its global
	// scope if they are absent, and does nothing if they are present. Mnemonic
	// calls it on the ingest path. A read never calls it, so a mistaken query
	// can never create a partition.
	EnsurePartition(ctx context.Context) error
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
