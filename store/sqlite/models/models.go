// Package models holds the rows of the SQLite store and the queries that read
// and write them.
//
// A column that can hold no value takes an [optional.Optional], which reads a
// null as unset and writes an unset value as null.
//
// A column that holds a time takes a [time.Time]. The store keeps it as text
// and compares it as text, so every time it is given is in UTC. A column that
// holds a duration takes a count of nanoseconds, and its name ends in Ns.
package models

import (
	"context"
	"fmt"
	"iter"
	"strconv"
	"strings"
	"time"

	"github.com/partite-ai/modelg"
	"github.com/partite-ai/optional"

	"github.com/partite-ai/mnemonic/store"
)

//go:generate go tool modelg

// A Document is a row of the documents table.
type Document struct {
	ID           int64 `modelg:"pk,computed"`
	PartitionID  int64
	ExternalID   optional.Optional[string]
	Format       int64
	Indexing     int64
	MediaType    string
	SaidAt       time.Time
	IngestedAt   time.Time
	Conversation string
	Sequence     int64
	SpeakerName  optional.Optional[string]
	SpeakerRole  optional.Optional[string]
}

// A TaggedDocument is a row of the documents table with the tags of that
// document, which a read gathers into one JSON array on the row.
type TaggedDocument struct {
	Document `modelg:"flatten"`

	Tags []store.Tag `modelg:"converter:json"`
}

// A Chunk is a row of the chunks table.
//
// Partition and Conversation repeat what the document of the chunk holds. The
// full-text index reads them from here, so a search narrows to a partition or
// a conversation through the index rather than through a join.
type Chunk struct {
	ID           int64 `modelg:"pk,computed"`
	DocumentID   int64
	Idx          int64
	Text         string
	Indexed      int64
	Partition    string
	Conversation string
	Tokens       int64
}

// A Job is a row of the jobs table.
type Job struct {
	ID               int64 `modelg:"pk,computed"`
	PartitionID      int64
	Type             string
	SubjectType      string
	SubjectID        int64
	Payload          []byte
	Attempts         int64
	LastFailedAt     optional.Optional[time.Time]
	LastFailedReason optional.Optional[string]
	RunAfter         time.Time
	ClaimedBy        optional.Optional[int64]
	CreatedAt        time.Time

	// UniqueKey holds the key of work the queue holds at most one of, and
	// nothing for every other job.
	UniqueKey optional.Optional[string]
}

// A Fact is a row of the facts table.
type Fact struct {
	ID             int64 `modelg:"pk,computed"`
	PartitionID    int64
	ScopeID        optional.Optional[int64]
	ChunkID        optional.Optional[int64]
	Text           string
	Class          string
	Origin         string
	ObservedAt     time.Time
	PeriodStart    optional.Optional[time.Time]
	PeriodEnd      optional.Optional[time.Time]
	ConsolidatedAt optional.Optional[time.Time]
	RefusedReason  optional.Optional[string]
	Tokens         int64

	// State is what recall does with the fact. MergedInto names the fact that
	// replaces a merged one, and MergedReason is why. Both are null for a fact
	// that nothing replaced.
	State        string
	MergedInto   optional.Optional[int64]
	MergedReason optional.Optional[string]

	// ScopeTagKey and ScopeTagValue are the scope tag of the fact, written
	// with it. They stay when the scope is removed.
	ScopeTagKey   string
	ScopeTagValue string
}

// An Observation is a row of the observations table. Times are nanoseconds
// from the epoch.
//
// The scope tag is a pair of columns, because an observation carries that tag
// and no other. Removals counts the removals that took a fact from under the
// observation since it was last rebuilt, and an observation whose count is
// above zero needs its text written again.
type Observation struct {
	ID            int64 `modelg:"pk,computed"`
	PartitionID   int64
	ScopeID       optional.Optional[int64]
	Text          string
	Class         string
	ScopeTagKey   string
	ScopeTagValue string
	PeriodStart   optional.Optional[time.Time]
	PeriodEnd     optional.Optional[time.Time]
	Tokens        int64
	Removals      int64
	UpdatedAt     time.Time

	// Topic is the one thing the observation is about. It is written when the
	// observation is created and nothing writes it again.
	Topic string
}

// A SubjectVector is the vector of one record in one format.
type SubjectVector struct {
	SubjectID int64
	Embedding []byte
}

// An ObservationTimeline is one event under an observation, with the time of
// the fact that states it.
type ObservationTimeline struct {
	ObservationID int64
	FactID        int64
	Text          string
	Tokens        int64
	ObservedAt    time.Time
}

// An ObservationSaidAt is the day the newest content under one observation was
// said. An observation with no dated fact under it has no row.
type ObservationSaidAt struct {
	ObservationID int64
	SaidAt        time.Time
}

// An ObservationFact is a row of the observation_facts table.
type ObservationFact struct {
	ObservationID int64
	FactID        int64
}

// An ArchivedObservation is a row of the observation archive. It names its
// observation and its facts by identity and holds no foreign key, so a row
// whose observation is gone still reads correctly. Facts is a JSON array of
// fact identities.
type ArchivedObservation struct {
	ObservationID int64
	Text          string
	Facts         string
	PeriodStart   optional.Optional[time.Time]
	PeriodEnd     optional.Optional[time.Time]
	ArchivedAt    time.Time
}

type observationQueries interface {
	InsertObservation(ctx context.Context, params *ObservationCreateParams) (*Observation, error)
	SelectObservations(ctx context.Context, partitionID int64, observationIDs modelg.InValues) ([]*Observation, error)
	SelectDirtyObservations(ctx context.Context, scopeID int64, class, key, value string, limit int64) ([]*Observation, error)
	InsertObservationFacts(ctx context.Context, observationID int64, facts string) error
	DeleteObservationFacts(ctx context.Context, observationID int64, factIDs modelg.InValues) error
	SelectObservationFacts(ctx context.Context, observationIDs modelg.InValues) ([]*ObservationFact, error)
	SelectObservationSaidAt(ctx context.Context, observationIDs modelg.InValues) ([]*ObservationSaidAt, error)
	WriteObservationText(ctx context.Context, text string, periodStart, periodEnd optional.Optional[time.Time], tokens int64, updatedAt time.Time, observationID int64) error
	MarkObservationRebuilt(ctx context.Context, partitionID, observationID, removals int64) (*Observation, error)
	CountSelectedObservations(ctx context.Context, going ObservationSelection) (int64, error)
	MarkObservationsDirty(ctx context.Context, going FactSelection) error
	ArchiveObservations(ctx context.Context, archivedAt time.Time, going ObservationSelection) error
	TrimObservationArchive(ctx context.Context, going ObservationSelection, cap int64) error
	DeleteObservations(ctx context.Context, going ObservationSelection) error
	SelectObservationTimelines(ctx context.Context, observationIDs modelg.InValues, state string) ([]*ObservationTimeline, error)
	SelectObservationsOfFacts(ctx context.Context, partitionID int64, factIDs modelg.InValues) ([]*ObservationFact, error)
	ListObservations(ctx context.Context, sort ObservationSort, order Order, partitionID int64,
		cursor, class, tagKey, tagValue optional.Optional[string], factID optional.Optional[int64],
		search optional.Optional[string], limit optional.Optional[int64],
	) (PagedRowSet[Observation, string], error)
	CountObservations(ctx context.Context, partitionID int64,
		class, tagKey, tagValue optional.Optional[string], factID optional.Optional[int64],
		search optional.Optional[string]) (int64, error)
	CountPartitionObservations(ctx context.Context, partitionID int64) (int64, error)
	DeletePartitionObservations(ctx context.Context, partitionID int64) error
	SelectObservationArchive(ctx context.Context, partitionID, observationID, limit int64) ([]*ArchivedObservation, error)
}

// A MemorySearch is a row of the index over the records that hold a claim.
// Either FactID or ObservationID holds an identity, and the other holds
// nothing.
//
// The two kinds share one index because BM25 reads the statistics of the index
// it runs over. One index gives one set of them, so the score of a fact and the
// score of an observation compare and a search returns one order.
type MemorySearch struct {
	ID            int64 `modelg:"pk,computed"`
	FactID        optional.Optional[int64]
	ObservationID optional.Optional[int64]
	Kind          string
	Partition     int64
	Class         string
	Body          string
}

// A ScoredID is one record that an arm found, with the number that arm put it
// in order by: a score that rises, such as the one a search over words gives,
// or a distance that falls, such as the one a search over vectors measures.
//
// Two searches of one arm return numbers of one measure, so mnemonic merges
// what they found into one order. A search that returned identities alone would
// leave the two orders one after the other, and every record of the second
// search would rank below every record of the first.
type ScoredID struct {
	RecordID int64
	Score    float64
}

// A MemoryHit is one record that the search over words returned: which kind it
// is, and its identity in the table of that kind.
type MemoryHit struct {
	Kind     string
	RecordID int64
}

type memorySearchQueries interface {
	IndexMemoryFacts(ctx context.Context, factIDs modelg.InValues) error
	WriteMemoryTextOfFacts(ctx context.Context, factIDs modelg.InValues, kind, partition string) error
	IndexMemoryObservation(ctx context.Context, observationID, partition int64, class string) (int64, error)
	WriteMemoryText(ctx context.Context, id int64, body, entities, kind, partition string) error
	SearchMemoryText(ctx context.Context, match string, partitionID int64, filter MemoryFilter, limit int64) ([]*MemoryHit, error)
	SelectRankAttributes(ctx context.Context, refs, model string, dimensions, partitionID int64) ([]*RankAttributes, error)
}

// A RankAttributes is what a recall ranks one record by, apart from the searches
// that found it.
type RankAttributes struct {
	SubjectType string `modelg:"pk"`
	SubjectID   int64  `modelg:"pk"`
	Tokens      int64
	Said        optional.Optional[time.Time]
	Origin      string
	Embedded    int64
}

// An Entity is a row of the entities table.
type Entity struct {
	ID             int64 `modelg:"pk,computed"`
	PartitionID    int64
	Name           string
	NormalizedName string
	Mentions       int64
	FirstSeen      time.Time
	LastSeen       time.Time
}

// A FactTag is a row of the fact_tags table.
type FactTag struct {
	FactID int64
	Key    string
	Value  string
}

// A FactEntity is one link from a fact to an entity it names.
type FactEntity struct {
	FactID   int64
	EntityID int64
}

// An UnconsolidatedFact is a fact that consolidation has not read, with the
// vector it holds in one format.
type UnconsolidatedFact struct {
	Fact `modelg:"flatten"`

	Embedding optional.Optional[[]byte]
}

type factQueries interface {
	InsertFact(ctx context.Context, params *FactCreateParams) (*Fact, error)
	SelectFacts(ctx context.Context, partitionID int64, factIDs modelg.InValues) ([]*Fact, error)
	InsertFactTags(ctx context.Context, tags string) error
	InsertFactEntities(ctx context.Context, links string) error
	SelectFactTags(ctx context.Context, factIDs modelg.InValues) ([]*FactTag, error)
	SelectFactEntities(ctx context.Context, factIDs modelg.InValues) ([]*FactEntity, error)
	SelectUnconsolidatedFacts(ctx context.Context, model string, dimensions, scopeID int64, class, key, value string, after, watermark, limit int64) ([]*UnconsolidatedFact, error)
	SelectHighestFact(ctx context.Context, scopeID int64) (int64, error)
	SelectFactsOfChunks(ctx context.Context, chunkIDs modelg.InValues, state string) ([]*Fact, error)
	MarkFactsMerged(ctx context.Context, state, merges string) error
	MarkFactsConsolidated(ctx context.Context, at time.Time, factIDs modelg.InValues) error
	MarkFactsPending(ctx context.Context, partitionID int64, factIDs modelg.InValues) error
	RefuseFactConsolidation(ctx context.Context, reason string, factID int64) error
	ListFacts(ctx context.Context, sort FactSort, order Order, partitionID int64,
		cursor, origin, state optional.Optional[string], documentID optional.Optional[int64],
		conversation, tagKey, tagValue, search optional.Optional[string],
		limit optional.Optional[int64],
	) (PagedRowSet[Fact, string], error)
	CountFacts(ctx context.Context, partitionID int64,
		origin, state optional.Optional[string], documentID optional.Optional[int64],
		conversation, tagKey, tagValue, search optional.Optional[string]) (int64, error)
	CountRefusedFacts(ctx context.Context, partitionID int64) (int64, error)
	ResetRefusedFacts(ctx context.Context, partitionID int64) error
	CountReadFacts(ctx context.Context, partitionID int64) (int64, error)
	ResetAllFacts(ctx context.Context, partitionID int64) error
	CountSelectedFacts(ctx context.Context, going FactSelection) (int64, error)
	RelinkMerges(ctx context.Context, going FactSelection, merged, active string) error
	DeleteFacts(ctx context.Context, going FactSelection) error
}

// A CoOccurrence is one pair of entities and the count of facts that named
// both.
type CoOccurrence struct {
	Lower  int64
	Higher int64
	Count  int64
}

// A Degree is one entity and the count of distinct entities it has appeared
// beside.
type Degree struct {
	ID     int64
	Degree int64
}

type entityQueries interface {
	SelectCoOccurrences(ctx context.Context, partitionID, of int64, with modelg.InValues) ([]*CoOccurrence, error)
	SelectDegrees(ctx context.Context, partitionID int64, entityIDs modelg.InValues) ([]*Degree, error)
	InsertEntity(ctx context.Context, params *EntityCreateParams) (*Entity, error)
	SelectEntitiesByName(ctx context.Context, partitionID int64, names modelg.InValues) ([]*Entity, error)
	SelectEntities(ctx context.Context, partitionID int64, entityIDs modelg.InValues) ([]*Entity, error)
	SearchEntityText(ctx context.Context, match string, partitionID, limit int64) ([]int64, error)
}

// A Scope is a row of the scopes table.
//
// The immutable fields are the ones no update of an application writes: the
// partition, what the scope was created to select and to tag with, the state of
// its backfill, which a backfill moves through a query of its own, and the times
// of the record, which the store writes. What remains is what
// [ScopeUpdateParams] holds.
type Scope struct {
	ID                        int64  `modelg:"pk,computed"`
	PartitionID               int64  `modelg:"immutable"`
	Kind                      int64  `modelg:"immutable"`
	Key                       string `modelg:"immutable"`
	Value                     string `modelg:"immutable"`
	MatchPrefix               string
	Name                      string
	Description               string
	ExtractionInstructions    string
	ConsolidationInstructions string
	ExtractionModel           string
	ConsolidationModel        string
	Labels                    []store.Label `modelg:"converter:json"`
	ExtractionEnabled         bool
	ConsolidationEnabled      bool
	IngestWatermark           int64     `modelg:"immutable"`
	BackfillPosition          int64     `modelg:"immutable"`
	CreatedAt                 time.Time `modelg:"immutable"`
	UpdatedAt                 time.Time `modelg:"immutable"`
}

// A DocumentTag is one tag of one document.
type DocumentTag struct {
	DocumentID int64
	Key        string
	Value      string
}

// A Partition is a row of the partitions table.
type Partition struct {
	ID  int64 `modelg:"pk,computed"`
	Key string
}

// A PartitionSort writes what a list of partitions is ordered by. The key of a
// partition is unique, so one cursor names one partition.
type PartitionSort int

// PartitionByKey orders a list of partitions by the key of each.
const PartitionByKey PartitionSort = iota

func (s PartitionSort) SQLText(*modelg.SQLTexterContext) (string, error) {
	return "p.key", nil
}

// A ConsolidationRun is a row of what one pass did. Times are nanoseconds from
// the epoch, and the durations are nanoseconds.
type ConsolidationRun struct {
	ID            int64 `modelg:"pk,computed"`
	PartitionID   int64
	ScopeID       optional.Optional[int64]
	ScopeTagKey   string
	ScopeTagValue string
	Class         string
	StartedAt     time.Time
	FinishedAt    time.Time
	Error         string

	Facts      int64
	Refused    int64
	Unassigned int64
	Duplicates int64
	Restored   int64
	Failed     int64

	Rebuilt  int64
	Archived int64
	Stale    int64

	Created int64
	Updated int64
	Deleted int64
	Merged  int64
	Split   int64

	Batches     int64
	Calls       int64
	Waves       int64
	OpenBatches int64
	OpenFacts   int64
	Oversized   int64

	WaveNs    int64
	OpenNs    int64
	ContendNs int64
	SplitNs   int64
	EmbedNs   int64

	InputTokens  int64
	CachedTokens int64
	OutputTokens int64
	Tokens       int64
}

// An ExtractionRun is a row of what one unit of extraction work did.
type ExtractionRun struct {
	ID          int64 `modelg:"pk,computed"`
	PartitionID int64
	Kind        string
	StartedAt   time.Time
	FinishedAt  time.Time
	Error       string

	Scopes     int64
	Chunks     int64
	Background int64

	Facts     int64
	Rows      int64
	Conflicts int64
	Merged    int64

	Calls int64

	InputTokens  int64
	CachedTokens int64
	OutputTokens int64
}

// A RunSort writes what a list of runs is ordered by. It ends in the identity
// of the run, so the value is unique and one cursor names one run.
type RunSort int

// RunByTime orders runs by when each one started.
const RunByTime RunSort = iota

func (s RunSort) SQLText(*modelg.SQLTexterContext) (string, error) {
	return "(r.started_at || ':' || printf('%020d', r.id))", nil
}

type consolidationRunQueries interface {
	InsertConsolidationRun(ctx context.Context, params *ConsolidationRunCreateParams) (*ConsolidationRun, error)
	TrimConsolidationRuns(ctx context.Context, scopeID int64, class, key, value string, cap int64) error
	ListConsolidationRuns(ctx context.Context, sort RunSort, order Order, partitionID int64,
		cursor optional.Optional[string], scopeID optional.Optional[int64],
		from, before optional.Optional[time.Time], limit optional.Optional[int64],
	) (PagedRowSet[ConsolidationRun, string], error)
	CountConsolidationRuns(ctx context.Context, partitionID int64,
		scopeID optional.Optional[int64], from, before optional.Optional[time.Time]) (int64, error)
}

type extractionRunQueries interface {
	InsertExtractionRun(ctx context.Context, params *ExtractionRunCreateParams) (*ExtractionRun, error)
	TrimExtractionRuns(ctx context.Context, partitionID, cap int64) error
	ListExtractionRuns(ctx context.Context, sort RunSort, order Order, partitionID int64,
		cursor optional.Optional[string], kind optional.Optional[string],
		from, before optional.Optional[time.Time], limit optional.Optional[int64],
	) (PagedRowSet[ExtractionRun, string], error)
	CountExtractionRuns(ctx context.Context, partitionID int64,
		kind optional.Optional[string], from, before optional.Optional[time.Time]) (int64, error)
}

// A Claimant is a row of the claimants table. The newest one owns the queue.
type Claimant struct {
	ID       int64 `modelg:"pk,computed"`
	OpenedAt time.Time
}

// A FailedJob is a row of the failed_jobs table. It holds every column of the
// job it was, the identity included, so it holds no computed key.
type FailedJob struct {
	ID               int64 `modelg:"pk"`
	PartitionID      int64
	Type             string
	SubjectType      string
	SubjectID        int64
	Payload          []byte
	Attempts         int64
	LastFailedAt     optional.Optional[time.Time]
	LastFailedReason optional.Optional[string]
	RunAfter         time.Time
	ClaimedBy        optional.Optional[int64]
	CreatedAt        time.Time
	UniqueKey        optional.Optional[string]

	// Reason and FailedAt hold why and when the job was abandoned.
	Reason   string
	FailedAt time.Time
}

// A ListedFailedJob is one row of a list of abandoned jobs, with the key of the
// partition its work was for.
type ListedFailedJob struct {
	FailedJob `modelg:"flatten"`

	PartitionKey string
}

// A FailedJobSort writes what a list of abandoned jobs is ordered by.
//
// Each one ends in the identity of the job, so the value is unique and one
// cursor names one job. The identity is written to a fixed width, because the
// key is text and a number of two widths compares by its first character
// rather than by its value.
type FailedJobSort int

const (
	FailedJobByTime FailedJobSort = iota
	FailedJobByAttempts
)

func (s FailedJobSort) SQLText(*modelg.SQLTexterContext) (string, error) {
	if s == FailedJobByAttempts {
		return "(printf('%020d', f.attempts) || ':' || printf('%020d', f.id))", nil
	}
	return "(f.failed_at || ':' || printf('%020d', f.id))", nil
}

// An Embedding is a row of the embeddings table: the vector of one record in
// one format, with what a search by meaning narrows on beside it.
type Embedding struct {
	PartitionID int64
	SubjectType string
	Model       string
	Dimensions  int64
	ScopeKey    string
	ScopeValue  string
	Class       string
	SubjectID   int64
	Active      int64
	Facts       int64
	Tags        string
	Embedding   []byte
}

type embeddingQueries interface {
	InsertChunkEmbedding(ctx context.Context, model string, dimensions int64, embedding []byte, chunkID, partitionID int64) error
	InsertFactEmbedding(ctx context.Context, model string, dimensions int64, embedding []byte, factID, partitionID int64) error
	InsertObservationEmbedding(ctx context.Context, model string, dimensions int64, embedding []byte, observationID, partitionID int64) error
	AddChunkEmbedding(ctx context.Context, model string, dimensions int64, embedding []byte, chunkID, partitionID int64, text string) (optional.Optional[int64], error)
	AddFactEmbedding(ctx context.Context, model string, dimensions int64, embedding []byte, factID, partitionID int64, text string) (optional.Optional[int64], error)
	AddObservationEmbedding(ctx context.Context, model string, dimensions int64, embedding []byte, observationID, partitionID int64, text string) (optional.Optional[int64], error)
	DeleteEmbedding(ctx context.Context, subjectType string, subjectID int64, model string, dimensions int64) error
	DeleteEmbeddingsOfSubject(ctx context.Context, subjectType string, subjectID int64) error
	SelectEmbeddingsInFormat(ctx context.Context, subjectType string, subjectIDs modelg.InValues, model string, dimensions int64) ([]*SubjectVector, error)
	SearchEmbeddings(ctx context.Context, vector []byte, partitionID int64, subjectType, model string, dimensions int64, filter EmbeddingFilter, limit, seeds int64) ([]*Neighbour, error)
	SelectChunksWithoutEmbedding(ctx context.Context, after int64, indexing modelg.InValues, model string, dimensions, limit int64) ([]*RecordText, error)
	SelectFactsWithoutEmbedding(ctx context.Context, after int64, model string, dimensions, limit int64) ([]*RecordText, error)
	SelectObservationsWithoutEmbedding(ctx context.Context, after int64, model string, dimensions, limit int64) ([]*RecordText, error)
	DeleteEmbeddingsNotIn(ctx context.Context, formats modelg.InValues) error
}

type partitionQueries interface {
	SelectPartitions(ctx context.Context, partitionIDs modelg.InValues) ([]*Partition, error)
	SelectPartition(ctx context.Context, partitionID int64) (*Partition, error)
	SelectPartitionByKey(ctx context.Context, key string) ([]int64, error)
	InsertPartition(ctx context.Context, key string) (int64, error)
	ListPartitions(ctx context.Context, sort PartitionSort, order Order,
		cursor optional.Optional[string], limit optional.Optional[int64],
	) (PagedRowSet[Partition, string], error)
	CountPartitions(ctx context.Context) (int64, error)
	DeletePartition(ctx context.Context, key string) ([]int64, error)
	DeleteFailedJobsOfPartition(ctx context.Context, partitionID int64) error
	DeleteObservationArchiveOfPartition(ctx context.Context, partitionID int64) error
}

type claimantQueries interface {
	InsertClaimant(ctx context.Context, params *ClaimantCreateParams) (*Claimant, error)
	NewestClaimant(ctx context.Context) (*Claimant, error)
	DeleteClaimantsBefore(ctx context.Context, claimantID int64) error
	DeleteClaimant(ctx context.Context, claimantID int64) error
}

type failedJobQueries interface {
	AbandonJob(ctx context.Context, jobID, claimantID int64, reason string, failedAt time.Time) (*FailedJob, error)
	ListFailedJobs(ctx context.Context, sort FailedJobSort, order Order,
		cursor, jobType, partition optional.Optional[string], limit optional.Optional[int64],
	) (PagedRowSet[ListedFailedJob, string], error)
	CountFailedJobs(ctx context.Context, jobType, partition optional.Optional[string]) (int64, error)
	RequeueFailedJobs(ctx context.Context, jobIDs modelg.InValues, runAfter time.Time) error
	DeleteFailedJobs(ctx context.Context, jobIDs modelg.InValues) error
	SelectFailedJob(ctx context.Context, jobID int64) (*FailedJob, error)
}

// An Extraction is a row of the pending_extraction table: one chunk that waits
// for the extraction of one scope.
type Extraction struct {
	ChunkID   int64 `modelg:"pk"`
	ScopeID   int64
	CreatedAt time.Time
	JobID     optional.Optional[int64]
	BatchKey  optional.Optional[string]
}

type extractionQueries interface {
	InsertDocumentPendingExtraction(ctx context.Context, documentID, unsliced int64, createdAt time.Time) error
	InsertBackfillPendingExtraction(ctx context.Context, scopeID, partitionID, after, unsliced int64, createdAt time.Time) error
	DeletePendingExtraction(ctx context.Context, chunkIDs, scopeIDs modelg.InValues) error
	AssignExtractionBatches(ctx context.Context, chunks, tokens int64) error
	InsertPlannedExtractionJobs(ctx context.Context, jobType, subjectType string, now time.Time) ([]int64, error)
	HoldPlannedExtraction(ctx context.Context) error
	InsertExtractionConflicts(ctx context.Context, conflicts string) error
	DeleteExtractionConflicts(ctx context.Context, conflicts string) error
	AssignMergeBatches(ctx context.Context) error
	InsertPlannedMergeJobs(ctx context.Context, jobType, subjectType string, now time.Time) ([]int64, error)
	HoldPlannedMerges(ctx context.Context) error
	SelectConsolidationWork(ctx context.Context) ([]*PendingGroup, error)
	SelectPartitionConsolidationWork(ctx context.Context, partitionID, scopeID int64) ([]*PendingGroup, error)
	InsertConsolidationJobs(ctx context.Context, jobType, subjectType string, now time.Time, groups string) ([]int64, error)
}

// A PendingGroup is one consolidation group that holds work for a pass, with
// the key of its partition.
type PendingGroup struct {
	PartitionID   int64
	PartitionKey  string
	ScopeID       int64
	ScopeTagKey   string
	ScopeTagValue string
	Class         string
}

// A RecordText is the text of one record, with the key of its partition.
type RecordText struct {
	ID           int64 `modelg:"pk"`
	PartitionKey string
	Text         string
}

// A ChunkCost is one chunk without its text: what it costs against a budget,
// and where it sits in its conversation.
type ChunkCost struct {
	ID         int64 `modelg:"pk"`
	DocumentID int64
	Idx        int64
	Sequence   int64
	Tokens     int64
}

// A SourceChunk is one chunk that came before or after another, with the time
// and the speaker of the document it belongs to.
//
// A document that names no speaker holds null in both speaker columns, so they
// are optional here and read as unset.
type SourceChunk struct {
	ID          int64 `modelg:"pk"`
	DocumentID  int64
	Idx         int64
	Text        string
	Tokens      int64
	Sequence    int64
	SaidAt      time.Time
	SpeakerName optional.Optional[string]
	SpeakerRole optional.Optional[string]
}

type sourceChunkQueries interface {
	SelectRecentChunkCosts(ctx context.Context, partitionID int64, conversation string, turns int64, filter ChunkFilter) ([]*ChunkCost, error)
	SelectSourceChunksBefore(ctx context.Context, chunkID, limit int64) ([]*SourceChunk, error)
	SelectSourceChunksAfter(ctx context.Context, chunkID, limit int64) ([]*SourceChunk, error)
	SelectSourceChunks(ctx context.Context, chunkIDs modelg.InValues) ([]*SourceChunk, error)
}

type documentQueries interface {
	InsertDocument(ctx context.Context, params *DocumentCreateParams) (*Document, error)
	InsertDocumentTags(ctx context.Context, documentID int64, tags string) error
	DeleteDocument(ctx context.Context, documentID, partitionID int64) error
	SelectDocuments(ctx context.Context, documentIDs modelg.InValues) ([]*Document, error)
	SelectDocument(ctx context.Context, documentID, partitionID int64) (*TaggedDocument, error)
	SelectDocumentByExternalID(ctx context.Context, partitionID int64, externalID string) (*TaggedDocument, error)
	SelectLatestDocumentID(ctx context.Context, partitionID int64) (int64, error)
	ListDocuments(ctx context.Context, sort DocumentSort, order Order, partitionID int64,
		cursor, conversation, tagKey, tagValue, search optional.Optional[string],
		limit optional.Optional[int64],
	) (PagedRowSet[TaggedDocument, string], error)
	CountDocuments(ctx context.Context, partitionID int64,
		conversation, tagKey, tagValue, search optional.Optional[string]) (int64, error)
	SelectDocumentTags(ctx context.Context, documentIDs modelg.InValues) ([]*DocumentTag, error)
	SelectConversationSizeInDocuments(ctx context.Context, partitionID int64, conversation string) (int64, error)
	DeleteConversationDocuments(ctx context.Context, partitionID int64, conversation string) error
	CountDocumentsByTag(ctx context.Context, partitionID int64, key, value string) (int64, error)
	DeleteDocumentsByTag(ctx context.Context, partitionID int64, key, value string) error
}

type chunkQueries interface {
	ListDocumentChunks(ctx context.Context, order Order, documentID int64,
		cursor optional.Optional[string], limit optional.Optional[int64],
	) (PagedRowSet[Chunk, string], error)
	InsertChunk(ctx context.Context, params *ChunkCreateParams) (*Chunk, error)
	SelectChunks(ctx context.Context, chunkIDs modelg.InValues) ([]*Chunk, error)
	SelectTermCounts(ctx context.Context, terms modelg.InValues) ([]*TermCount, error)
}

// A Schedule is a row of the periodic work that mnemonic runs.
type Schedule struct {
	Name      string `modelg:"pk"`
	RunAfter  time.Time
	ClaimedBy optional.Optional[int64]
	ClaimedAt optional.Optional[time.Time]
	Attempts  int64
	LastRunAt optional.Optional[time.Time]
	LastError string
}

type scheduleQueries interface {
	InsertSchedule(ctx context.Context, name string, runAfter time.Time) error
	ClaimSchedule(ctx context.Context, claimantID int64, now time.Time, name string) (*Schedule, error)
	FinishSchedule(ctx context.Context, runAfter time.Time, attempts int64, now time.Time, lastError, name string, claimantID int64) (*Schedule, error)
	ReleaseSchedule(ctx context.Context, name string, claimantID int64) (*Schedule, error)
	ReleaseSchedulesOf(ctx context.Context, claimantID int64) error
	ReleaseSchedulesNotOf(ctx context.Context, claimantID int64) error
	SelectSchedules(ctx context.Context) ([]*Schedule, error)
}

type jobQueries interface {
	InsertJob(ctx context.Context, params *JobCreateParams) (*Job, error)
	InsertDocumentChunkJobs(ctx context.Context, partitionID int64, type_, subjectType string,
		payload []byte, createdAt time.Time, documentID int64) error
	InsertUniqueJob(ctx context.Context, partitionID int64, type_, subjectType string, subjectID int64,
		payload []byte, runAfter, createdAt time.Time, uniqueKey string) (*Job, error)
	ClaimJobs(ctx context.Context, claimantID int64, now time.Time, types, partitions modelg.InValues, limit int) ([]*Job, error)
	ReleaseClaimsOf(ctx context.Context, claimantID int64) error
	ReleaseClaimsNotOf(ctx context.Context, claimantID int64) error
	DeleteClaimedJob(ctx context.Context, jobID, claimantID int64) (*Job, error)
	RetryClaimedJob(ctx context.Context, jobID, claimantID int64, lastFailedAt, runAfter time.Time, reason string) (*Job, error)
	ReleaseClaimedJob(ctx context.Context, jobID, claimantID int64) (*Job, error)
	SelectJob(ctx context.Context, jobID int64) (*Job, error)
	CountJobsOfSubjects(ctx context.Context, type_, subjectType string, subjectIDs modelg.InValues) (int64, error)
}

type scopeQueries interface {
	SelectScopes(ctx context.Context, partitionID int64) ([]*Scope, error)
	SelectScope(ctx context.Context, scopeID, partitionID int64) (*Scope, error)
	ListScopes(ctx context.Context, sort ScopeSort, order Order, partitionID int64,
		cursor, search optional.Optional[string], limit optional.Optional[int64],
	) (PagedRowSet[Scope, string], error)
	CountScopes(ctx context.Context, partitionID int64, search optional.Optional[string]) (int64, error)
	InsertScope(ctx context.Context, params *ScopeCreateParams) (*Scope, error)
	// UpdateScope writes the fields that an update sets, reading the update of
	// the store as it stands.
	UpdateScope(ctx context.Context, scopeID, partitionID int64, updatedAt time.Time,
		params *store.ScopeUpdate) (*Scope, error)
	DeleteScope(ctx context.Context, scopeID, partitionID int64) error
	DeleteScopeObservations(ctx context.Context, scopeID int64) error
	DeleteScopeFacts(ctx context.Context, scopeID int64) error
	DeleteScopeMergeJobs(ctx context.Context, scopeID int64) error
	DeleteScopeExtractionJobs(ctx context.Context, scopeID int64) error
	DeleteScopePendingExtraction(ctx context.Context, scopeID int64) error
	ResetBackfill(ctx context.Context, watermark, scopeID, partitionID int64) error
	CompleteBackfill(ctx context.Context, scopeID, partitionID int64) error
}

// An Order writes which way a list reads, and how a cursor compares against the
// value it names. The mode "compare" asks for the comparison and every other
// mode asks for the direction.
type Order int

const (
	Ascending Order = iota
	Descending
)

func (o Order) SQLText(ctx *modelg.SQLTexterContext) (string, error) {
	if ctx.Mode == "compare" {
		if o == Descending {
			return "<", nil
		}
		return ">", nil
	}
	if o == Descending {
		return "DESC", nil
	}
	return "ASC", nil
}

// A DocumentSort writes what a list of documents is ordered by. Each key ends
// in the identity of the document, so the value is unique and one cursor names
// one document, and each number is written to a fixed width.
type DocumentSort int

const (
	DocumentByTime DocumentSort = iota
	DocumentByIngest
)

func (s DocumentSort) SQLText(*modelg.SQLTexterContext) (string, error) {
	if s == DocumentByIngest {
		return "(ingested_at || ':' || printf('%020d', id))", nil
	}
	return "(said_at || ':' || printf('%020d', id))", nil
}

// A FactSort writes what a list of facts is ordered by. Each key ends in the
// identity of the fact, so the value is unique and one cursor names one fact.
type FactSort int

const (
	FactByObserved FactSort = iota
	FactByWritten
)

func (s FactSort) SQLText(*modelg.SQLTexterContext) (string, error) {
	if s == FactByWritten {
		return "printf('%020d', id)", nil
	}
	return "(observed_at || ':' || printf('%020d', id))", nil
}

// An ObservationSort writes what a list of observations is ordered by. Each key
// ends in the identity of the observation, so the value is unique.
type ObservationSort int

const (
	ObservationByUpdated ObservationSort = iota
	ObservationByOpened
)

func (s ObservationSort) SQLText(*modelg.SQLTexterContext) (string, error) {
	if s == ObservationByOpened {
		return "printf('%020d', id)", nil
	}
	return "(updated_at || ':' || printf('%020d', id))", nil
}

// A ScopeSort writes what a list of scopes is ordered by.
//
// Each one ends in the identity of the scope, so the value is unique and one
// cursor names one scope. The identity is written to a fixed width, because the
// key is text and a number of two widths compares by its first character rather
// than by its value. A timestamp is already one width and sorts as it stands.
type ScopeSort int

const (
	ScopeByName ScopeSort = iota
	ScopeByCreated
)

func (s ScopeSort) SQLText(*modelg.SQLTexterContext) (string, error) {
	if s == ScopeByCreated {
		return "(created_at || ':' || printf('%020d', id))", nil
	}
	return "(name || ':' || printf('%020d', id))", nil
}

// A PagedRow is one row of a list, with the cursor that names it and whether
// any row follows it.
//
// The cursor is the value the list is ordered by. The flag comes from the row
// after this one inside the query, which the database reads before it takes the
// page, so a page knows that it is the last without reading a row of the next.
type PagedRow[T, C any] struct {
	Row    T    `modelg:"flatten"`
	Cursor C    `db:"__cursor"`
	IsLast bool `db:"__last"`
}

// A PagedRowSet is one page of rows.
type PagedRowSet[T, C any] []*PagedRow[T, C]

// EndCursor is where the page ends, which is where the page after it starts.
func (p PagedRowSet[T, C]) EndCursor() (C, bool) {
	if len(p) == 0 {
		var empty C
		return empty, false
	}
	return p[len(p)-1].Cursor, true
}

// IsLast reports that no page follows this one. A page with no rows is the
// last.
func (p PagedRowSet[T, C]) IsLast() bool {
	if len(p) == 0 {
		return true
	}
	return p[len(p)-1].IsLast
}

// Rows returns the rows without what the paging put around them.
func (p PagedRowSet[T, C]) Rows() iter.Seq[*T] {
	return func(yield func(*T) bool) {
		for _, row := range p {
			if !yield(&row.Row) {
				return
			}
		}
	}
}

// A FactSelection writes the condition that names the facts of one removal, as
// a condition over the facts table. It holds the partition, and at most one of
// the other fields is set. A selection that sets none of them names no fact.
//
// A list of identities is bound as one JSON array, so the statement binds the
// same count of values however many facts the list names.
//
// The term on the partition is written with a unary plus, which keeps the
// planner from reading the facts through an index on the partition. The facts
// are read through the other term, which names fewer of them, and the
// partition is checked on each one.
type FactSelection struct {
	Partition int64

	// IDs names facts by identity, and Tag names the facts that hold a tag.
	IDs []int64
	Tag *Tag

	// Document names the facts that extraction took from one document,
	// Conversation the facts of the documents of one conversation, and
	// DocumentTag the facts of the documents that hold a tag.
	Document     int64
	Conversation string
	DocumentTag  *Tag
}

// SQLText returns the condition of the selection.
func (f FactSelection) SQLText(ctx *modelg.SQLTexterContext) (string, error) {
	partition := "+facts.partition_id = " + ctx.Vars.CreatePlaceholder("partition_id", f.Partition)
	var held string
	switch {
	case f.IDs != nil:
		held = fmt.Sprintf("facts.id IN (SELECT value FROM json_each(%s))",
			ctx.Vars.CreatePlaceholder("fact_ids", jsonIDs(f.IDs)))
	case f.Tag != nil:
		held = fmt.Sprintf("facts.id IN (SELECT t.fact_id FROM fact_tags t WHERE t.key = %s AND t.value = %s)",
			ctx.Vars.CreatePlaceholder("tag_key", f.Tag.Key),
			ctx.Vars.CreatePlaceholder("tag_value", f.Tag.Value))
	case f.Document != 0:
		held = fmt.Sprintf("facts.chunk_id IN (SELECT c.id FROM chunks c WHERE c.document_id = %s)",
			ctx.Vars.CreatePlaceholder("document_id", f.Document))
	case f.Conversation != "":
		held = fmt.Sprintf("facts.chunk_id IN (SELECT c.id FROM documents d"+
			" JOIN chunks c ON c.document_id = d.id"+
			" WHERE d.partition_id = %s AND d.conversation = %s)",
			ctx.Vars.CreatePlaceholder("document_partition_id", f.Partition),
			ctx.Vars.CreatePlaceholder("conversation", f.Conversation))
	case f.DocumentTag != nil:
		held = fmt.Sprintf("facts.chunk_id IN (SELECT c.id FROM document_tags t"+
			" JOIN documents d ON d.id = t.document_id"+
			" JOIN chunks c ON c.document_id = d.id"+
			" WHERE d.partition_id = %s AND t.key = %s AND t.value = %s)",
			ctx.Vars.CreatePlaceholder("document_partition_id", f.Partition),
			ctx.Vars.CreatePlaceholder("document_tag_key", f.DocumentTag.Key),
			ctx.Vars.CreatePlaceholder("document_tag_value", f.DocumentTag.Value))
	default:
		return "0 = 1", nil
	}
	return partition + " AND " + held, nil
}

// An ObservationSelection writes the condition that names the observations of
// one removal, as a condition over the observations table. It holds the
// partition, and at most one of the other fields is set. A selection that sets
// none of them names no observation.
//
// A list of identities checks the partition the way a [FactSelection] does. A
// tag is read through the index on the partition and the scope tag.
type ObservationSelection struct {
	Partition int64

	// IDs names observations by identity, bound as one JSON array. Tag names
	// the observations of one scope tag value.
	IDs []int64
	Tag *Tag
}

// SQLText returns the condition of the selection.
func (o ObservationSelection) SQLText(ctx *modelg.SQLTexterContext) (string, error) {
	switch {
	case o.IDs != nil:
		return fmt.Sprintf("+observations.partition_id = %s AND observations.id IN (SELECT value FROM json_each(%s))",
			ctx.Vars.CreatePlaceholder("partition_id", o.Partition),
			ctx.Vars.CreatePlaceholder("observation_ids", jsonIDs(o.IDs))), nil
	case o.Tag != nil:
		return fmt.Sprintf("observations.partition_id = %s AND observations.scope_tag_key = %s AND observations.scope_tag_value = %s",
			ctx.Vars.CreatePlaceholder("partition_id", o.Partition),
			ctx.Vars.CreatePlaceholder("scope_tag_key", o.Tag.Key),
			ctx.Vars.CreatePlaceholder("scope_tag_value", o.Tag.Value)), nil
	default:
		return "0 = 1", nil
	}
}

// jsonIDs writes identities as a JSON array.
func jsonIDs(ids []int64) string {
	b := make([]byte, 0, 2+len(ids)*8)
	b = append(b, '[')
	for i, id := range ids {
		if i > 0 {
			b = append(b, ',')
		}
		b = strconv.AppendInt(b, id, 10)
	}
	return string(append(b, ']'))
}

// A Neighbour is one record that a search by meaning found, and how far its
// vector lies from the vector searched for.
type Neighbour struct {
	SubjectID int64
	Distance  float64

	// Entities are the identities of the entities the record links to, joined
	// by commas. Only the rows of the seeds hold them.
	Entities string
}

// A TermCount is one term of a query and how many records hold it, with the
// count of records the index holds in all.
type TermCount struct {
	Term    string
	Records int64
	Total   int64
}

// A TimeWindow narrows a search to the records whose content falls in a stretch
// of time, in nanoseconds. It holds From and stops short of Before.
//
// An end that holds no value is open: a From alone takes everything from then
// on, and a Before alone everything up to it. It is an [optional.Optional]
// rather than a zero, because a zero is the first day of 1970 and a window may
// ask for it.
type TimeWindow struct {
	From   optional.Optional[time.Time]
	Before optional.Optional[time.Time]
}

// set reports whether the window narrows anything.
func (w TimeWindow) set() bool { return w.From.HasValue() || w.Before.HasValue() }

// said returns the condition that a column of dates falls in the window.
func (w TimeWindow) said(ctx *modelg.SQLTexterContext, name, column string) string {
	var held []string
	if w.From.HasValue() {
		held = append(held, fmt.Sprintf("%s >= %s", column,
			ctx.Vars.CreatePlaceholder(name+"_from", w.From.Value())))
	}
	if w.Before.HasValue() {
		held = append(held, fmt.Sprintf("%s < %s", column,
			ctx.Vars.CreatePlaceholder(name+"_before", w.Before.Value())))
	}
	return strings.Join(held, " AND ")
}

// covers returns the condition that a period overlaps the window. A period
// starts before the window ends and runs to at least where the window starts.
//
// A period with one end stands for a point, so each end falls back to the
// other. A record with no period at all matches nothing here: both ends are
// null and every comparison with them is null.
func (w TimeWindow) covers(ctx *modelg.SQLTexterContext, name, table string) string {
	start := fmt.Sprintf("coalesce(%s.period_start, %s.period_end)", table, table)
	end := fmt.Sprintf("coalesce(%s.period_end, %s.period_start)", table, table)
	var held []string
	if w.Before.HasValue() {
		held = append(held, fmt.Sprintf("%s < %s", start,
			ctx.Vars.CreatePlaceholder(name+"_covers_before", w.Before.Value())))
	}
	if w.From.HasValue() {
		held = append(held, fmt.Sprintf("%s >= %s", end,
			ctx.Vars.CreatePlaceholder(name+"_covers_from", w.From.Value())))
	}
	return strings.Join(held, " AND ")
}

// A FactFilter narrows a search of facts to a class and a set of tags.
//
// It is a [modelg.SQLTexter]: a query names it as :filter!where, and the text
// it returns holds placeholders that modelg binds. The store keeps the class
// and the tags of a recall out of the query text itself, so a search of one
// shape is one query however it is narrowed.
//
// Table is the alias the query gives the facts table.
type FactFilter struct {
	Table string
	Class string
	Tags  []FactTag

	// ScopeTags narrows to the facts whose scope tag is one of these.
	ScopeTags []Tag

	// State narrows the search to the facts in one state. An empty state
	// reads the facts in every state.
	State string

	// TimeWindow narrows to the facts said in a stretch of time, or whose
	// period overlaps it.
	TimeWindow TimeWindow
}

// SQLText returns the conditions of the filter. A filter that narrows nothing
// returns a condition that every row holds, so the query stays one shape.
func (f FactFilter) SQLText(ctx *modelg.SQLTexterContext) (string, error) {
	table := f.Table
	if table == "" {
		table = "facts"
	}
	var conditions []string
	if f.Class != "" {
		conditions = append(conditions, fmt.Sprintf("%s.class = %s",
			table, ctx.Vars.CreatePlaceholder("class", f.Class)))
	}
	if f.State != "" {
		conditions = append(conditions, fmt.Sprintf("%s.state = %s",
			table, ctx.Vars.CreatePlaceholder("state", f.State)))
	}
	if f.TimeWindow.set() {
		conditions = append(conditions, fmt.Sprintf("((%s) OR (%s))",
			f.TimeWindow.said(ctx, "fact_said", table+".observed_at"),
			f.TimeWindow.covers(ctx, "fact", table)))
	}
	if len(f.Tags) > 0 {
		held := make([]string, 0, len(f.Tags))
		for i, tag := range f.Tags {
			held = append(held, fmt.Sprintf("(t.key = %s AND t.value = %s)",
				ctx.Vars.CreatePlaceholder(fmt.Sprintf("tag_key_%d", i), tag.Key),
				ctx.Vars.CreatePlaceholder(fmt.Sprintf("tag_value_%d", i), tag.Value)))
		}
		conditions = append(conditions, fmt.Sprintf(
			"EXISTS (SELECT 1 FROM fact_tags t WHERE t.fact_id = %s.id AND (%s))",
			table, strings.Join(held, " OR ")))
	}
	if len(f.ScopeTags) > 0 {
		conditions = append(conditions, scopeTags(ctx, table, f.ScopeTags))
	}
	if len(conditions) == 0 {
		return "1 = 1", nil
	}
	return strings.Join(conditions, " AND "), nil
}

// scopeTags returns the condition that the fact or the observation in a table
// has one of the scope tags given. Both hold their scope tag in two columns of
// their row.
func scopeTags(ctx *modelg.SQLTexterContext, table string, tags []Tag) string {
	held := make([]string, len(tags))
	for i, tag := range tags {
		held[i] = fmt.Sprintf("(%s.scope_tag_key = %s AND %s.scope_tag_value = %s)",
			table, ctx.Vars.CreatePlaceholder(fmt.Sprintf("scope_key_%d", i), tag.Key),
			table, ctx.Vars.CreatePlaceholder(fmt.Sprintf("scope_value_%d", i), tag.Value))
	}
	return "(" + strings.Join(held, " OR ") + ")"
}

// An ObservationFilter narrows a search of observations to a class and a set of
// tags. It is the [FactFilter] of the observations table.
//
// An observation carries its scope tag and no other, so the tag is a pair of
// columns on the row and the filter needs no join.
type ObservationFilter struct {
	Table string
	Class string
	Tags  []Tag

	// ScopeTags narrows to the observations whose scope tag is one of these.
	// An observation holds no tag but its scope tag, so this narrows as Tags
	// does.
	ScopeTags []Tag

	// TimeWindow narrows to the observations that hold a fact said in a stretch
	// of time, or whose period overlaps it.
	TimeWindow TimeWindow

	// MinFacts is the fewest facts an observation must hold to be returned. A
	// value under two leaves out nothing, because every observation holds a
	// fact.
	MinFacts int
}

// A Tag is one key and one value that a filter matches.
type Tag struct {
	Key   string
	Value string
}

// SQLText returns the conditions of the filter. A filter that narrows nothing
// returns a condition that every row holds, so the query stays one shape.
func (f ObservationFilter) SQLText(ctx *modelg.SQLTexterContext) (string, error) {
	table := f.Table
	if table == "" {
		table = "observations"
	}
	var conditions []string
	if f.Class != "" {
		conditions = append(conditions, fmt.Sprintf("%s.class = %s",
			table, ctx.Vars.CreatePlaceholder("class", f.Class)))
	}
	if f.MinFacts > 1 {
		conditions = append(conditions, fmt.Sprintf(
			"(SELECT count(*) FROM observation_facts held"+
				" WHERE held.observation_id = %s.id) >= %s",
			table, ctx.Vars.CreatePlaceholder("min_facts", f.MinFacts)))
	}
	if f.TimeWindow.set() {
		conditions = append(conditions, fmt.Sprintf(
			"(EXISTS (SELECT 1 FROM observation_facts held"+
				" JOIN facts said ON said.id = held.fact_id"+
				" WHERE held.observation_id = %s.id AND (%s)) OR (%s))",
			table,
			f.TimeWindow.said(ctx, "observation_said", "said.observed_at"),
			f.TimeWindow.covers(ctx, "observation", table)))
	}
	if len(f.Tags) > 0 {
		held := make([]string, 0, len(f.Tags))
		for i, tag := range f.Tags {
			held = append(held, fmt.Sprintf("(%s.scope_tag_key = %s AND %s.scope_tag_value = %s)",
				table, ctx.Vars.CreatePlaceholder(fmt.Sprintf("scope_key_%d", i), tag.Key),
				table, ctx.Vars.CreatePlaceholder(fmt.Sprintf("scope_value_%d", i), tag.Value)))
		}
		conditions = append(conditions, "("+strings.Join(held, " OR ")+")")
	}
	if len(f.ScopeTags) > 0 {
		conditions = append(conditions, scopeTags(ctx, table, f.ScopeTags))
	}
	if len(conditions) == 0 {
		return "1 = 1", nil
	}
	return strings.Join(conditions, " AND "), nil
}

// A ChunkFilter narrows a search of chunks to a window of time. It is the
// [FactFilter] of the chunks table, and it holds no class and no tags, because
// a chunk carries neither.
//
// A chunk holds no time of its own. The time is the day the document it came
// from was said, so the query joins that document and Table is the alias it
// gives it.
// A ChunkFilter narrows a search of chunks to a stretch of time and a set of
// tags.
//
// A chunk holds neither of its own. It takes the time and the tags of the
// document it came from, so both conditions read that document and Table is
// the alias the query gives the documents table.
type ChunkFilter struct {
	Table      string
	Tags       []FactTag
	TimeWindow TimeWindow
}

// SQLText returns the conditions of the filter. A filter that narrows nothing
// returns a condition that every row holds, so the query stays one shape.
func (f ChunkFilter) SQLText(ctx *modelg.SQLTexterContext) (string, error) {
	table := f.Table
	if table == "" {
		table = "d"
	}
	var conditions []string
	if f.TimeWindow.set() {
		conditions = append(conditions,
			f.TimeWindow.said(ctx, "chunk_said", table+".said_at"))
	}
	if len(f.Tags) > 0 {
		held := make([]string, 0, len(f.Tags))
		for i, tag := range f.Tags {
			held = append(held, fmt.Sprintf("(t.key = %s AND t.value = %s)",
				ctx.Vars.CreatePlaceholder(fmt.Sprintf("chunk_tag_key_%d", i), tag.Key),
				ctx.Vars.CreatePlaceholder(fmt.Sprintf("chunk_tag_value_%d", i), tag.Value)))
		}
		conditions = append(conditions, fmt.Sprintf(
			"EXISTS (SELECT 1 FROM document_tags t WHERE t.document_id = %s.id AND (%s))",
			table, strings.Join(held, " OR ")))
	}
	if len(conditions) == 0 {
		return "1 = 1", nil
	}
	return strings.Join(conditions, " AND "), nil
}

// A MemoryFilter narrows a search over the merged index to a class and a set of
// tags.
//
// The kinds hold what it reads in different places: a fact has a row for each
// of its tags, an observation carries its scope tag in two columns of its own
// row, and a chunk takes its tags and its time from its document. The filter
// states each of them against the row of the index, so one query serves every
// kind.
//
// A chunk holds no class and no scope tag, so neither narrows a chunk.
//
// Table is the alias the query gives the memory_search table.
type MemoryFilter struct {
	Table string
	Class string
	Tags  []Tag

	// ScopeTags narrows the fact rows and the observation rows of the index to
	// the records whose scope tag is one of these.
	ScopeTags []Tag

	// FactState narrows the fact rows of the index to the facts in one state.
	// It leaves the observation rows, which hold no state. An empty state
	// reads the facts in every state.
	FactState string

	// MinFacts is the fewest facts an observation must hold to be returned. It
	// leaves the fact rows. A value under two leaves out nothing, because every
	// observation holds a fact.
	MinFacts int

	// TimeWindow narrows to the records whose content falls in a stretch of
	// time. The index holds no date, so each kind is read through the row it
	// names.
	TimeWindow TimeWindow
}

// SQLText returns the conditions of the filter. A filter that narrows nothing
// returns a condition that every row holds, so the query stays one shape.
func (f MemoryFilter) SQLText(ctx *modelg.SQLTexterContext) (string, error) {
	table := f.Table
	if table == "" {
		table = "memory_search"
	}
	var conditions []string
	if f.Class != "" {
		conditions = append(conditions, fmt.Sprintf("(%s.chunk_id IS NOT NULL OR %s.class = %s)",
			table, table, ctx.Vars.CreatePlaceholder("class", f.Class)))
	}
	if f.FactState != "" {
		conditions = append(conditions, fmt.Sprintf(
			"(%s.fact_id IS NULL OR EXISTS ("+
				"SELECT 1 FROM facts f WHERE f.id = %s.fact_id AND f.state = %s))",
			table, table, ctx.Vars.CreatePlaceholder("fact_state", f.FactState)))
	}
	if f.MinFacts > 1 {
		conditions = append(conditions, fmt.Sprintf(
			"(%s.observation_id IS NULL OR (SELECT count(*) FROM observation_facts held"+
				" WHERE held.observation_id = %s.observation_id) >= %s)",
			table, table, ctx.Vars.CreatePlaceholder("min_facts", f.MinFacts)))
	}
	if f.TimeWindow.set() {
		conditions = append(conditions, fmt.Sprintf(
			"((%s.fact_id IS NOT NULL AND EXISTS ("+
				"SELECT 1 FROM facts f WHERE f.id = %s.fact_id AND ((%s) OR (%s))))"+
				" OR (%s.observation_id IS NOT NULL AND EXISTS ("+
				"SELECT 1 FROM observations ob WHERE ob.id = %s.observation_id AND ("+
				"EXISTS (SELECT 1 FROM observation_facts held JOIN facts said"+
				" ON said.id = held.fact_id WHERE held.observation_id = ob.id AND (%s))"+
				" OR (%s))))"+
				" OR (%s.chunk_id IS NOT NULL AND EXISTS ("+
				"SELECT 1 FROM chunks c JOIN documents d ON d.id = c.document_id"+
				" WHERE c.id = %s.chunk_id AND (%s))))",
			table, table,
			f.TimeWindow.said(ctx, "index_fact_said", "f.observed_at"),
			f.TimeWindow.covers(ctx, "index_fact", "f"),
			table, table,
			f.TimeWindow.said(ctx, "index_observation_said", "said.observed_at"),
			f.TimeWindow.covers(ctx, "index_observation", "ob"),
			table, table,
			f.TimeWindow.said(ctx, "index_chunk_said", "d.said_at")))
	}
	if len(f.Tags) > 0 {
		// A placeholder stands for one value in one place, so each occurrence
		// of a tag in the text below asks for its own. A scope that names its
		// variables, as PostgreSQL does, gives one number to both occurrences
		// of one name and binds the value one time.
		held := func(key, value string) string {
			parts := make([]string, 0, len(f.Tags))
			for i, tag := range f.Tags {
				parts = append(parts, fmt.Sprintf("(%s = %s AND %s = %s)",
					key, ctx.Vars.CreatePlaceholder(fmt.Sprintf("tag_key_%d", i), tag.Key),
					value, ctx.Vars.CreatePlaceholder(fmt.Sprintf("tag_value_%d", i), tag.Value)))
			}
			return strings.Join(parts, " OR ")
		}
		facts := held("t.key", "t.value")
		observations := held("ob.scope_tag_key", "ob.scope_tag_value")
		chunks := held("dt.key", "dt.value")
		conditions = append(conditions, fmt.Sprintf(
			"((%s.fact_id IS NOT NULL AND EXISTS ("+
				"SELECT 1 FROM fact_tags t WHERE t.fact_id = %s.fact_id AND (%s)))"+
				" OR (%s.observation_id IS NOT NULL AND EXISTS ("+
				"SELECT 1 FROM observations ob WHERE ob.id = %s.observation_id AND (%s)))"+
				" OR (%s.chunk_id IS NOT NULL AND EXISTS ("+
				"SELECT 1 FROM chunks c JOIN document_tags dt ON dt.document_id = c.document_id"+
				" WHERE c.id = %s.chunk_id AND (%s))))",
			table, table, facts,
			table, table, observations,
			table, table, chunks))
	}
	if len(f.ScopeTags) > 0 {
		facts := scopeTags(ctx, "sf", f.ScopeTags)
		observations := scopeTags(ctx, "sob", f.ScopeTags)
		conditions = append(conditions, fmt.Sprintf(
			"(%s.chunk_id IS NOT NULL"+
				" OR (%s.fact_id IS NOT NULL AND EXISTS ("+
				"SELECT 1 FROM facts sf WHERE sf.id = %s.fact_id AND %s))"+
				" OR (%s.observation_id IS NOT NULL AND EXISTS ("+
				"SELECT 1 FROM observations sob WHERE sob.id = %s.observation_id AND %s)))",
			table, table, table, facts, table, table, observations))
	}
	if len(conditions) == 0 {
		return "1 = 1", nil
	}
	return strings.Join(conditions, " AND "), nil
}

// An EmbeddingFilter narrows a search by meaning, beside the partition, the
// kind of record and the format that the query names.
//
// Table is the alias the query gives the embeddings table, and Kind is the kind
// of record the query names. A time window is read from the record itself, in
// the table of that kind.
type EmbeddingFilter struct {
	Table string
	Kind  store.RecordType

	// Scopes narrows to the rows that hold one of these as their scope key and
	// scope value. An empty Scopes takes every scope. A chunk holds an empty
	// scope key and its conversation as its scope value.
	Scopes []Tag

	Class string

	// MinFacts is the fewest facts an observation must hold. It narrows only
	// a search of observations.
	MinFacts int

	// Tags narrows to the records that hold one of these.
	Tags []Tag

	TimeWindow TimeWindow
}

// SQLText returns the conditions of the filter. A filter that narrows nothing
// returns a condition that every row holds, so the query stays one shape.
func (f EmbeddingFilter) SQLText(ctx *modelg.SQLTexterContext) (string, error) {
	table := f.Table
	if table == "" {
		table = "embeddings"
	}
	var conditions []string
	switch len(f.Scopes) {
	case 0:
	case 1:
		conditions = append(conditions, fmt.Sprintf("%s.scope_key = %s AND %s.scope_value = %s",
			table, ctx.Vars.CreatePlaceholder("scope_key", f.Scopes[0].Key),
			table, ctx.Vars.CreatePlaceholder("scope_value", f.Scopes[0].Value)))
	default:
		// The scope key and the scope value follow the columns every search
		// names in the key of the table. A list of pairs lets the planner read
		// one range of the key for each scope; an OR of the pairs reads every
		// scope of the kind.
		pairs := make([]string, len(f.Scopes))
		for i, s := range f.Scopes {
			pairs[i] = fmt.Sprintf("(%s, %s)",
				ctx.Vars.CreatePlaceholder(fmt.Sprintf("scope_key_%d", i), s.Key),
				ctx.Vars.CreatePlaceholder(fmt.Sprintf("scope_value_%d", i), s.Value))
		}
		conditions = append(conditions, fmt.Sprintf("(%s.scope_key, %s.scope_value) IN (VALUES %s)",
			table, table, strings.Join(pairs, ", ")))
	}
	if f.Class != "" {
		conditions = append(conditions, fmt.Sprintf("%s.class = %s",
			table, ctx.Vars.CreatePlaceholder("class", f.Class)))
	}
	if f.Kind == store.RecordObservation && f.MinFacts > 1 {
		conditions = append(conditions, fmt.Sprintf("%s.facts >= %s",
			table, ctx.Vars.CreatePlaceholder("min_facts", f.MinFacts)))
	}
	if len(f.Tags) > 0 {
		// The tags of a row are a JSON array of [key, value] pairs, and the pair
		// matched is written by the same function, so a match meets a whole
		// pair.
		held := make([]string, len(f.Tags))
		for i, tag := range f.Tags {
			held[i] = fmt.Sprintf("instr(%s.tags, json_array(%s, %s)) > 0", table,
				ctx.Vars.CreatePlaceholder(fmt.Sprintf("tag_key_%d", i), tag.Key),
				ctx.Vars.CreatePlaceholder(fmt.Sprintf("tag_value_%d", i), tag.Value))
		}
		conditions = append(conditions, "("+strings.Join(held, " OR ")+")")
	}
	if f.TimeWindow.set() {
		held, err := f.timeWindow(ctx, table)
		if err != nil {
			return "", err
		}
		if held != "" {
			conditions = append(conditions, held)
		}
	}
	if len(conditions) == 0 {
		return "1 = 1", nil
	}
	return strings.Join(conditions, " AND "), nil
}

// timeWindow returns the condition that the record of a row falls in the time
// window, read from the table of its kind.
func (f EmbeddingFilter) timeWindow(ctx *modelg.SQLTexterContext, table string) (string, error) {
	switch f.Kind {
	case store.RecordFact:
		held, err := FactFilter{Table: "wf", TimeWindow: f.TimeWindow}.SQLText(ctx)
		return fmt.Sprintf("EXISTS (SELECT 1 FROM facts wf WHERE wf.id = %s.subject_id AND %s)",
			table, held), err
	case store.RecordObservation:
		held, err := ObservationFilter{Table: "wo", TimeWindow: f.TimeWindow}.SQLText(ctx)
		return fmt.Sprintf("EXISTS (SELECT 1 FROM observations wo WHERE wo.id = %s.subject_id AND %s)",
			table, held), err
	case store.RecordChunk:
		held, err := ChunkFilter{Table: "wd", TimeWindow: f.TimeWindow}.SQLText(ctx)
		return fmt.Sprintf("EXISTS (SELECT 1 FROM chunks wc JOIN documents wd ON wd.id = wc.document_id"+
			" WHERE wc.id = %s.subject_id AND %s)", table, held), err
	default:
		return "", nil
	}
}
