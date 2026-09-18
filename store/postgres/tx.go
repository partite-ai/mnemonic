package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"iter"
	"time"

	"github.com/partite-ai/mnemonic/page"
	"github.com/partite-ai/mnemonic/store"
)

// A readTx reads the records of one partition.
//
// It embeds the interface while the store is being built, so a method that is
// not implemented yet fails loudly instead of returning a zero value.
type readTx struct {
	store.ReadTx
	*conn
}

// A systemTx reads and writes the records that sit beside the partitions: the
// queue, the jobs that were abandoned, and the partitions themselves. It
// belongs to no partition, so it holds no partition identity to resolve.
type systemTx struct {
	store.SystemWriteTx
	*conn
}

// In returns a writer over one partition of this transaction. The writer holds
// the transaction of the system and a partition of its own, so what it writes
// commits with everything else the system transaction wrote.
func (t *systemTx) In(p store.Partition) store.WriteTx {
	held := *t.conn
	held.partition = p
	held.id = 0
	return &writeTx{conn: &held}
}

// A writeTx reads and writes the records of one partition.
type writeTx struct {
	store.WriteTx
	*conn
}

func (t *readTx) Scopes(ctx context.Context) ([]store.Scope, error)  { return t.conn.scopes(ctx) }
func (t *writeTx) Scopes(ctx context.Context) ([]store.Scope, error) { return t.conn.scopes(ctx) }

func (t *readTx) RecentChunks(ctx context.Context, id store.ConversationID, turns int, f store.RecallFilter) ([]store.ChunkCost, error) {
	return t.conn.recentChunks(ctx, id, turns, f)
}

func (t *writeTx) RecentChunks(ctx context.Context, id store.ConversationID, turns int, f store.RecallFilter) ([]store.ChunkCost, error) {
	return t.conn.recentChunks(ctx, id, turns, f)
}

func (t *readTx) RankAttributes(ctx context.Context, refs []store.RecordRef, f store.EmbeddingFormat) ([]store.RankAttributes, error) {
	return t.conn.rankAttributes(ctx, refs, f)
}

func (t *writeTx) RankAttributes(ctx context.Context, refs []store.RecordRef, f store.EmbeddingFormat) ([]store.RankAttributes, error) {
	return t.conn.rankAttributes(ctx, refs, f)
}

func (t *readTx) Facts(ctx context.Context, ids []store.FactID) ([]store.Fact, error) {
	return t.conn.facts(ctx, ids)
}

func (t *writeTx) Facts(ctx context.Context, ids []store.FactID) ([]store.Fact, error) {
	return t.conn.facts(ctx, ids)
}

func (t *writeTx) PutFacts(ctx context.Context, scope store.ScopeID, facts []store.FactInput) ([]store.FactID, error) {
	return t.conn.putFacts(ctx, scope, facts)
}

func (t *readTx) Entities(ctx context.Context, ids []store.EntityID) ([]store.Entity, error) {
	return t.conn.entities(ctx, ids)
}

func (t *writeTx) Entities(ctx context.Context, ids []store.EntityID) ([]store.Entity, error) {
	return t.conn.entities(ctx, ids)
}

func (t *readTx) EntitiesByName(ctx context.Context, normalized []string) ([]store.Entity, error) {
	return t.conn.entitiesByName(ctx, normalized)
}

func (t *writeTx) EntitiesByName(ctx context.Context, normalized []string) ([]store.Entity, error) {
	return t.conn.entitiesByName(ctx, normalized)
}

func (t *writeTx) CreateEntities(ctx context.Context, names []store.NewEntity) ([]store.EntityID, error) {
	return t.conn.createEntities(ctx, names)
}

func (t *readTx) EntityCandidates(ctx context.Context, name string, limit int) ([]store.Entity, error) {
	return t.conn.entityCandidates(ctx, name, limit)
}

func (t *writeTx) EntityCandidates(ctx context.Context, name string, limit int) ([]store.Entity, error) {
	return t.conn.entityCandidates(ctx, name, limit)
}

func (t *readTx) SearchEntities(ctx context.Context, query string, limit int) ([]store.Entity, error) {
	return t.conn.searchEntities(ctx, query, limit)
}

func (t *writeTx) SearchEntities(ctx context.Context, query string, limit int) ([]store.Entity, error) {
	return t.conn.searchEntities(ctx, query, limit)
}

func (t *readTx) CoOccurrences(ctx context.Context, of store.EntityID, with []store.EntityID) (map[store.EntityID]int64, error) {
	return t.conn.coOccurrences(ctx, of, with)
}

func (t *writeTx) CoOccurrences(ctx context.Context, of store.EntityID, with []store.EntityID) (map[store.EntityID]int64, error) {
	return t.conn.coOccurrences(ctx, of, with)
}

func (t *readTx) Degrees(ctx context.Context, ids []store.EntityID) (map[store.EntityID]int64, error) {
	return t.conn.degrees(ctx, ids)
}

func (t *writeTx) Degrees(ctx context.Context, ids []store.EntityID) (map[store.EntityID]int64, error) {
	return t.conn.degrees(ctx, ids)
}

func (t *writeTx) CreateScope(ctx context.Context, s store.Scope) (store.ScopeID, error) {
	return t.conn.createScope(ctx, s)
}

func (t *writeTx) UpdateScope(ctx context.Context, id store.ScopeID, u store.ScopeUpdate) error {
	return t.conn.updateScope(ctx, id, u)
}

func (t *writeTx) DeleteScope(ctx context.Context, id store.ScopeID) error {
	return t.conn.deleteScope(ctx, id)
}

func (t *writeTx) ClearScope(ctx context.Context, id store.ScopeID) error {
	return t.conn.clearScope(ctx, id)
}

func (t *readTx) ListDocuments(ctx context.Context, p store.DocumentSearch) (page.Set[store.Document], error) {
	return t.conn.listDocuments(ctx, p)
}

func (t *writeTx) ListDocuments(ctx context.Context, p store.DocumentSearch) (page.Set[store.Document], error) {
	return t.conn.listDocuments(ctx, p)
}

func (t *readTx) CountDocuments(ctx context.Context, p store.DocumentSearch) (int, error) {
	return t.conn.countDocuments(ctx, p)
}

func (t *writeTx) CountDocuments(ctx context.Context, p store.DocumentSearch) (int, error) {
	return t.conn.countDocuments(ctx, p)
}

func (t *readTx) DocumentByExternalID(ctx context.Context, externalID string) (store.Document, error) {
	return t.conn.documentByExternalID(ctx, externalID)
}

func (t *writeTx) DocumentByExternalID(ctx context.Context, externalID string) (store.Document, error) {
	return t.conn.documentByExternalID(ctx, externalID)
}

func (t *readTx) ListFacts(ctx context.Context, p store.FactSearch) (page.Set[store.Fact], error) {
	return t.conn.listFacts(ctx, p)
}

func (t *writeTx) ListFacts(ctx context.Context, p store.FactSearch) (page.Set[store.Fact], error) {
	return t.conn.listFacts(ctx, p)
}

func (t *readTx) CountFacts(ctx context.Context, p store.FactSearch) (int, error) {
	return t.conn.countFacts(ctx, p)
}

func (t *writeTx) CountFacts(ctx context.Context, p store.FactSearch) (int, error) {
	return t.conn.countFacts(ctx, p)
}

func (t *writeTx) DeleteConversation(ctx context.Context, c store.ConversationID) (int, error) {
	return t.conn.deleteConversation(ctx, c)
}

func (t *writeTx) DeleteFactsByTag(ctx context.Context, tag store.Tag) (int, error) {
	return t.conn.deleteFactsByTag(ctx, tag)
}

func (t *writeTx) DeleteDocumentsByTag(ctx context.Context, tag store.Tag) (int, error) {
	return t.conn.deleteDocumentsByTag(ctx, tag)
}

func (t *readTx) Chunks(ctx context.Context, id store.DocumentID, p store.ChunkSearch) (page.Set[store.Chunk], error) {
	return t.conn.chunksOf(ctx, id, p)
}

func (t *writeTx) Chunks(ctx context.Context, id store.DocumentID, p store.ChunkSearch) (page.Set[store.Chunk], error) {
	return t.conn.chunksOf(ctx, id, p)
}

func (t *readTx) Scope(ctx context.Context, id store.ScopeID) (store.Scope, error) {
	return t.conn.scope(ctx, id)
}

func (t *writeTx) Scope(ctx context.Context, id store.ScopeID) (store.Scope, error) {
	return t.conn.scope(ctx, id)
}

func (t *readTx) ListScopes(ctx context.Context, p store.ScopeSearch) (page.Set[store.Scope], error) {
	return t.conn.listScopes(ctx, p)
}

func (t *writeTx) ListScopes(ctx context.Context, p store.ScopeSearch) (page.Set[store.Scope], error) {
	return t.conn.listScopes(ctx, p)
}

func (t *readTx) CountScopes(ctx context.Context, p store.ScopeSearch) (int, error) {
	return t.conn.countScopes(ctx, p)
}

func (t *writeTx) CountScopes(ctx context.Context, p store.ScopeSearch) (int, error) {
	return t.conn.countScopes(ctx, p)
}

func (t *readTx) SourceChunksBefore(ctx context.Context, id store.ChunkID, limit int) ([]store.SourceChunk, error) {
	return t.conn.precedingChunks(ctx, id, limit)
}

func (t *writeTx) SourceChunksBefore(ctx context.Context, id store.ChunkID, limit int) ([]store.SourceChunk, error) {
	return t.conn.precedingChunks(ctx, id, limit)
}

func (t *readTx) SourceChunksAfter(ctx context.Context, id store.ChunkID, limit int) ([]store.SourceChunk, error) {
	return t.conn.followingChunks(ctx, id, limit)
}

func (t *writeTx) SourceChunksAfter(ctx context.Context, id store.ChunkID, limit int) ([]store.SourceChunk, error) {
	return t.conn.followingChunks(ctx, id, limit)
}

func (t *readTx) SearchText(ctx context.Context, f store.RecallFilter, query string, entities []store.EntityID, limit int) ([]store.RecordRef, error) {
	return t.conn.searchText(ctx, f, query, entities, limit)
}

func (t *readTx) SearchEmbedding(ctx context.Context, f store.RecallFilter, e store.Embedding, limit int, seeds store.GraphSeeds) ([]store.RecordRef, []store.EntityID, error) {
	return t.conn.searchEmbedding(ctx, f, e, limit, seeds)
}

func (t *readTx) Records(ctx context.Context, refs []store.RecordRef) (store.RecordSet, error) {
	return t.conn.records(ctx, refs)
}

func (t *writeTx) Records(ctx context.Context, refs []store.RecordRef) (store.RecordSet, error) {
	return t.conn.records(ctx, refs)
}

func (t *readTx) Document(ctx context.Context, id store.DocumentID) (store.Document, error) {
	return t.conn.document(ctx, id)
}

func (t *writeTx) Document(ctx context.Context, id store.DocumentID) (store.Document, error) {
	return t.conn.document(ctx, id)
}

func (t *writeTx) DeleteDocument(ctx context.Context, id store.DocumentID) error {
	return t.conn.deleteDocument(ctx, id)
}

func (t *writeTx) AddEmbeddings(ctx context.Context, e []store.TextEmbedding) (int, error) {
	return t.conn.addEmbeddings(ctx, e)
}

func (t *writeTx) PutEmbeddings(ctx context.Context, es []store.RecordEmbedding) error {
	return t.conn.putEmbeddings(ctx, es)
}

func (t *writeTx) PutDocument(ctx context.Context, d store.DocumentInput) (store.DocumentID, error) {
	return t.conn.putDocument(ctx, d)
}

func (t *writeTx) PutChunks(ctx context.Context, d store.DocumentID, jobs []store.ChunkJob, chunks iter.Seq[store.ChunkInput]) error {
	return t.conn.putChunks(ctx, d, jobs, chunks)
}

func (t *writeTx) Enqueue(ctx context.Context, specs []store.JobSpec) error {
	return t.conn.enqueue(ctx, specs)
}

func (t *readTx) ConsolidationRuns(ctx context.Context, s store.RunSearch) (page.Set[store.ConsolidationRun], error) {
	return t.conn.consolidationRuns(ctx, s)
}

func (t *writeTx) ConsolidationRuns(ctx context.Context, s store.RunSearch) (page.Set[store.ConsolidationRun], error) {
	return t.conn.consolidationRuns(ctx, s)
}

func (t *readTx) CountConsolidationRuns(ctx context.Context, s store.RunSearch) (int, error) {
	return t.conn.countConsolidationRuns(ctx, s)
}

func (t *writeTx) CountConsolidationRuns(ctx context.Context, s store.RunSearch) (int, error) {
	return t.conn.countConsolidationRuns(ctx, s)
}

func (t *readTx) ExtractionRuns(ctx context.Context, s store.RunSearch) (page.Set[store.ExtractionRun], error) {
	return t.conn.extractionRuns(ctx, s)
}

func (t *writeTx) ExtractionRuns(ctx context.Context, s store.RunSearch) (page.Set[store.ExtractionRun], error) {
	return t.conn.extractionRuns(ctx, s)
}

func (t *readTx) CountExtractionRuns(ctx context.Context, s store.RunSearch) (int, error) {
	return t.conn.countExtractionRuns(ctx, s)
}

func (t *writeTx) CountExtractionRuns(ctx context.Context, s store.RunSearch) (int, error) {
	return t.conn.countExtractionRuns(ctx, s)
}

func (t *writeTx) RecordConsolidation(ctx context.Context, r store.ConsolidationRun) error {
	return t.conn.recordConsolidation(ctx, r)
}

func (t *writeTx) RecordExtraction(ctx context.Context, r store.ExtractionRun) error {
	return t.conn.recordExtraction(ctx, r)
}

func (t *readTx) SourceChunks(ctx context.Context, ids []store.ChunkID) ([]store.SourceChunk, error) {
	return t.conn.sourceChunks(ctx, ids)
}

func (t *writeTx) SourceChunks(ctx context.Context, ids []store.ChunkID) ([]store.SourceChunk, error) {
	return t.conn.sourceChunks(ctx, ids)
}

func (t *readTx) CountJobs(ctx context.Context, s store.JobSet) (int, error) {
	return t.conn.countJobs(ctx, s)
}

func (t *writeTx) CountJobs(ctx context.Context, s store.JobSet) (int, error) {
	return t.conn.countJobs(ctx, s)
}

func (t *writeTx) BackfillScope(ctx context.Context, id store.ScopeID, after store.DocumentID) error {
	return t.conn.backfillScope(ctx, id, after)
}

func (t *writeTx) RemovePending(ctx context.Context, chunks []store.ChunkID, scopes []store.ScopeID) error {
	return t.conn.removePending(ctx, chunks, scopes)
}

func (t *writeTx) WriteConflicts(ctx context.Context, c []store.ExtractionConflict) error {
	return t.conn.writeConflicts(ctx, c)
}

func (t *writeTx) RemoveConflicts(ctx context.Context, c []store.ExtractionConflict) error {
	return t.conn.removeConflicts(ctx, c)
}

func (t *systemTx) PlanExtraction(ctx context.Context, p store.ExtractionPlan) (int, error) {
	return t.conn.planExtraction(ctx, p)
}

func (t *systemTx) PlanMerges(ctx context.Context) (int, error) {
	return t.conn.planMerges(ctx)
}

func (t *writeTx) CreatePartition(ctx context.Context) error {
	return t.conn.createPartition(ctx)
}

// partitionID returns the identity of the partition of this transaction, and
// zero when the partition does not exist. A read never creates one.
func (c *conn) partitionID(ctx context.Context) (int64, error) {
	if c.id != 0 {
		return c.id, nil
	}
	// A key that names no partition returns no rows, and the identity stays
	// zero: a read never creates a partition.
	found, err := c.q.partition.SelectPartitionByKey(ctx, string(c.partition))
	if err != nil {
		return 0, fmt.Errorf("read partition: %w", err)
	}
	if len(found) > 0 {
		c.id = found[0]
	}
	return c.id, nil
}

func (t *readTx) PartitionExists(ctx context.Context) (bool, error) {
	return t.conn.partitionExists(ctx)
}

func (t *writeTx) PartitionExists(ctx context.Context) (bool, error) {
	return t.conn.partitionExists(ctx)
}

// partitionExists reports whether the store holds the partition of this
// transaction. It reads the identity, which creates nothing.
func (c *conn) partitionExists(ctx context.Context) (bool, error) {
	id, err := c.partitionID(ctx)
	return id != 0, err
}

// requirePartition returns the identity of the partition of this transaction,
// and [store.ErrNotFound] when the store holds no such partition. Every writer
// reads it this way, because no write creates a partition.
func (c *conn) requirePartition(ctx context.Context) (int64, error) {
	id, err := c.partitionID(ctx)
	if err != nil {
		return 0, err
	}
	if id == 0 {
		return 0, store.ErrNotFound
	}
	return id, nil
}

// createPartition writes the partition of this transaction, and returns
// [store.ErrPartitionExists] when the store already holds it. The insert
// returns no row on a conflict, which is how it reports that it wrote nothing.
// It writes no scope: a new partition holds none.
func (c *conn) createPartition(ctx context.Context) error {
	id, err := c.q.partition.InsertPartition(ctx, string(c.partition))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return store.ErrPartitionExists
		}
		return fmt.Errorf("write partition: %w", err)
	}
	c.id = id
	return nil
}

func (c *conn) scopes(ctx context.Context) ([]store.Scope, error) {
	id, err := c.partitionID(ctx)
	if err != nil || id == 0 {
		return nil, err
	}
	rows, err := c.q.scope.SelectScopes(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("read scopes: %w", err)
	}
	out := make([]store.Scope, len(rows))
	for i, r := range rows {
		if out[i], err = scopeFrom(r); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (t *readTx) UnconsolidatedFacts(ctx context.Context, g store.ConsolidationGroup, after, watermark store.FactID, limit int, f store.EmbeddingFormat) ([]store.UnconsolidatedFact, error) {
	return t.conn.unconsolidatedFacts(ctx, g, after, watermark, limit, f)
}

func (t *writeTx) UnconsolidatedFacts(ctx context.Context, g store.ConsolidationGroup, after, watermark store.FactID, limit int, f store.EmbeddingFormat) ([]store.UnconsolidatedFact, error) {
	return t.conn.unconsolidatedFacts(ctx, g, after, watermark, limit, f)
}

func (t *writeTx) QueueConsolidation(ctx context.Context, scope store.ScopeID) ([]store.ConsolidationGroup, error) {
	return t.conn.queueConsolidation(ctx, scope)
}

func (t *readTx) HighestFact(ctx context.Context, scope store.ScopeID) (store.FactID, error) {
	return t.conn.highestFact(ctx, scope)
}

func (t *writeTx) HighestFact(ctx context.Context, scope store.ScopeID) (store.FactID, error) {
	return t.conn.highestFact(ctx, scope)
}

func (t *readTx) FactsOfChunks(ctx context.Context, chunks []store.ChunkID) ([]store.Fact, error) {
	return t.conn.factsOfChunks(ctx, chunks)
}

func (t *writeTx) FactsOfChunks(ctx context.Context, chunks []store.ChunkID) ([]store.Fact, error) {
	return t.conn.factsOfChunks(ctx, chunks)
}

func (t *writeTx) MarkMerged(ctx context.Context, m []store.FactMerge) error {
	return t.conn.markMerged(ctx, m)
}

func (t *writeTx) MarkConsolidated(ctx context.Context, ids []store.FactID) error {
	return t.conn.markConsolidated(ctx, ids)
}

func (t *writeTx) MarkPending(ctx context.Context, ids []store.FactID) error {
	return t.conn.markPending(ctx, ids)
}

func (t *writeTx) RefuseFactConsolidation(ctx context.Context, id store.FactID, reason string) error {
	return t.conn.refuseFactConsolidation(ctx, id, reason)
}

func (t *writeTx) DeleteFacts(ctx context.Context, ids []store.FactID) error {
	return t.conn.deleteFacts(ctx, ids)
}

func (t *readTx) Observations(ctx context.Context, ids []store.ObservationID) ([]store.Observation, error) {
	return t.conn.observations(ctx, ids)
}

func (t *writeTx) Observations(ctx context.Context, ids []store.ObservationID) ([]store.Observation, error) {
	return t.conn.observations(ctx, ids)
}

func (t *readTx) Embeddings(ctx context.Context, f store.EmbeddingFormat, refs []store.RecordRef) (map[store.RecordRef]store.Embedding, error) {
	return t.conn.embeddings(ctx, f, refs)
}

func (t *writeTx) Embeddings(ctx context.Context, f store.EmbeddingFormat, refs []store.RecordRef) (map[store.RecordRef]store.Embedding, error) {
	return t.conn.embeddings(ctx, f, refs)
}

func (t *systemTx) PlanConsolidation(ctx context.Context) ([]store.GroupRef, error) {
	return t.conn.planConsolidation(ctx)
}

func (t *systemTx) Schedules(ctx context.Context) ([]store.Schedule, error) {
	return t.conn.schedules(ctx)
}

func (t *systemTx) EnsureSchedule(ctx context.Context, name string, first time.Time) error {
	return t.conn.ensureSchedule(ctx, name, first)
}

func (t *systemTx) RecordsWithoutEmbedding(ctx context.Context, kind store.RecordType, f store.EmbeddingFormat, after int64, limit int) ([]store.RecordText, error) {
	return t.conn.recordsWithoutEmbedding(ctx, kind, f, after, limit)
}

func (t *systemTx) CleanupEmbeddings(ctx context.Context, keep []store.EmbeddingFormat) error {
	return t.conn.cleanupEmbeddings(ctx, keep)
}

func (t *readTx) ObservationTimelines(ctx context.Context, ids []store.ObservationID) (map[store.ObservationID][]store.TimelineEntry, error) {
	return t.conn.observationTimelines(ctx, ids)
}

func (t *writeTx) ObservationTimelines(ctx context.Context, ids []store.ObservationID) (map[store.ObservationID][]store.TimelineEntry, error) {
	return t.conn.observationTimelines(ctx, ids)
}

func (t *readTx) ObservationsOfFacts(ctx context.Context, ids []store.FactID) (map[store.FactID][]store.ObservationID, error) {
	return t.conn.observationsOfFacts(ctx, ids)
}

func (t *writeTx) ObservationsOfFacts(ctx context.Context, ids []store.FactID) (map[store.FactID][]store.ObservationID, error) {
	return t.conn.observationsOfFacts(ctx, ids)
}

func (t *readTx) DirtyObservations(ctx context.Context, g store.ConsolidationGroup, limit int) ([]store.Observation, error) {
	return t.conn.dirtyObservations(ctx, g, limit)
}

func (t *writeTx) DirtyObservations(ctx context.Context, g store.ConsolidationGroup, limit int) ([]store.Observation, error) {
	return t.conn.dirtyObservations(ctx, g, limit)
}

func (t *readTx) ObservationHistory(ctx context.Context, id store.ObservationID, limit int) ([]store.ArchivedObservation, error) {
	return t.conn.observationHistory(ctx, id, limit)
}

func (t *writeTx) ObservationHistory(ctx context.Context, id store.ObservationID, limit int) ([]store.ArchivedObservation, error) {
	return t.conn.observationHistory(ctx, id, limit)
}

func (t *writeTx) CreateObservation(ctx context.Context, o store.ObservationCreate) (store.ObservationID, error) {
	return t.conn.createObservation(ctx, o)
}

func (t *writeTx) UpdateObservation(ctx context.Context, o store.ObservationUpdate) error {
	return t.conn.updateObservation(ctx, o)
}

func (t *writeTx) MarkRebuilt(ctx context.Context, id store.ObservationID, removals int) error {
	return t.conn.markRebuilt(ctx, id, removals)
}

func (t *writeTx) DeleteObservations(ctx context.Context, ids []store.ObservationID) error {
	return t.conn.deleteObservations(ctx, ids)
}

func (t *readTx) ListObservations(ctx context.Context, p store.ObservationSearch) (page.Set[store.Observation], error) {
	return t.conn.listObservations(ctx, p)
}

func (t *writeTx) ListObservations(ctx context.Context, p store.ObservationSearch) (page.Set[store.Observation], error) {
	return t.conn.listObservations(ctx, p)
}

func (t *readTx) CountObservations(ctx context.Context, p store.ObservationSearch) (int, error) {
	return t.conn.countObservations(ctx, p)
}

func (t *writeTx) CountObservations(ctx context.Context, p store.ObservationSearch) (int, error) {
	return t.conn.countObservations(ctx, p)
}

func (t *writeTx) ResetConsolidationStatus(ctx context.Context, what store.ConsolidationReset) (int, error) {
	return t.conn.resetConsolidation(ctx, what)
}

func (t *writeTx) DeleteAllObservations(ctx context.Context) (int, error) {
	return t.conn.deleteAllObservations(ctx)
}

func (t *writeTx) DeleteObservationsByTag(ctx context.Context, tag store.Tag) (int, error) {
	return t.conn.deleteObservationsByTag(ctx, tag)
}
