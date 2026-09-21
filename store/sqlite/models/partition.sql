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
-- Interns the key of a partition. It returns no row when the store already
-- holds that key, which is how the insert reports that it wrote nothing.
INSERT INTO partitions (key) VALUES (:key)
ON CONFLICT (key) DO NOTHING
RETURNING id;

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
