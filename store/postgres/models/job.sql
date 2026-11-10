-- name: InsertJob
INSERT INTO jobs (
    partition_id, type, subject_type, subject_id, payload,
    attempts, last_failed_at, last_failed_reason, run_after, claimed_by, created_at,
    unique_key
) VALUES (
    :partition_id, :type, :subject_type, :subject_id, :payload,
    :attempts, :last_failed_at, :last_failed_reason, :run_after, :claimed_by, :created_at,
    :unique_key
)
RETURNING *;

-- name: InsertDocumentChunkJobs
-- One job of one type for each chunk of a document, each holding its chunk as
-- the subject, in the order of the chunks.
INSERT INTO jobs (
    partition_id, type, subject_type, subject_id, payload,
    attempts, run_after, created_at
)
SELECT :partition_id, :type, :subject_type, c.id, :payload, 0, :created_at, :created_at
FROM chunks c
WHERE c.document_id = :document_id
ORDER BY c.idx;

-- name: InsertUniqueJob
-- Work the queue holds at most one of. A key that is there already keeps its
-- row, and an unclaimed row takes the earlier of the two times to run, so the
-- work that finds material brings forward the work that reads it.
INSERT INTO jobs (
    partition_id, type, subject_type, subject_id, payload,
    attempts, last_failed_at, last_failed_reason, run_after, claimed_by, created_at,
    unique_key
) VALUES (
    :partition_id, :type, :subject_type, :subject_id, :payload,
    0, NULL, NULL, :run_after, NULL, :created_at,
    :unique_key
)
ON CONFLICT (unique_key) WHERE unique_key IS NOT NULL DO UPDATE
SET run_after = least(jobs.run_after, excluded.run_after)
WHERE jobs.claimed_by IS NULL
RETURNING *;

-- name: ClaimJobs
-- Take up to a number of jobs that match the filter, oldest first.
--
-- The rows are locked as they are read, and a row another claimant holds the
-- lock on is passed over rather than waited for. Several claimants therefore
-- take disjoint sets of work in one pass, and none of them waits for another.
--
-- The update gives its rows back in the order it wrote them, which is its own,
-- so the claim reads them again in the order of their identity. A claim takes
-- the oldest work first, and the order it returns them in states that.
WITH claimed AS (
    UPDATE jobs SET claimed_by = :claimant_id
    WHERE id IN (
        SELECT id FROM jobs
        WHERE claimed_by IS NULL
          AND run_after <= :now
          --when :types.HasValues
          AND type = ANY(:types)
          --endwhen
          --when :partitions.HasValues
          AND partition_id IN (SELECT id FROM partitions WHERE key = ANY(:partitions))
          --endwhen
        ORDER BY id
        LIMIT :limit
        FOR UPDATE SKIP LOCKED
    )
    RETURNING *
)
SELECT * FROM claimed ORDER BY id;

-- name: SelectWaitingPartitions
-- The partitions after one that have a job which is due and not claimed, in the
-- order of their identity. Each partition is looked up through the index of the
-- jobs of a partition, and the lookup stops at the first job that is ready, so
-- a partition with a long queue costs no more than one with a short queue.
SELECT p.* FROM partitions p
WHERE p.id > :after
  AND EXISTS (
    SELECT 1 FROM jobs j
    WHERE j.partition_id = p.id
      AND j.claimed_by IS NULL
      AND j.run_after <= :now
      --when :types.HasValues
      AND j.type = ANY(:types)
      --endwhen
  )
ORDER BY p.id
LIMIT :limit;

-- name: ReleaseClaimsOf
UPDATE jobs SET claimed_by = NULL WHERE claimed_by = :claimant_id;

-- name: ReleaseClaimsOfAny
-- Free the claims of the claimants that are gone.
UPDATE jobs SET claimed_by = NULL WHERE claimed_by = ANY(:claimant_ids);

-- name: DeleteClaimedJob
DELETE FROM jobs WHERE id = :job_id AND claimed_by = :claimant_id
RETURNING *;

-- name: RetryClaimedJob
UPDATE jobs
SET claimed_by = NULL,
    attempts = attempts + 1,
    last_failed_at = :last_failed_at,
    last_failed_reason = :reason,
    run_after = :run_after
WHERE id = :job_id AND claimed_by = :claimant_id
RETURNING *;

-- name: ReleaseClaimedJob
-- Release the claim on one job that did not run. Its attempts, its last
-- failure and its time to run stay as they are.
UPDATE jobs SET claimed_by = NULL
WHERE id = :job_id AND claimed_by = :claimant_id
RETURNING *;

-- name: SelectJob
SELECT * FROM jobs WHERE id = :job_id;

-- name: CountJobsOfSubjects
-- How many jobs of one type name these records and are still in the queue.
SELECT count(*) FROM jobs
WHERE type = :type AND subject_type = :subject_type AND subject_id = ANY(:subject_ids);
