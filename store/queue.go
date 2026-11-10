package store

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mnemonic/page"
)

// Errors that the queue returns.
var (
	// ErrClaimLost reports work that finished after its claim was released.
	// The result is not written, and the job runs again.
	ErrClaimLost = errors.New("mnemonic: claim lost")

	// ErrJobClaimed reports a job that the queue holds at most one of, which a
	// claimant has already claimed. The job is not written.
	ErrJobClaimed = errors.New("mnemonic: job already claimed")
)

// A JobType is a virtual queue. Work of one type is claimed, run and completed
// without regard to work of another, so an application runs a pool for each
// type and gives each pool the size that its work needs.
const (
	// JobExtract reads one batch of chunks and writes the facts of each pass
	// that they fall in. Its subject is the first chunk of the batch, and its
	// payload names the rest and the scopes it covers.
	JobExtract JobType = "extract"

	// JobConsolidate runs a consolidation pass over one [ConsolidationGroup].
	// Its subject is the scope of the group, its payload names the scope tag
	// and the class, and its unique key holds the group, so the queue holds
	// one of them for a group at a time.
	JobConsolidate JobType = "consolidate"

	// JobEmbed writes the embedding of one record that holds none.
	JobEmbed JobType = "embed"

	// JobMergeFacts reads the facts of one boundary between two batches and
	// marks the ones that another fact replaces. Its subject is a chunk of
	// that boundary, and its payload names the conflicts it decides.
	JobMergeFacts JobType = "merge_facts"
)

type JobType string

// A JobID names one job.
type JobID int64

// A Job is one unit of work.
type Job struct {
	ID JobID

	// Partition is where the work belongs. A claim returns jobs of any
	// partition, and [Claimant.Done] writes the result to this one.
	Partition Partition

	Type JobType

	// Subject is what the work is about. Removing that subject removes the job
	// with it.
	Subject JobSubject

	// Payload holds what the work needs, such as the chunks that one
	// extraction call reads. Mnemonic reads it, and the store reads none of it.
	// Mnemonic writes the payload of the work it queues, and the store writes
	// the payload of the work that [ExtractionPlanner] packs.
	Payload []byte

	// Attempts counts the times this job was returned to the queue.
	// LastFailedAt is when the last of those happened, and it is zero until
	// the first one.
	Attempts     int
	LastFailedAt time.Time

	CreatedAt time.Time
}

// A JobSpec is work to queue.
type JobSpec struct {
	Type    JobType
	Subject JobSubject
	Payload []byte

	// Unique says the queue holds at most one of this work at a time. The
	// store writes the job only when the queue has none of this type, this
	// subject and this UniqueKey in this partition, and otherwise writes none.
	//
	// When the queue holds one already and no claimant holds it, its time to
	// run moves to the earlier of the two times. That is how the work that
	// finds material brings forward the work that reads it. When a claimant
	// holds it, nothing is written and [JobWriter.Enqueue] returns
	// [ErrJobClaimed].
	//
	// A job that does not set it collides with nothing, so the rule of this
	// queue stands: mnemonic does not queue one piece of work twice, and the
	// store keeps no rule that would stop it.
	Unique bool

	// UniqueKey divides the work of one subject into units the queue holds
	// one of each: a unique job is one job of this type, this subject and this
	// key in this partition. It has no effect unless Unique is set, and an
	// empty key names the one unit of a subject that has no other.
	//
	// A consolidation pass sets it, because the scope that is its subject
	// holds groups of facts that consolidate apart.
	UniqueKey string

	// RunAfter delays the job until a time. The zero value lets it be claimed
	// at once.
	RunAfter time.Time
}

// A JobSet names the jobs of one type whose subject is one of a set of records.
// Its zero value names none.
//
// Mnemonic keeps no job identity of the work it queues, so a caller that waits
// for that work states what the work is about and the store finds it.
type JobSet struct {
	Type     JobType
	Subjects []JobSubject
}

// A JobSubject is what one job is about. It is a record for the work that reads
// one, and a scope for a consolidation pass, so the identity is text: a record
// writes its number and a scope writes its own identity.
type JobSubject struct {
	Type RecordType
	ID   string
}

// RecordSubject returns a record as the subject of a job.
func RecordSubject(ref RecordRef) JobSubject {
	return JobSubject{Type: ref.Type, ID: strconv.FormatInt(ref.ID, 10)}
}

// ScopeSubject returns a scope as the subject of a job.
func ScopeSubject(id ScopeID) JobSubject {
	return JobSubject{Type: RecordScope, ID: string(id)}
}

// Record returns the record this subject names. It fails for a subject that
// names something else, such as the scope of a consolidation pass.
func (s JobSubject) Record() (RecordRef, error) {
	id, err := strconv.ParseInt(s.ID, 10, 64)
	if err != nil {
		return RecordRef{}, fmt.Errorf("the subject %q of a %s job is not a record", s.ID, s.Type)
	}
	return RecordRef{Type: s.Type, ID: id}, nil
}

// A ChunkJob is work written along with a chunk. Its subject is that chunk, so
// it has no subject.
type ChunkJob struct {
	Type    JobType
	Payload []byte
}

// A FailedJob is work that was abandoned. Nothing in mnemonic reads it. An
// application reads it to see what could not run.
type FailedJob struct {
	Job

	Reason   string
	FailedAt time.Time
}

// A JobReader reads what the queue holds for a partition.
type JobReader interface {
	// CountJobs returns how many jobs the set names that are still in the
	// queue, whenever each one is due to run.
	//
	// A job leaves the queue when it completes and when it is abandoned, so a
	// count of zero says the work is over either way. A consolidation reads it
	// to tell whether the passes it queued are done.
	CountJobs(ctx context.Context, s JobSet) (int, error)
}

// A JobWriter queues work. It writes inside the caller's transaction, so the
// work and the records that need it commit together.
type JobWriter interface {
	// Enqueue adds jobs to the queue of this partition.
	//
	// It writes what it is given. Mnemonic does not queue one piece of work
	// twice, and the store keeps no rule that would stop it.
	Enqueue(ctx context.Context, specs []JobSpec) error
}

// A FailedJobSort is what a list of abandoned jobs is ordered by.
type FailedJobSort int

const (
	// FailedJobByTime orders by when the job was abandoned. Ascending, the zero
	// order of a list, reads the oldest first, and Descending reads the newest
	// first.
	FailedJobByTime FailedJobSort = iota

	// FailedJobByAttempts orders by how many times the work ran before it was
	// given up.
	FailedJobByAttempts
)

// A FailedJobSearch is what a list of abandoned jobs takes: where the page
// starts, how many jobs it holds, what they are ordered by, and what narrows
// them.
//
// The search of the parameters matches nothing. What an operator reads a
// failed job by is its kind and its partition, and the reason a job holds is
// the words of a model or of a provider rather than content to search.
type FailedJobSearch struct {
	page.Parameters[FailedJobSort]

	// Type narrows the list to one kind of work, and Partition to the work of
	// one partition. Each is a filter of its own, and a list that sets both
	// returns the jobs that answer both.
	Type      optional.Optional[JobType]
	Partition optional.Optional[Partition]
}

// A ClaimFilter narrows what a claim takes. Its zero value accepts any job.
//
// It states what a node is willing to run, so an application that keeps its
// background work on one machine gives that machine a filter and gives every
// other machine none.
type ClaimFilter struct {
	// Types are the job types to take. An empty Types takes every type.
	Types []JobType

	// Partitions are the partitions to take work from. An empty Partitions
	// takes work from every partition.
	Partitions []Partition
}

// A WaitingPartition is a partition that has a job ready to be claimed.
type WaitingPartition struct {
	Partition Partition

	// Position orders the partitions. A partition has one position for as
	// long as it exists.
	Position int64
}

// A Claimant owns a set of claims.
//
// A store releases the claims of a claimant that closes. How it frees the
// claims of a claimant whose process died is up to the store, and each store
// documents what the application must do to recover them.
//
// An application opens as many claimants as it wants, and keeps each one for as
// long as its work runs. Every method is safe to call from several
// goroutines.
type Claimant interface {
	// Claim takes up to n jobs matching the filter, oldest first, among those
	// due to run and not already claimed. It returns fewer than n when less is
	// available, and an empty slice when nothing is.
	//
	// It takes them in one transaction, so a failed claim takes nothing.
	//
	// It returns [ErrClaimLost] when the store has forgotten this claimant. The
	// claimant takes no more work, so the application closes it and opens
	// another.
	//
	// The jobs it returns may run on as many goroutines as the application
	// chooses, and each completes independently.
	Claim(ctx context.Context, f ClaimFilter, n int) ([]Job, error)

	// Done writes the result of one job and takes the job out of the queue.
	// The two commit together, so a job that is still in the queue is a job
	// whose result was never written.
	//
	// write runs against the partition of the job. It returns [ErrClaimLost],
	// and writes nothing, when this claimant no longer holds the job.
	Done(ctx context.Context, j Job, write func(context.Context, WriteTx) error) error

	// Retry returns a job to the queue, counts an attempt against it, and
	// records why it failed. No claimant takes it again before notBefore, and
	// a zero notBefore lets it be claimed at once.
	//
	// Use this for a fault in the system that ran the work: a timeout, a rate
	// limit, or a connection that closed.
	Retry(ctx context.Context, j Job, reason string, notBefore time.Time) error

	// Release returns a job that did not run to the queue. The job keeps its
	// attempts, its last failure and its time to run, because no run happened,
	// so the next claim takes it as it was.
	//
	// It returns [ErrClaimLost], and changes nothing, when this claimant no
	// longer holds the job.
	Release(ctx context.Context, j Job) error

	// Abandon takes a job out of the queue and keeps it, with the reason, for
	// [Queue.Failed] to return.
	//
	// Use this for work that cannot succeed however many times it runs, such
	// as content that a model refuses. The key of the job is free afterwards,
	// so an application that repairs the fault can queue the work again
	// through the ordinary path.
	Abandon(ctx context.Context, j Job, reason string) error

	// FencedStore returns a store whose write transactions commit only while
	// this claimant still holds its claims. A write that reaches its commit
	// after the claimant lost them writes nothing and returns an error. Reads
	// are unaffected. A store that never revokes a claim returns itself.
	//
	// The work of a job writes through it. Work can commit many times before
	// [Claimant.Done] takes its job out of the queue, and each of those commits
	// holds only while the claim does, so work that a newer claimant has taken
	// over cannot write behind it.
	FencedStore() Store

	// Close releases every claim this claimant still holds.
	Close(ctx context.Context) error
}
