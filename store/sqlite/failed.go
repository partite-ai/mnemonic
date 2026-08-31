package sqlite

import (
	"context"
	"fmt"
	"time"

	"github.com/partite-ai/modelg"
	"github.com/partite-ai/optional"
	"zombiezen.com/go/sqlite"

	"github.com/partite-ai/mnemonic/page"
	"github.com/partite-ai/mnemonic/store"
	"github.com/partite-ai/mnemonic/store/sqlite/models"
)

// ListFailedJobs returns one page of the work that was abandoned.
func (t *systemTx) ListFailedJobs(ctx context.Context, s store.FailedJobSearch) (page.Set[store.FailedJob], error) {
	var out page.Set[store.FailedJob]
	cursor, limit := cursorOf(s.Cursor), limitOf(s.Limit)
	rows, err := t.conn.q.failedJob.ListFailedJobs(ctx, failedSort(s.Sort), order(s.Order),
		cursor, jobTypeOf(s.Type), partitionOf(s.Partition), limit)
	if err != nil {
		return out, fmt.Errorf("read the work that was abandoned: %w", err)
	}
	for row := range rows.Rows() {
		out.Records = append(out.Records, store.FailedJob{
			Job: store.Job{
				ID:        store.JobID(row.ID),
				Partition: store.Partition(row.PartitionKey),
				Type:      store.JobType(row.Type),
				Subject:   store.RecordRef{Type: store.RecordType(row.SubjectType), ID: row.SubjectID},
				Payload:   row.Payload,
				Attempts:  int(row.Attempts),

				LastFailedAt: value(row.LastFailedAt),
				CreatedAt:    row.CreatedAt,
			},
			Reason:   row.Reason,
			FailedAt: row.FailedAt,
		})
	}
	out.Cursor, _ = rows.EndCursor()
	out.Last = rows.IsLast()
	return out, nil
}

// CountFailedJobs returns how many abandoned jobs the search matches.
func (t *systemTx) CountFailedJobs(ctx context.Context, s store.FailedJobSearch) (int, error) {
	n, err := t.conn.q.failedJob.CountFailedJobs(ctx, jobTypeOf(s.Type), partitionOf(s.Partition))
	if err != nil {
		return 0, fmt.Errorf("count the work that was abandoned: %w", err)
	}
	return int(n), nil
}

// failedSort turns the order of a list into the one the query writes.
func failedSort(s store.FailedJobSort) models.FailedJobSort {
	if s == store.FailedJobByAttempts {
		return models.FailedJobByAttempts
	}
	return models.FailedJobByTime
}

// jobTypeOf and partitionOf turn a filter into the text a query compares.
func jobTypeOf(t optional.Optional[store.JobType]) optional.Optional[string] {
	if !t.HasValue() {
		return optional.Nil[string]()
	}
	return optional.Of(string(t.Value()))
}

func partitionOf(p optional.Optional[store.Partition]) optional.Optional[string] {
	if !p.HasValue() {
		return optional.Nil[string]()
	}
	return optional.Of(string(p.Value()))
}

// RequeueFailedJobs puts abandoned work back in the queue, with its attempts
// reset. A job
// goes back with every column it had when it was abandoned, except its
// attempts, its last failure, its claim and its time to run, which are those
// of a job just queued.
func (t *systemTx) RequeueFailedJobs(ctx context.Context, ids []store.JobID) error {
	if len(ids) == 0 {
		return nil
	}
	in := jobIDs(ids)
	if err := t.conn.q.failedJob.RequeueFailedJobs(ctx, in, stamp(time.Now())); err != nil {
		// The identity of an abandoned job is in no row of the queue, so the
		// only unique index this insert can break is the one over the key of
		// work the queue holds at most one of.
		if sqlite.ErrCode(err) == sqlite.ResultConstraintUnique {
			return fmt.Errorf("queue the work again: the queue holds the work of a unique job already: %w", err)
		}
		return fmt.Errorf("queue the work again: %w", err)
	}
	return t.conn.q.failedJob.DeleteFailedJobs(ctx, in)
}

// DiscardFailedJobs removes abandoned work for good.
func (t *systemTx) DiscardFailedJobs(ctx context.Context, ids []store.JobID) error {
	if len(ids) == 0 {
		return nil
	}
	return t.conn.q.failedJob.DeleteFailedJobs(ctx, jobIDs(ids))
}

func jobIDs(ids []store.JobID) modelg.InValues {
	out := make(modelg.InValues, len(ids))
	for i, id := range ids {
		out[i] = int64(id)
	}
	return out
}

// ListPartitions returns one page of the partitions the store holds.
func (t *systemTx) ListPartitions(ctx context.Context, s store.PartitionSearch) (page.Set[store.Partition], error) {
	var out page.Set[store.Partition]
	cursor, limit := cursorOf(s.Cursor), limitOf(s.Limit)
	rows, err := t.conn.q.partition.ListPartitions(ctx, models.PartitionByKey, order(s.Order),
		cursor, limit)
	if err != nil {
		return out, fmt.Errorf("read the partitions of the store: %w", err)
	}
	for row := range rows.Rows() {
		out.Records = append(out.Records, store.Partition(row.Key))
	}
	out.Cursor, _ = rows.EndCursor()
	out.Last = rows.IsLast()
	return out, nil
}

// CountPartitions returns how many partitions the store holds.
func (t *systemTx) CountPartitions(ctx context.Context) (int, error) {
	n, err := t.conn.q.partition.CountPartitions(ctx)
	if err != nil {
		return 0, fmt.Errorf("count the partitions of the store: %w", err)
	}
	return int(n), nil
}

// DeletePartition removes a partition and every record it holds.
//
// The keys that name the partition take the records with it, and the triggers
// on those records take what they carry: the text of an index, and the vectors
// of an embedding. The failed table holds no key, so the work that partition
// gave up on is removed here.
func (t *systemTx) DeletePartition(ctx context.Context, p store.Partition) error {
	ids, err := t.conn.q.partition.DeletePartition(ctx, string(p))
	if err != nil {
		return fmt.Errorf("remove a partition: %w", err)
	}
	if len(ids) == 0 {
		return store.ErrNotFound
	}
	if err := t.conn.q.partition.DeleteFailedJobsOfPartition(ctx, ids[0]); err != nil {
		return fmt.Errorf("remove the work a partition gave up on: %w", err)
	}
	if err := t.conn.q.partition.DeleteObservationArchiveOfPartition(ctx, ids[0]); err != nil {
		return fmt.Errorf("remove the archive of a partition: %w", err)
	}
	return nil
}
