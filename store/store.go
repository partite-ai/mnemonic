// Package store is the storage extension point of mnemonic.
//
// A provider implements [Store]. The types here are the rows a provider keeps,
// and they stay separate from the records that package mnemonic returns to a
// caller. The two serve different purposes and change for different reasons,
// so neither one constrains the other.
//
// PostgreSQL and SQLite are the two databases the interface is shaped for. An
// application that uses a provider somebody else wrote needs nothing from this
// package.
package store

import (
	"context"
	"errors"

	"github.com/partite-ai/mnemonic/page"
)

// Errors a store returns.
var (
	// ErrNotFound reports that no record has the identity asked for.
	ErrNotFound = errors.New("mnemonic: not found")

	// ErrDuplicateExternalID reports an ingest whose external identity another
	// document in the partition already holds. Documents never change, so a
	// second ingest under one key has no meaning and mnemonic refuses it.
	ErrDuplicateExternalID = errors.New("mnemonic: external id already in use")

	// ErrPartitionExists reports a create of a partition that the store already
	// holds. Nothing is written.
	ErrPartitionExists = errors.New("mnemonic: partition already exists")

	// ErrDuplicateScopeKey reports a scope whose tag another scope of the
	// partition already applies. Two scopes that applied one tag would make the
	// scope of a record ambiguous. A sliced scope claims its key with no value,
	// so a partition holds one sliced scope for each key, and two unsliced
	// scopes share a key when their values differ.
	ErrDuplicateScopeKey = errors.New("mnemonic: scope key already in use")

	// ErrObservationChanged reports a write built from a state of an
	// observation that a later write changed. The call that returns it writes
	// nothing.
	ErrObservationChanged = errors.New("mnemonic: observation changed")

	// ErrScopeDisabled reports work asked of a scope that is not enabled. The
	// call that returns it writes nothing.
	ErrScopeDisabled = errors.New("mnemonic: scope is not enabled")
)

// A Store holds the records of mnemonic. It is the extension point that keeps
// all the state, and PostgreSQL and SQLite are the two databases the interface
// is shaped for.
//
// Records are read and written through a transaction on one partition. No
// operation crosses a partition boundary, so the partition belongs to the
// transaction and no method below takes one.
//
// The interface is logical: a method states which records mnemonic needs and
// not how to fetch them, so a provider is free to use a join, a view or a
// recursive query as its database prefers.
//
// Mnemonic calls a store from several goroutines at once.
type Store interface {

	// Claimant opens an owner of claims. A claimant outlives any one
	// transaction, because a store follows its life to know when to free the
	// jobs it holds, so it is opened here rather than inside a transaction.
	Claimant(ctx context.Context) (Claimant, error)

	// ReadSystem runs fn in a transaction that reads the records which sit
	// beside the partitions, and WriteSystem in one that writes them. The
	// queue, the jobs that were abandoned and the partitions themselves belong
	// to no partition, so no partition is named here.
	ReadSystem(ctx context.Context, fn func(ctx context.Context, tx SystemReadTx) error) error
	WriteSystem(ctx context.Context, fn func(ctx context.Context, tx SystemWriteTx) error) error

	// Read runs fn in a transaction that reads. The transaction ends when fn
	// returns, and the error of fn passes through.
	Read(ctx context.Context, p Partition, fn func(ctx context.Context, tx ReadTx) error) error

	// Write runs fn in a transaction that reads and writes. The store commits
	// when fn returns nil, and it rolls back when fn returns an error or when
	// the context ends.
	//
	// A store need support only one write transaction at a time, which is all
	// SQLite allows. Mnemonic therefore keeps writes short: it embeds text,
	// calls a model, and decides what to write before opening one. fn must not
	// call Read or Write, and must make no call that leaves the process.
	Write(ctx context.Context, p Partition, fn func(ctx context.Context, tx WriteTx) error) error
}

// A ReadTx reads the records of one partition.
type ReadTx interface {
	PartitionReader
	ScopeReader
	DocumentReader
	FactReader
	ObservationReader
	EntityReader
	RecallReader
	EmbeddingReader
	JobReader
	RunReader
}

// A WriteTx reads and writes the records of one partition. Every write it
// carries commits together, or none of them does.
type WriteTx interface {
	ReadTx

	PartitionWriter
	ScopeWriter
	DocumentWriter
	FactWriter
	ConsolidationWriter
	ObservationWriter
	EntityWriter
	EmbeddingWriter
	JobWriter
	ExtractionWriter
	RunWriter
}

// A SystemReadTx reads the records that sit beside the partitions: the jobs
// that were abandoned, and the partitions themselves.
//
// A partition holds the memory of one tenant. What this reads is the work that
// mnemonic has still to do and the list of tenants it does it for, neither of
// which belongs inside a tenant.
type SystemReadTx interface {
	ScheduleReader

	// ListFailedJobs returns one page of the jobs that were abandoned.
	//
	// A store orders them by something unique, so one cursor names one job and
	// a page neither repeats a job nor passes one over.
	ListFailedJobs(ctx context.Context, s FailedJobSearch) (page.Set[FailedJob], error)

	// CountFailedJobs returns how many abandoned jobs the search matches, over
	// every page. It reads what narrows the search and nothing else.
	CountFailedJobs(ctx context.Context, s FailedJobSearch) (int, error)

	// ListPartitions returns one page of the partitions the store holds.
	ListPartitions(ctx context.Context, s PartitionSearch) (page.Set[Partition], error)

	// CountPartitions returns how many partitions the store holds.
	CountPartitions(ctx context.Context) (int, error)

	// RecordsWithoutEmbedding returns up to limit records of one kind, of every
	// partition, that hold no embedding in the format given, each with its
	// partition and its text.
	//
	// It returns the records whose identity is above after, in the order of
	// their identity, so a caller that passes back the last identity it read
	// reads each such record one time.
	//
	// A chunk is returned where the document it came from asks for an
	// embedding, which [Document.Indexing] states, and a chunk of a document
	// that asks for none is passed over. Every fact and every observation takes
	// an embedding, so every one of them that lacks the format is returned,
	// including one written while the store had no embedder at all.
	RecordsWithoutEmbedding(ctx context.Context, kind RecordType, f EmbeddingFormat, after int64, limit int) ([]RecordText, error)
}

// A SystemWriteTx reads and writes those records. Every write it carries
// commits together, or none of them does.
type SystemWriteTx interface {
	SystemReadTx
	ScheduleWriter
	ExtractionPlanner
	ConsolidationPlanner

	// RequeueFailedJobs puts abandoned jobs back in the queue, with their
	// attempts reset.
	//
	// A job goes back with the identity it had. It fails, and writes nothing,
	// when one of the jobs is [JobSpec.Unique] and the queue holds that work
	// again already.
	RequeueFailedJobs(ctx context.Context, ids []JobID) error

	// DiscardFailedJobs removes abandoned jobs for good.
	DiscardFailedJobs(ctx context.Context, ids []JobID) error

	// DeletePartition removes a partition and every record it holds: its
	// scopes, its documents and the chunks of them, its facts, its
	// observations, its entities, and the work that its records were waiting
	// for. It returns [ErrNotFound] when the store holds no such partition.
	//
	// An application removes a partition that nothing writes to. A write that
	// this removal passed fails, because mnemonic writes no partition record
	// on its own.
	DeletePartition(ctx context.Context, p Partition) error

	// CleanupEmbeddings removes every embedding of every partition whose
	// format is not one of those given, with the vectors behind them.
	//
	// It is what an application calls after it moves to a new embedding format
	// and the records hold both: the old vectors answer nothing once no
	// embedder produces that format, and they cost storage until this removes
	// them.
	CleanupEmbeddings(ctx context.Context, keep []EmbeddingFormat) error

	// In returns a writer over one partition, inside this transaction. What it
	// writes commits with what this transaction writes, or neither does, which
	// is how a record that sits beside the partitions and the records of one
	// partition are written together.
	//
	// The partition is created when it is new, in the way that a write of that
	// partition creates it. A caller that names several partitions calls this
	// for each of them, and every writer it holds belongs to the one
	// transaction.
	In(p Partition) WriteTx
}
