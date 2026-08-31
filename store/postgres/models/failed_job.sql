-- name: AbandonJob
-- Every column of the job goes with it, so a job put back in the queue is the
-- job that was abandoned.
INSERT INTO failed_jobs (
    id, partition_id, type, subject_type, subject_id, payload,
    attempts, last_failed_at, last_failed_reason, run_after, claimed_by, created_at,
    unique_key, reason, failed_at
)
SELECT id, partition_id, type, subject_type, subject_id, payload,
       attempts, last_failed_at, last_failed_reason, run_after, claimed_by, created_at,
       unique_key, :reason, :failed_at
FROM jobs
WHERE id = :job_id AND claimed_by = :claimant_id
RETURNING *;

-- name: ListFailedJobs
-- One page of the jobs that were abandoned. The cursor of a row is the value
-- the list is ordered by, and the flag on the last row of the page says
-- whether the query held any more.
SELECT
    f.*,
    pt.key AS partition_key,
    :sort! AS __cursor,
    lead(f.id) OVER (ORDER BY :sort! :order!) IS NULL AS __last
FROM failed_jobs f
JOIN partitions pt ON pt.id = f.partition_id
WHERE 1 = 1
--when :cursor.HasValue
  AND :sort! :order!compare :cursor
--endwhen
--when :job_type.HasValue
  AND f.type = :job_type
--endwhen
--when :partition.HasValue
  AND pt.key = :partition
--endwhen
ORDER BY :sort! :order!
--when :limit.HasValue
LIMIT :limit
--endwhen
;

-- name: CountFailedJobs
-- How many abandoned jobs the search matches, over every page.
SELECT count(*) FROM failed_jobs f
JOIN partitions pt ON pt.id = f.partition_id
WHERE 1 = 1
--when :job_type.HasValue
  AND f.type = :job_type
--endwhen
--when :partition.HasValue
  AND pt.key = :partition
--endwhen
;

-- name: SelectFailedJob
SELECT * FROM failed_jobs WHERE id = :job_id;

-- name: RequeueFailedJobs
-- A job goes back with the identity, the subject, the payload, the time it was
-- created and the unique key it had. It is claimable at :run_after, no claimant
-- holds it, and it holds no attempt and no failure, as a job just queued does.
--
-- A unique key that the queue holds again already fails the statement, and
-- no job is written.
INSERT INTO jobs (
    id, partition_id, type, subject_type, subject_id, payload,
    attempts, last_failed_at, last_failed_reason, run_after, claimed_by, created_at,
    unique_key
)
SELECT id, partition_id, type, subject_type, subject_id, payload,
       0, NULL, NULL, :run_after, NULL, created_at,
       unique_key
FROM failed_jobs
WHERE --<when :job_ids.HasValues
  id = ANY(:job_ids)
--endwhen

-- name: DeleteFailedJobs
DELETE FROM failed_jobs
WHERE --<when :job_ids.HasValues
  id = ANY(:job_ids)
--endwhen
