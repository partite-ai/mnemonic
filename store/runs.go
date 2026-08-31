package store

import (
	"context"
	"time"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mnemonic/page"
)

// A ConsolidationRun is what one pass over one consolidation group did, and
// what it cost.
//
// A pass writes one when it ends, whether it finished or stopped, so a record
// of a pass that stopped says what it did before it stopped and why. Nothing
// in mnemonic reads them: an application reads them to see what its memory
// costs in calls, in tokens and in time.
type ConsolidationRun struct {
	ID RunID

	// Scope, Tag and Class name the group the pass read.
	Scope ScopeID
	Tag   Tag
	Class Class

	Started  time.Time
	Finished time.Time

	// Error is what stopped the pass, and it is empty for a pass that
	// finished.
	Error string

	ConsolidationCounts
}

// ConsolidationCounts are the numbers of one pass.
type ConsolidationCounts struct {
	// Facts is how many facts left the pending set, Refused how many of those
	// a model would not take, and Unassigned how many the pass could not
	// place.
	Facts      int
	Refused    int
	Unassigned int
	Duplicates int
	Restored   int
	Failed     int

	// Rebuilt is how many observations the pass wrote again because they lost
	// a fact, Archived how many it took away, and Stale how many it could not
	// write again.
	Rebuilt  int
	Archived int
	Stale    int

	// What the pass wrote.
	Created int
	Updated int
	Deleted int
	Merged  int
	Split   int

	// What the pass ran to write it.
	Batches     int
	Calls       int
	Waves       int
	OpenBatches int
	OpenFacts   int
	Oversized   int

	// Where the time went.
	WaveTime    time.Duration
	OpenTime    time.Duration
	ContendTime time.Duration
	SplitTime   time.Duration
	EmbedTime   time.Duration

	// What the calls cost.
	Input  int
	Cached int
	Output int
	Tokens int
}

// An ExtractionRun is what one unit of extraction work did, and what it cost.
//
// The unit is one batch of chunks, or one merge over the conflicts of a
// boundary. A run is written when the work ends, whether it wrote facts or
// stopped.
type ExtractionRun struct {
	ID   RunID
	Kind RunKind

	Started  time.Time
	Finished time.Time
	Error    string

	ExtractionCounts
}

// A RunKind says which unit of extraction work a run is about.
type RunKind string

const (
	// RunBatch is one call over a run of chunks, with the chunks before it as
	// background.
	RunBatch RunKind = "batch"

	// RunMerge is one call over the conflicts of a boundary between two
	// batches.
	RunMerge RunKind = "merge"
)

// ExtractionCounts are the numbers of one unit of extraction work.
type ExtractionCounts struct {
	// Scopes is how many scopes the work wrote for, Chunks how many chunks a
	// batch read, and Background how many chunks before them it read with
	// those.
	Scopes     int
	Chunks     int
	Background int

	// Facts is how many facts the work found and Rows how many fact rows it
	// wrote, which is one for each pass of each fact. Conflicts is how many
	// claims it recorded as possible second versions, and Merged how many
	// facts a merge marked.
	Facts     int
	Rows      int
	Conflicts int
	Merged    int

	// Calls is how many calls the work made.
	Calls int

	// What the calls cost.
	Input  int
	Cached int
	Output int
}

// A RunID names one recorded run. Mnemonic assigns it.
type RunID int64

// A RunSort is what a list of runs is ordered by.
type RunSort int

// RunByTime orders runs by when each one started, which is what a list of them
// reads by. Ascending, the zero order of a list, reads the oldest first, and
// Descending reads the newest first.
const RunByTime RunSort = iota

// A RunSearch is what a list of runs takes: where the page starts, how many
// runs it holds, what they are ordered by, and what narrows them.
//
// The search of the parameters matches nothing. A run holds numbers, and what
// an application reads them by is the scope, the kind and the stretch of time.
type RunSearch struct {
	page.Parameters[RunSort]

	// Scope narrows a list of consolidation runs to the passes of one scope,
	// and Kind narrows a list of extraction runs to one unit of work. Window
	// narrows either to the runs that started inside it.
	Scope  optional.Optional[ScopeID]
	Kind   optional.Optional[RunKind]
	Window TimeWindow
}

// A RunReader reads what the work of a partition did and what it cost.
type RunReader interface {
	// ConsolidationRuns returns one page of the passes of this partition.
	ConsolidationRuns(ctx context.Context, s RunSearch) (page.Set[ConsolidationRun], error)

	// CountConsolidationRuns returns how many passes the search matches, over
	// every page.
	CountConsolidationRuns(ctx context.Context, s RunSearch) (int, error)

	// ExtractionRuns returns one page of the units of extraction work of this
	// partition.
	ExtractionRuns(ctx context.Context, s RunSearch) (page.Set[ExtractionRun], error)

	// CountExtractionRuns returns how many units the search matches, over
	// every page.
	CountExtractionRuns(ctx context.Context, s RunSearch) (int, error)
}

// A RunWriter records what the work of a partition did.
type RunWriter interface {
	// RecordConsolidation writes what one pass did, and keeps the newest runs
	// of that group: a store holds a fixed number of them for each group, and
	// a write removes the oldest above that number.
	RecordConsolidation(ctx context.Context, r ConsolidationRun) error

	// RecordExtraction writes what one unit of extraction work did, and keeps
	// the newest runs of the partition in the same way.
	RecordExtraction(ctx context.Context, r ExtractionRun) error
}
