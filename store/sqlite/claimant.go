package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/partite-ai/modelg"
	"github.com/partite-ai/optional"

	"github.com/partite-ai/mnemonic/store"
	"github.com/partite-ai/mnemonic/store/sqlite/models"
)

// A claimant owns a set of claims on the queue.
//
// SQLite is embedded and has no session that another connection can ask about,
// so the newest claimant owns the queue. A claimant writes its identity when it
// opens and never writes it again. Identities only rise, so the newest claimant
// holds the highest one, and a claimant that finds a higher one has been
// superseded and stops.
//
// A crash leaves behind the claims of the process that died. The next process
// to open takes the queue and frees them, so nothing waits for a timeout. A
// pause leaves the paused process as the owner, and its claims hold for as long
// as the pause lasts.
type claimant struct {
	store *Store
	id    int64
}

// Claimant opens an owner of claims, and makes it the owner of the queue.
func (s *Store) Claimant(ctx context.Context) (store.Claimant, error) {
	var id int64
	err := s.write(ctx, func(ctx context.Context, c *conn) error {
		row, err := c.q.claimant.InsertClaimant(ctx, &models.ClaimantCreateParams{
			OpenedAt: stamp(time.Now()),
		})
		if err != nil {
			return err
		}
		id = row.ID
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("open claimant: %w", err)
	}
	return &claimant{store: s, id: id}, nil
}

// owns reports whether this claimant still owns the queue. It writes nothing.
//
// The store allows one claimant at a time, and the newest one holds every claim
// there is, so a claimant that is still the newest still holds each job it
// claimed.
func (c *claimant) owns(ctx context.Context, conn *conn) error {
	newest, ok, err := found(conn.q.claimant.NewestClaimant(ctx))
	if err != nil {
		return fmt.Errorf("read the owner of the queue: %w", err)
	}
	if !ok || newest.ID != c.id {
		return store.ErrSuperseded
	}
	return nil
}

// own reports that this claimant still owns the queue, and takes the claims of
// every claimant that came before it.
func (c *claimant) own(ctx context.Context, conn *conn) error {
	if err := c.owns(ctx, conn); err != nil {
		return err
	}
	// The claims of a claimant that is gone are free, and the rows that named
	// it are of no more use.
	if err := conn.q.job.ReleaseClaimsNotOf(ctx, c.id); err != nil {
		return fmt.Errorf("free the claims of an older claimant: %w", err)
	}
	if err := conn.q.schedule.ReleaseSchedulesNotOf(ctx, c.id); err != nil {
		return fmt.Errorf("free the periodic work of an older claimant: %w", err)
	}
	if err := conn.q.claimant.DeleteClaimantsBefore(ctx, c.id); err != nil {
		return fmt.Errorf("forget an older claimant: %w", err)
	}
	return nil
}

// Claim takes the periodic work and the jobs in one transaction, so a claim
// that fails leaves nothing claimed.
func (c *claimant) Claim(ctx context.Context, f store.ClaimFilter, n int) ([]store.Schedule, []store.Job, error) {
	var schedules []store.Schedule
	var jobs []store.Job
	err := c.store.write(ctx, func(ctx context.Context, conn *conn) error {
		if err := c.own(ctx, conn); err != nil {
			return err
		}
		now := stamp(time.Now())
		for _, name := range f.Schedules {
			if len(schedules) >= n {
				return nil
			}
			row, ok, err := found(conn.q.schedule.ClaimSchedule(ctx, c.id, now, name))
			if err != nil {
				return fmt.Errorf("claim periodic work: %w", err)
			}
			if ok {
				schedules = append(schedules, scheduleFrom(row))
			}
		}
		if len(schedules) >= n {
			return nil
		}
		var err error
		jobs, err = claimJobs(ctx, conn, c.id, now, f, n-len(schedules))
		return err
	})
	if err != nil {
		return nil, nil, err
	}
	return schedules, jobs, nil
}

// claimJobs claims up to n jobs that match the filter for one claimant.
func claimJobs(ctx context.Context, conn *conn, claimant int64, now time.Time, f store.ClaimFilter, n int) ([]store.Job, error) {
	var types, partitions modelg.InValues
	for _, t := range f.Types {
		types = append(types, string(t))
	}
	for _, p := range f.Partitions {
		partitions = append(partitions, string(p))
	}
	rows, err := conn.q.job.ClaimJobs(ctx, claimant, now, types, partitions, n)
	if err != nil {
		return nil, fmt.Errorf("claim work: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	keys, err := partitionKeys(ctx, conn, rows)
	if err != nil {
		return nil, err
	}
	out := make([]store.Job, len(rows))
	for i, r := range rows {
		out[i] = store.Job{
			ID:           store.JobID(r.ID),
			Partition:    keys[r.PartitionID],
			Type:         store.JobType(r.Type),
			Subject:      store.RecordRef{Type: store.RecordType(r.SubjectType), ID: r.SubjectID},
			Payload:      r.Payload,
			Attempts:     int(r.Attempts),
			LastFailedAt: value(r.LastFailedAt),
			CreatedAt:    r.CreatedAt,
		}
	}
	return out, nil
}

// partitionKeys returns the key of the partition of each job. A job names its
// partition by key, and the row holds an identity.
func partitionKeys(ctx context.Context, c *conn, rows []*models.Job) (map[int64]store.Partition, error) {
	var ids modelg.InValues
	seen := make(map[int64]bool)
	for _, r := range rows {
		if !seen[r.PartitionID] {
			seen[r.PartitionID] = true
			ids = append(ids, r.PartitionID)
		}
	}
	found, err := c.q.partition.SelectPartitions(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("read the partitions of the work: %w", err)
	}
	out := make(map[int64]store.Partition, len(found))
	for _, p := range found {
		out[p.ID] = store.Partition(p.Key)
	}
	return out, nil
}

// Done writes the result of one job and takes the job out of the queue, in one
// transaction. The row is the token of the work, so the claimant that removes
// it is the one whose result is kept.
func (c *claimant) Done(ctx context.Context, j store.Job, write func(context.Context, store.WriteTx) error) error {
	return c.store.Write(ctx, j.Partition, func(ctx context.Context, tx store.WriteTx) error {
		if err := write(ctx, tx); err != nil {
			return err
		}
		return kept(tx.(*writeTx).q.job.DeleteClaimedJob(ctx, int64(j.ID), c.id))
	})
}

func (c *claimant) Retry(ctx context.Context, j store.Job, reason string, notBefore time.Time) error {
	runAfter := stamp(notBefore)
	if runAfter.IsZero() {
		runAfter = stamp(time.Now())
	}
	return c.store.write(ctx, func(ctx context.Context, conn *conn) error {
		return kept(conn.q.job.RetryClaimedJob(ctx, int64(j.ID), c.id, stamp(time.Now()), runAfter, reason))
	})
}

func (c *claimant) Release(ctx context.Context, j store.Job) error {
	return c.store.write(ctx, func(ctx context.Context, conn *conn) error {
		return kept(conn.q.job.ReleaseClaimedJob(ctx, int64(j.ID), c.id))
	})
}

func (c *claimant) Abandon(ctx context.Context, j store.Job, reason string) error {
	return c.store.write(ctx, func(ctx context.Context, conn *conn) error {
		if err := kept(conn.q.failedJob.AbandonJob(ctx, int64(j.ID), c.id, reason, stamp(time.Now()))); err != nil {
			return err
		}
		_, _, err := found(conn.q.job.DeleteClaimedJob(ctx, int64(j.ID), c.id))
		return err
	})
}

// FinishSchedule releases the claim and sets the next run.
func (c *claimant) FinishSchedule(ctx context.Context, s store.Schedule, next time.Time, failure string) error {
	attempts := 0
	if failure != "" {
		attempts = s.Attempts + 1
	}
	return c.store.write(ctx, func(ctx context.Context, conn *conn) error {
		return kept(conn.q.schedule.FinishSchedule(ctx, stamp(next), int64(attempts),
			stamp(time.Now()), failure, s.Name, c.id))
	})
}

// ReleaseSchedule releases the claim on periodic work that did not run, and
// leaves the rest of the schedule as it is.
func (c *claimant) ReleaseSchedule(ctx context.Context, s store.Schedule) error {
	return c.store.write(ctx, func(ctx context.Context, conn *conn) error {
		return kept(conn.q.schedule.ReleaseSchedule(ctx, s.Name, c.id))
	})
}

// scheduleFrom turns a row into a schedule.
func scheduleFrom(r *models.Schedule) store.Schedule {
	return store.Schedule{
		Name:      r.Name,
		RunAfter:  r.RunAfter,
		Attempts:  int(r.Attempts),
		LastRunAt: value(r.LastRunAt),
		LastError: r.LastError,
	}
}

// Close frees the claims this claimant holds and forgets it.
func (c *claimant) Close(ctx context.Context) error {
	return c.store.write(ctx, func(ctx context.Context, conn *conn) error {
		if err := conn.q.schedule.ReleaseSchedulesOf(ctx, c.id); err != nil {
			return fmt.Errorf("free the periodic work of this claimant: %w", err)
		}
		if err := conn.q.job.ReleaseClaimsOf(ctx, c.id); err != nil {
			return fmt.Errorf("free the claims of this claimant: %w", err)
		}
		return conn.q.claimant.DeleteClaimant(ctx, c.id)
	})
}

// found reports whether a query that returns one row found one.
//
// A query that finds nothing returns a pointer to a zero value together with
// [sql.ErrNoRows]. Only the error tells you whether the row exists; the pointer
// tells you nothing.
func found[T any](row *T, err error) (*T, bool, error) {
	switch {
	case err == nil:
		return row, true, nil
	case errors.Is(err, sql.ErrNoRows):
		return nil, false, nil
	default:
		return nil, false, err
	}
}

// kept turns the result of a write against a claim into an error. A write that
// matched no row means this claimant no longer holds the work.
func kept[T any](row *T, err error) error {
	if _, ok, err := found(row, err); err != nil {
		return err
	} else if !ok {
		return store.ErrClaimLost
	}
	return nil
}

// value reads an optional column, and gives the zero value for null.
func value[T any](o optional.Optional[T]) T {
	var zero T
	if !o.IsSet() || o.IsNil() {
		return zero
	}
	return o.Value()
}

// FencedStore returns a store whose write transactions commit only while this
// claimant still owns the queue.
func (c *claimant) FencedStore() store.Store {
	return &fencedStore{Store: c.store, claimant: c}
}

// A fencedStore writes through a store, and commits a write only while one
// claimant still owns the queue. Reads and the opening of a claimant pass
// through unchanged.
//
// The check runs after the work of a transaction and inside it. SQLite takes
// the write lock at the first write of a transaction, and a write needs a
// current snapshot, so no newer claimant commits between the check and the
// commit it guards.
type fencedStore struct {
	store.Store
	claimant *claimant
}

func (f *fencedStore) Write(ctx context.Context, p store.Partition, fn func(context.Context, store.WriteTx) error) error {
	return f.Store.Write(ctx, p, func(ctx context.Context, tx store.WriteTx) error {
		if err := fn(ctx, tx); err != nil {
			return err
		}
		return f.claimant.owns(ctx, tx.(*writeTx).conn)
	})
}

func (f *fencedStore) WriteSystem(ctx context.Context, fn func(context.Context, store.SystemWriteTx) error) error {
	return f.Store.WriteSystem(ctx, func(ctx context.Context, tx store.SystemWriteTx) error {
		if err := fn(ctx, tx); err != nil {
			return err
		}
		return f.claimant.owns(ctx, tx.(*systemTx).conn)
	})
}
