-- name: NextClaimantID
-- The identity that a claimant takes, read before its row is written.
--
-- A claimant locks its identity and then writes its row. A row that appeared
-- first would read as the row of a claimant that is gone until the lock
-- followed it, and a sweep in that moment would forget a claimant that is
-- alive.
SELECT nextval(pg_get_serial_sequence('claimants', 'id')) AS id;

-- name: InsertClaimant
-- The row of a claimant, under the identity it locked.
INSERT INTO claimants (id, opened_at) VALUES (:claimant_id, :opened_at)
RETURNING *;

-- name: HoldClaimant
-- Takes the lock that says a claimant is alive, on the connection that runs it.
--
-- The lock belongs to the session, so it stands for as long as that connection
-- is open and PostgreSQL releases it the moment the connection closes. A
-- process that stopped therefore frees its lock at once, and a process that is
-- paused holds it however long the pause lasts.
--
-- The key names the table as well as the identity, so two installations that
-- share one database never read each other's claimants.
SELECT pg_advisory_lock(
    'claimants'::regclass::oid::int,
    (:claimant_id)::int);

-- name: ReleaseClaimant
-- Releases that lock, which a claimant does as it closes.
SELECT pg_advisory_unlock(
    'claimants'::regclass::oid::int,
    (:claimant_id)::int);

-- name: SelectAbandonedClaimants
-- The claimants that are gone: the ones whose identity this transaction can
-- lock, because a claimant holds the lock on its own identity for as long as
-- its process lives.
--
-- The lock is one of the transaction, so a sweep that ends releases every lock
-- it took, whether it wrote anything or not.
--
-- It reads the claimants table, which holds one row for each node, so its cost
-- follows the number of nodes and not the number of jobs.
SELECT c.id FROM claimants c
WHERE pg_try_advisory_xact_lock(
    'claimants'::regclass::oid::int,
    c.id::int)
ORDER BY c.id;

-- name: SelectClaimant
-- The row of one claimant, held against a removal until this transaction ends.
--
-- A write that is fenced against a claimant reads it last. The lock makes a
-- sweep that would forget the claimant wait for the commit, so a write that
-- reads the row commits, and a write whose claimant a sweep already forgot
-- finds no row and commits nothing.
SELECT * FROM claimants WHERE id = :claimant_id FOR SHARE;

-- name: DeleteClaimants
DELETE FROM claimants WHERE id = ANY(:claimant_ids);

-- name: DeleteClaimant
DELETE FROM claimants WHERE id = :claimant_id;
