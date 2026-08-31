package postgres

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mnemonic/store"
	"github.com/partite-ai/mnemonic/store/postgres/models"
)

func (c *conn) enqueue(ctx context.Context, specs []store.JobSpec) error {
	pid, err := c.partitionID(ctx)
	if err != nil {
		return err
	}
	if pid == 0 {
		return fmt.Errorf("queue work: partition %q does not exist", c.partition)
	}
	now := stamp(time.Now())
	for _, spec := range specs {
		if _, err := c.insertJob(ctx, pid, spec, now); err != nil {
			return err
		}
	}
	return nil
}

func (c *conn) insertJob(ctx context.Context, pid int64, spec store.JobSpec, now time.Time) (store.JobID, error) {
	runAfter := stamp(spec.RunAfter)
	if runAfter.IsZero() {
		runAfter = now
	}
	var id int64
	if spec.Unique {
		held, err := c.insertUniqueJob(ctx, pid, spec, runAfter, now)
		if err != nil {
			return 0, err
		}
		id = int64(held)
	} else {
		row, err := c.q.job.InsertJob(ctx, &models.JobCreateParams{
			PartitionID: pid,
			Type:        string(spec.Type),
			SubjectType: string(spec.Subject.Type),
			SubjectID:   spec.Subject.ID,
			Payload:     spec.Payload,
			RunAfter:    runAfter,
			CreatedAt:   now,

			// A job that has never failed and is not claimed holds null in
			// each.
			LastFailedAt:     optional.Nil[time.Time](),
			LastFailedReason: optional.Nil[string](),
			ClaimedBy:        optional.Nil[int64](),
		})
		if err != nil {
			return 0, fmt.Errorf("queue work: %w", err)
		}
		id = row.ID
	}
	return store.JobID(id), nil
}

// countJobs returns how many jobs of one type name these records and are still
// in the queue.
func (c *conn) countJobs(ctx context.Context, s store.JobSet) (int, error) {
	if s.Type == "" || len(s.Subjects) == 0 {
		return 0, nil
	}
	byType := make(map[store.RecordType][]int64)
	for _, ref := range s.Subjects {
		byType[ref.Type] = append(byType[ref.Type], ref.ID)
	}
	var out int64
	for kind, ids := range byType {
		n, err := c.q.job.CountJobsOfSubjects(ctx, string(s.Type), string(kind), inValues(ids))
		if err != nil {
			return 0, fmt.Errorf("count the work that is left: %w", err)
		}
		out += n
	}
	return int(out), nil
}

// keySeparator divides the parts of the key of work the queue holds at most one
// of. It is a character that no key an application writes holds, and text in
// PostgreSQL cannot hold a zero byte.
const keySeparator = "\x1f"

// insertUniqueJob writes work the queue holds at most one of.
//
// A key that is there already keeps its row: the work is queued, and queueing
// it twice would run it twice. An unclaimed row takes the earlier of the two
// times to run, so the work that finds the material brings forward the work
// that reads it, and a row that a claimant holds is left as it is.
func (c *conn) insertUniqueJob(ctx context.Context, pid int64, spec store.JobSpec, runAfter, now time.Time) (store.JobID, error) {
	key := strings.Join([]string{
		string(spec.Type),
		strconv.FormatInt(pid, 10),
		string(spec.Subject.Type),
		strconv.FormatInt(spec.Subject.ID, 10),
	}, keySeparator)
	if spec.UniqueKey != "" {
		key += keySeparator + spec.UniqueKey
	}
	row, ok, err := found(c.q.job.InsertUniqueJob(ctx, pid, string(spec.Type),
		string(spec.Subject.Type), spec.Subject.ID, spec.Payload, runAfter, now, key))
	if err != nil {
		return 0, fmt.Errorf("queue work the queue holds one of: %w", err)
	}
	if !ok {
		// A claimant holds the row. The work it names may have started before
		// what this call would have it read, so nothing is written and the
		// caller decides.
		return 0, store.ErrJobClaimed
	}
	return store.JobID(row.ID), nil
}
