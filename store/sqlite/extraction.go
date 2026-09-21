package sqlite

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/partite-ai/mnemonic/store"
	"github.com/partite-ai/mnemonic/store/sqlite/models"
)

// removePending removes the row of each chunk for each scope from the set of
// chunks that wait for extraction.
func (c *conn) removePending(ctx context.Context, chunks []store.ChunkID, scopes []store.ScopeID) error {
	if len(chunks) == 0 || len(scopes) == 0 {
		return nil
	}
	if err := c.q.extraction.DeletePendingExtraction(ctx, inValues(chunks), inStrings(scopes)); err != nil {
		return fmt.Errorf("remove the chunks that were read: %w", err)
	}
	return nil
}

// planExtraction packs the pending set into batches, writes the job that reads
// each batch, and holds the rows of each batch against its job.
//
// It runs three statements, whatever the number of rows or batches. The first
// puts each row in a batch and writes the key of that batch on the row. The
// second writes one job for each key, with the key as the unique key of the
// job, and the third sets the job of each row from that key and clears the key.
// A key is therefore set only inside the transaction of a run, and each job id
// comes from the insert that made it.
func (c *conn) planExtraction(ctx context.Context, p store.ExtractionPlan, scopes []store.Scope) (int, error) {
	pid, err := c.partitionID(ctx)
	if err != nil || pid == 0 {
		return 0, err
	}
	held, err := scopesJSON(scopes)
	if err != nil {
		return 0, err
	}
	// A document is matched against the scopes one time. A scope declared
	// afterwards reads what came before it through a backfill.
	err = c.q.extraction.InsertPlannedPendingExtraction(ctx, held, pid, stamp(time.Now()))
	if err != nil {
		return 0, fmt.Errorf("write the chunks that wait for extraction: %w", err)
	}
	if err := c.q.extraction.MarkDocumentsExtracted(ctx, pid); err != nil {
		return 0, fmt.Errorf("record the documents a planning run read: %w", err)
	}

	err = c.q.extraction.AssignExtractionBatches(ctx, held, int64(p.Chunks), int64(p.Tokens))
	if err != nil {
		return 0, fmt.Errorf("put the chunks that wait for extraction in batches: %w", err)
	}
	jobs, err := c.q.extraction.InsertPlannedExtractionJobs(ctx,
		string(store.JobExtract), string(store.RecordChunk), stamp(time.Now()))
	if err != nil {
		return 0, fmt.Errorf("write the jobs of the batches: %w", err)
	}
	if err := c.q.extraction.HoldPlannedExtraction(ctx); err != nil {
		return 0, fmt.Errorf("hold the chunks of the batches: %w", err)
	}
	return len(jobs), nil
}

// writeConflicts records that each fact may be a second version of a claim
// that a call over another chunk wrote.
func (c *conn) writeConflicts(ctx context.Context, held []store.ExtractionConflict) error {
	if len(held) == 0 {
		return nil
	}
	pairs, err := conflictPairs(held)
	if err != nil {
		return err
	}
	if err := c.q.extraction.InsertExtractionConflicts(ctx, pairs); err != nil {
		return fmt.Errorf("record a claim that two calls may hold: %w", err)
	}
	return nil
}

// removeConflicts removes rows from the conflict set.
func (c *conn) removeConflicts(ctx context.Context, held []store.ExtractionConflict) error {
	if len(held) == 0 {
		return nil
	}
	pairs, err := conflictPairs(held)
	if err != nil {
		return err
	}
	if err := c.q.extraction.DeleteExtractionConflicts(ctx, pairs); err != nil {
		return fmt.Errorf("remove the conflicts that were decided: %w", err)
	}
	return nil
}

// conflictPairs returns conflicts as the JSON array of [fact, chunk] pairs that
// the statements over the conflict set read.
func conflictPairs(held []store.ExtractionConflict) (string, error) {
	pairs := make([][2]int64, len(held))
	for i, x := range held {
		pairs[i] = [2]int64{int64(x.Fact), int64(x.Chunk)}
	}
	return jsonText(pairs)
}

// planMerges packs the conflicts that are ready to decide into merge calls,
// writes the job that makes each call, and holds the conflicts of each call
// against its job, in the three statements that planExtraction runs.
func (c *conn) planMerges(ctx context.Context, scopes []store.Scope) (int, error) {
	pid, err := c.partitionID(ctx)
	if err != nil || pid == 0 {
		return 0, err
	}
	held, err := scopesJSON(scopes)
	if err != nil {
		return 0, err
	}
	if err := c.q.extraction.AssignMergeBatches(ctx, held); err != nil {
		return 0, fmt.Errorf("put the conflicts that are ready in merge calls: %w", err)
	}
	jobs, err := c.q.extraction.InsertPlannedMergeJobs(ctx,
		string(store.JobMergeFacts), string(store.RecordChunk), stamp(time.Now()))
	if err != nil {
		return 0, fmt.Errorf("write the jobs of the merge calls: %w", err)
	}
	if err := c.q.extraction.HoldPlannedMerges(ctx); err != nil {
		return 0, fmt.Errorf("hold the conflicts of the merge calls: %w", err)
	}
	return len(jobs), nil
}

// queueConsolidation writes the pass of every group of one partition that holds
// work, among the scopes given, and returns the groups it read.
func (c *conn) queueConsolidation(ctx context.Context, scopes []store.Scope) ([]store.ConsolidationGroup, error) {
	pid, err := c.partitionID(ctx)
	if err != nil || pid == 0 {
		return nil, err
	}
	held, err := scopesJSON(scopes)
	if err != nil {
		return nil, err
	}
	rows, err := c.q.extraction.SelectPartitionConsolidationWork(ctx, held, pid)
	if err != nil {
		return nil, fmt.Errorf("read the groups that hold work to consolidate: %w", err)
	}
	refs, err := c.writeConsolidationJobs(ctx, rows)
	if err != nil {
		return nil, err
	}
	out := make([]store.ConsolidationGroup, len(refs))
	for i, r := range refs {
		out[i] = r.Group
	}
	return out, nil
}

// writeConsolidationJobs writes the pass of each group given and returns the
// groups. A group whose pass a claimant holds keeps that pass and is returned
// like the rest, so a caller that waits for these waits for it as well.
func (c *conn) writeConsolidationJobs(ctx context.Context, rows []*models.PendingGroup) ([]store.GroupRef, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	type group struct {
		Partition int64  `json:"partition"`
		Scope     string `json:"scope"`
		Key       string `json:"key"`
		Value     string `json:"value"`
		Class     string `json:"class"`
	}
	out := make([]store.GroupRef, len(rows))
	write := make([]group, len(rows))
	for i, r := range rows {
		out[i] = store.GroupRef{
			Partition: store.Partition(r.PartitionKey),
			Group: store.ConsolidationGroup{
				Scope: store.ScopeID(r.ScopeID),
				Tag:   store.Tag{Key: r.ScopeTagKey, Value: r.ScopeTagValue},
				Class: store.Class(r.Class),
			},
		}
		write[i] = group{
			Partition: r.PartitionID, Scope: r.ScopeID,
			Key: r.ScopeTagKey, Value: r.ScopeTagValue, Class: r.Class,
		}
	}
	groups, err := json.Marshal(write)
	if err != nil {
		return nil, fmt.Errorf("write the groups of a consolidation plan: %w", err)
	}
	_, err = c.q.extraction.InsertConsolidationJobs(ctx, string(store.JobConsolidate),
		string(store.RecordScope), stamp(time.Now()), string(groups))
	if err != nil {
		return nil, fmt.Errorf("queue the passes of the groups that hold work: %w", err)
	}
	return out, nil
}
