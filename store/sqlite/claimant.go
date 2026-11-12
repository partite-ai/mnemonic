package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/partite-ai/modelg"
	"github.com/partite-ai/optional"

	"github.com/partite-ai/mnemonic/store"
	"github.com/partite-ai/mnemonic/store/sqlite/models"
)

// A claimant owns a set of claims on the queue.
//
// A store can have as many claimants as the application opens, and each one
// runs only the work it claimed. The claim is a column on the job, so two
// claimants never take the same work.
//
// SQLite is embedded and has no session another connection can ask about, so a
// claim outlives the process that took it: a crash leaves its claims behind and
// nothing frees them. One process writes one SQLite database, so call
// [Store.ReleaseAllClaims] at startup. [Store.ListClaimedJobs] shows them
// first, if you want to look.
type claimant struct {
	store *Store
	id    int64

	// closed takes this claimant off the store's count, once.
	closed sync.Once
}

// Claimant opens an owner of claims.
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
	s.claimantsMu.Lock()
	s.claimants++
	s.claimantsMu.Unlock()
	return &claimant{store: s, id: id}, nil
}

// Claim takes the jobs in one transaction, so a failed claim takes nothing.
func (c *claimant) Claim(ctx context.Context, f store.ClaimFilter, n int) ([]store.Job, error) {
	var jobs []store.Job
	err := c.store.write(ctx, func(ctx context.Context, conn *conn) error {
		var err error
		jobs, err = claimJobs(ctx, conn, c.id, stamp(time.Now()), f, n)
		return err
	})
	if err != nil {
		return nil, err
	}
	return jobs, nil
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
	return jobsFrom(ctx, conn, rows)
}

// waitingPartitions returns the partitions that have work ready to be claimed.
func (c *conn) waitingPartitions(ctx context.Context, types []store.JobType, now time.Time, after int64, limit int) ([]store.WaitingPartition, error) {
	var names modelg.InValues
	for _, t := range types {
		names = append(names, string(t))
	}
	rows, err := c.q.job.SelectWaitingPartitions(ctx, after, stamp(now), names, limit)
	if err != nil {
		return nil, fmt.Errorf("read the partitions with work waiting: %w", err)
	}
	out := make([]store.WaitingPartition, len(rows))
	for i, r := range rows {
		out[i] = store.WaitingPartition{Partition: store.Partition(r.Key), Position: r.ID}
	}
	return out, nil
}

// jobsFrom turns job rows into what a caller reads, each with its partition
// key.
func jobsFrom(ctx context.Context, conn *conn, rows []*models.Job) ([]store.Job, error) {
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
			Subject:      store.JobSubject{Type: store.RecordType(r.SubjectType), ID: r.SubjectID},
			Payload:      r.Payload,
			Attempts:     int(r.Attempts),
			LastFailedAt: value(r.LastFailedAt),
			CreatedAt:    r.CreatedAt,
		}
	}
	return out, nil
}

func (c *conn) recordCounts(ctx context.Context) ([]store.RecordCount, error) {
	rows, err := c.q.partition.SelectRecordCounts(ctx)
	if err != nil {
		return nil, fmt.Errorf("count the records of the partitions: %w", err)
	}
	out := make([]store.RecordCount, len(rows))
	for i, r := range rows {
		out[i] = store.RecordCount{Partition: store.Partition(r.Key), Records: r.Records}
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

// Close frees the claims this claimant holds and forgets it.
func (c *claimant) Close(ctx context.Context) error {
	defer c.closed.Do(func() {
		c.store.claimantsMu.Lock()
		c.store.claimants--
		c.store.claimantsMu.Unlock()
	})
	return c.store.write(ctx, func(ctx context.Context, conn *conn) error {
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

// FencedStore returns the store. Nothing can take a claim away from a claimant
// here, so no write needs a guard: a claim stands until its claimant releases
// it, and a dead process releases nothing.
func (c *claimant) FencedStore() store.Store { return c.store }

// ReleaseAllClaims frees every claim in the store, whoever took it, and returns
// how many it freed. The claimants are forgotten too.
//
// A claim outlives the process that took it, so claims from a dead process
// stand until something frees them. One process writes one SQLite database, so
// call this at startup to make the previous process's work claimable again.
//
// It fails, and frees nothing, while this store holds an open claimant. Every
// claim there is would go, this process would take its own work away, and the
// claimant it opened would then hold a row that this call removed. Call it
// before the first [Store.Claimant] and after the last close.
func (s *Store) ReleaseAllClaims(ctx context.Context) (int, error) {
	s.claimantsMu.Lock()
	defer s.claimantsMu.Unlock()
	if s.claimants > 0 {
		return 0, fmt.Errorf("free the claims of the store: %d claimants are open", s.claimants)
	}
	var n int
	err := s.write(ctx, func(ctx context.Context, c *conn) error {
		rows, err := c.q.job.ReleaseAllClaims(ctx)
		if err != nil {
			return fmt.Errorf("free the claims of the store: %w", err)
		}
		n = len(rows)
		return c.q.claimant.DeleteClaimants(ctx)
	})
	return n, err
}

// ListClaimedJobs returns every job the store holds a claim on, oldest first.
//
// An application reads it before [Store.ReleaseAllClaims] to see what the
// process that died was running.
func (s *Store) ListClaimedJobs(ctx context.Context) ([]store.Job, error) {
	var out []store.Job
	err := s.read(ctx, func(ctx context.Context, c *conn) error {
		rows, err := c.q.job.SelectClaimedJobs(ctx)
		if err != nil {
			return fmt.Errorf("read the claimed jobs of the store: %w", err)
		}
		out, err = jobsFrom(ctx, c, rows)
		return err
	})
	return out, err
}
