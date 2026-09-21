package store

import "context"

// An ExtractionConflict says that one fact may be a second version of a claim
// that a call over another chunk wrote.
//
// A batch reads the chunks before it as background, so a claim that runs
// across the cut is written by the batch that completes it and by the batch
// that read the earlier chunk. The fact names the chunk it drew on, the merge
// reads both sides, and it keeps the fuller one.
//
// The scope comes from the fact, so a call that covers several scopes writes a
// row for each of them and each is decided among its own.
type ExtractionConflict struct {
	Fact  FactID
	Chunk ChunkID
}

// An ExtractionWriter takes rows out of the set of chunks that wait for
// extraction, and writes the set of conflicts that extraction records.
// [DocumentWriter.PutChunks] and [ScopeWriter.BackfillScope] put rows in the
// pending set, and [ExtractionPlanner] packs both sets into work.
type ExtractionWriter interface {
	// RemovePending removes the row of each chunk given for each scope given.
	// Extraction removes the rows of the batch it read in the commit of the
	// facts it wrote, and the rows of a batch that a model refused.
	RemovePending(ctx context.Context, chunks []ChunkID, scopes []ScopeID) error

	// WriteConflicts records that each fact may be a second version of a claim
	// that a call over another chunk wrote.
	WriteConflicts(ctx context.Context, c []ExtractionConflict) error

	// RemoveConflicts removes rows from the conflict set. A merge removes the
	// rows it decided with the marks it wrote.
	RemoveConflicts(ctx context.Context, c []ExtractionConflict) error
}

// An ExtractionPlan is the budget of one batch that
// [ExtractionPlanner.PlanExtraction] packs. A batch is closed when it holds
// Chunks chunks, or when its chunks cost Tokens tokens or more.
type ExtractionPlan struct {
	Chunks int
	Tokens int
}

// An ExtractionPlanner packs the work that waits for extraction into jobs,
// across every partition.
//
// Packing reads a set and writes a job for each part of it, so a store packs
// in its own queries. The rules below are the rules of every store, so two
// stores pack one set into the same jobs.
//
// One run packs the whole set: the store does the packing in its own
// statements, so a run is bounded by what is waiting and not by a cap. One
// process packs at a time, and every process runs the jobs it writes. A row is
// held against the job that reads it until the job is gone. Completing the job removes the row, and a job that is
// abandoned or whose subject is removed returns it to the set.
type ExtractionPlanner interface {
	// PlanExtraction packs the rows of the pending set that no job holds into
	// batches, writes the job that reads each batch, and holds the rows of each
	// batch against its job. It returns how many jobs it wrote.
	//
	// It reads the rows of the scopes that are enabled, in the order a batch
	// reads them: by partition, by conversation, by the sequence of the
	// document, by document, by the place of the chunk in its document, and by
	// scope.
	//
	// Scopes of one partition that hold the same extraction instructions and
	// the same labels share a call. The rows of one chunk for the scopes of one
	// call are one entry of a batch. A run is the entries of one partition, of
	// one conversation or of one document that belongs to no conversation, and
	// of one set of scopes, in the order they were read.
	//
	// A batch is a stretch of a run in which each chunk follows the chunk
	// before it with nothing between. A chunk follows when it is the next
	// chunk of the same document, or the first chunk of the document straight
	// after in the conversation where the chunk before is the last chunk of its
	// document. A chunk that does not follow opens a new batch, and so does a
	// chunk that comes after a batch that holds [ExtractionPlan.Chunks] chunks
	// or whose chunks cost [ExtractionPlan.Tokens] tokens or more. One run
	// packs every row of the set, so nothing waits for a later run.
	//
	// The job of a batch is a [JobExtract] job that runs at once, and its
	// subject is the first chunk of the batch. Its payload is the JSON object
	// {"chunks": [...], "scopes": [...]}: the ids of the chunks in the order
	// they were said, and the ids of the scopes in ascending order.
	PlanExtraction(ctx context.Context, p ExtractionPlan, scopes []Scope) (int, error)

	// PlanMerges packs the conflicts that are ready to decide into merge
	// calls, writes the job that makes each call, and holds the conflicts of
	// each call against its job, as PlanExtraction holds the rows of a batch.
	// It returns how many jobs it wrote.
	//
	// A conflict is ready when no job holds it, the scope of its fact is
	// enabled, and its chunk has been read for that scope. The conflicts are
	// read by partition, by the scope of the fact, by the conversation of the
	// chunk, by the sequence of its document, by document, by the place of the
	// chunk, and by fact.
	//
	// One call holds the conflicts of one partition, one scope and one
	// conversation, and the conflicts of the documents that belong to no
	// conversation share a call. One run packs every conflict that is ready.
	//
	// The job of a call is a [JobMergeFacts] job that runs at once, and its
	// subject is the chunk of its first conflict. Its payload is the JSON
	// object {"scope": id, "conflicts": [{"fact": id, "chunk": id}, ...]}, with
	// the conflicts in the order they were read.
	PlanMerges(ctx context.Context, scopes []Scope) (int, error)
}
