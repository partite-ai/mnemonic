package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mnemonic/store"
	"github.com/partite-ai/mnemonic/store/postgres/models"
)

// A claimant owns a set of claims on the queue.
//
// A store holds as many claimants as an application opens, and each one takes
// the work it claimed and no other. A claim locks the rows it reads and passes
// over the rows another claimant holds, so two claimants take disjoint work in
// one pass and neither waits for the other. Nothing here returns
// [store.ErrClaimLost] on a claim it no longer holds.
//
// A claimant holds a lock on its own identity, on a connection of its own, for
// as long as it lives. PostgreSQL releases a lock of a session the moment that
// connection closes, so the lock of a process that stopped is free at once and
// the lock of a process that is paused stands however long the pause lasts. A
// claim that comes back short sweeps for the claimants whose lock is free, and
// frees the work they held.
type claimant struct {
	store *Store
	id    int64

	// conn is the connection that holds the lock. The claimant keeps it for as
	// long as it lives, and releasing it is what says the claimant is gone.
	conn Connection

	// mu guards conn, because Close can run beside the work of any pool.
	mu sync.Mutex
}

// Claimant opens an owner of claims.
//
// It reads an identity, takes the lock on it, and then writes the row. A row
// that appeared first would read as the row of a claimant that is gone until
// the lock followed it, and a sweep in that moment would forget a claimant that
// is alive.
func (s *Store) Claimant(ctx context.Context) (store.Claimant, error) {
	lockConn, err := s.db.Acquire(ctx)
	if err != nil {
		return nil, fmt.Errorf("open claimant: hold a connection: %w", err)
	}
	// The identity and the lock are read on the connection that holds the lock,
	// because a lock of a session belongs to the connection that takes it.
	queries := models.NewClaimantQueries(lockConn)
	id, err := queries.NextClaimantID(ctx)
	if err != nil {
		lockConn.Release()
		return nil, fmt.Errorf("open claimant: read an identity: %w", err)
	}
	if err := queries.HoldClaimant(ctx, id); err != nil {
		lockConn.Release()
		return nil, fmt.Errorf("open claimant: take the lock of %d: %w", id, err)
	}
	if err := s.write(ctx, func(ctx context.Context, c *conn) error {
		_, err := c.q.claimant.InsertClaimant(ctx, id, stamp(time.Now()))
		return err
	}); err != nil {
		queries.ReleaseClaimant(context.WithoutCancel(ctx), id)
		lockConn.Release()
		return nil, fmt.Errorf("open claimant: %w", err)
	}
	return &claimant{store: s, id: id, conn: lockConn}, nil
}

// sweep frees the work of every claimant that is gone, inside the transaction
// of a claim. A claim that comes back short runs it, so the cost falls on a
// pool with room to take more work.
func (c *claimant) sweep(ctx context.Context, conn *conn) error {
	ids, err := conn.q.claimant.SelectAbandonedClaimants(ctx)
	if err != nil {
		return fmt.Errorf("read the claimants that are gone: %w", err)
	}
	if len(ids) == 0 {
		return nil
	}
	gone := inValues(ids)
	if err := conn.q.job.ReleaseClaimsOfAny(ctx, gone); err != nil {
		return fmt.Errorf("free the claims of a claimant that is gone: %w", err)
	}
	if err := conn.q.claimant.DeleteClaimants(ctx, gone); err != nil {
		return fmt.Errorf("forget a claimant that is gone: %w", err)
	}
	return nil
}

// holds reports whether this claimant is still open. It writes nothing.
//
// A claimant that is gone has no claim: closing removes its row and frees
// what it held, and so does a sweep over the claimants of a process that
// stopped. A write that is fenced against it therefore commits only while the
// row stands.
func (c *claimant) holds(ctx context.Context, conn *conn) error {
	_, ok, err := found(conn.q.claimant.SelectClaimant(ctx, c.id))
	if err != nil {
		return fmt.Errorf("read the claimant of a write: %w", err)
	}
	if !ok {
		return store.ErrClaimLost
	}
	return nil
}

// Claim takes the jobs in one transaction, so a failed claim takes nothing.
//
// It returns [store.ErrClaimLost] once this claimant is gone. A sweep forgets a
// claimant whose lock connection closed, as it does when the database restarts,
// and a claim under that identity would name a row that is no longer there.
func (c *claimant) Claim(ctx context.Context, f store.ClaimFilter, n int) ([]store.Job, error) {
	var jobs []store.Job
	err := c.store.write(ctx, func(ctx context.Context, conn *conn) error {
		if err := c.holds(ctx, conn); err != nil {
			return err
		}
		var err error
		if jobs, err = claimJobs(ctx, conn, c.id, stamp(time.Now()), f, n); err != nil {
			return err
		}
		// A claim that came back short has room to take more work, so it looks
		// for the claimants that are gone and frees what they held. The next
		// claim takes it.
		if len(jobs) < n {
			return c.sweep(ctx, conn)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return jobs, nil
}

// claimJobs claims up to n jobs that match the filter for one claimant.
func claimJobs(ctx context.Context, conn *conn, claimant int64, now time.Time, f store.ClaimFilter, n int) ([]store.Job, error) {
	rows, err := conn.q.job.ClaimJobs(ctx, claimant, now,
		inStrings(f.Types), inStrings(f.Partitions), n)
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
			Subject:      store.JobSubject{Type: store.RecordType(r.SubjectType), ID: r.SubjectID},
			Payload:      r.Payload,
			Attempts:     int(r.Attempts),
			LastFailedAt: value(r.LastFailedAt),
			CreatedAt:    r.CreatedAt,
		}
	}
	return out, nil
}

// waitingPartitions returns the partitions that have work ready to be claimed.
func (c *conn) waitingPartitions(ctx context.Context, types []store.JobType, now time.Time, after int64, limit int) ([]store.WaitingPartition, error) {
	rows, err := c.q.job.SelectWaitingPartitions(ctx, after, stamp(now), inStrings(types), limit)
	if err != nil {
		return nil, fmt.Errorf("read the partitions with work waiting: %w", err)
	}
	out := make([]store.WaitingPartition, len(rows))
	for i, r := range rows {
		out[i] = store.WaitingPartition{Partition: store.Partition(r.Key), Position: r.ID}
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
	var ids models.IDs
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

// Close frees the claims this claimant holds, forgets it, and gives up the lock
// on its identity. It releases the connection that held the lock whether the
// write succeeded or not, so a claimant that closes never keeps one.
func (c *claimant) Close(ctx context.Context) error {
	defer c.release(ctx)
	return c.store.write(ctx, func(ctx context.Context, conn *conn) error {
		if err := conn.q.job.ReleaseClaimsOf(ctx, c.id); err != nil {
			return fmt.Errorf("free the claims of this claimant: %w", err)
		}
		return conn.q.claimant.DeleteClaimant(ctx, c.id)
	})
}

// release gives up the lock on the identity of this claimant and gives its
// connection back. A claimant that has released holds nothing, and a sweep
// frees the work it still held.
func (c *claimant) release(ctx context.Context) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == nil {
		return
	}
	ctx = context.WithoutCancel(ctx)
	models.NewClaimantQueries(c.conn).ReleaseClaimant(ctx, c.id)
	c.conn.Release()
	c.conn = nil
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
// claimant still holds its claims.
func (c *claimant) FencedStore() store.Store {
	return &fencedStore{Store: c.store, claimant: c}
}

// A fencedStore writes through a store, and commits a write only while one
// claimant still holds its claims. Reads and the opening of a claimant pass
// through unchanged.
//
// The check runs after the work of a transaction and inside it. It reads the
// row of the claimant, which a close and a sweep remove, so a write commits
// only while that row stands and what a claimant that is gone wrote never
// lands.
type fencedStore struct {
	store.Store
	claimant *claimant
}

func (f *fencedStore) Write(ctx context.Context, p store.Partition, fn func(context.Context, store.WriteTx) error) error {
	return f.Store.Write(ctx, p, func(ctx context.Context, tx store.WriteTx) error {
		if err := fn(ctx, tx); err != nil {
			return err
		}
		return f.claimant.holds(ctx, tx.(*writeTx).conn)
	})
}

func (f *fencedStore) WriteSystem(ctx context.Context, fn func(context.Context, store.SystemWriteTx) error) error {
	return f.Store.WriteSystem(ctx, func(ctx context.Context, tx store.SystemWriteTx) error {
		if err := fn(ctx, tx); err != nil {
			return err
		}
		return f.claimant.holds(ctx, tx.(*systemTx).conn)
	})
}
