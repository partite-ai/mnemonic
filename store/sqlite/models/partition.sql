-- name: SelectPartitions
SELECT * FROM partitions
WHERE --<when :partition_ids.HasValues
  id IN (:partition_ids!)
--endwhen

-- name: SelectPartition
SELECT * FROM partitions WHERE id = :partition_id;

-- name: SelectPartitionByKey
SELECT id FROM partitions WHERE key = :key;

-- name: InsertPartition
-- Writes a partition. It returns no row when the store already holds that key,
-- which is how a create reports that it wrote nothing. A partition is written
-- with no scope: the application declares each one it wants.
INSERT INTO partitions (key) VALUES (:key)
ON CONFLICT (key) DO NOTHING
RETURNING id;

-- name: ListPartitions
-- One page of the partitions of a store. The cursor of a row is the key it is
-- ordered by, and the flag on the last row says whether any more follow.
SELECT
    p.*,
    :sort! AS __cursor,
    lead(p.id) OVER (ORDER BY :sort! :order!) IS NULL AS __last
FROM partitions p
WHERE 1 = 1
--when :cursor.HasValue
  AND :sort! :order!compare :cursor
--endwhen
ORDER BY :sort! :order!
--when :limit.HasValue
LIMIT :limit
--endwhen
;

-- name: CountPartitions
SELECT count(*) FROM partitions;

-- name: DeletePartition
-- Every record of a partition goes with it, through the keys that name it.
DELETE FROM partitions WHERE key = :key RETURNING id;

-- name: DeleteFailedJobsOfPartition
-- The failed table holds no foreign key, so the work a partition gave up on is
-- removed with the partition rather than by it.
DELETE FROM failed_jobs WHERE partition_id = :partition_id;

-- name: DeleteObservationArchiveOfPartition
-- The archive holds no foreign key, so the states a partition kept are removed
-- with the partition rather than by it.
DELETE FROM observation_archive WHERE partition_id = :partition_id;
