-- name: InsertExtractionRun
INSERT INTO extraction_runs (
    partition_id, kind, started_at, finished_at, error,
    scopes, chunks, background, facts, rows, conflicts, merged,
    calls, input_tokens, cached_tokens, output_tokens
) VALUES (
    :partition_id, :kind, :started_at, :finished_at, :error,
    :scopes, :chunks, :background, :facts, :rows, :conflicts, :merged,
    :calls, :input_tokens, :cached_tokens, :output_tokens
)
RETURNING *;

-- name: TrimExtractionRuns
-- The runs of one partition above the number a store keeps. A batch belongs to
-- no one scope, so the partition is what holds the history.
DELETE FROM extraction_runs
WHERE partition_id = :partition_id AND id NOT IN (
    SELECT id FROM extraction_runs WHERE partition_id = :partition_id
    ORDER BY id DESC LIMIT :cap
);

-- name: ListExtractionRuns
SELECT
    r.*,
    :sort! AS __cursor,
    lead(r.id) OVER (ORDER BY :sort! :order!) IS NULL AS __last
FROM extraction_runs r
WHERE r.partition_id = :partition_id
--when :cursor.HasValue
  AND :sort! :order!compare :cursor
--endwhen
--when :kind.HasValue
  AND r.kind = :kind
--endwhen
--when :from.HasValue
  AND r.started_at >= :from
--endwhen
--when :before.HasValue
  AND r.started_at < :before
--endwhen
ORDER BY :sort! :order!
--when :limit.HasValue
LIMIT :limit
--endwhen
;

-- name: CountExtractionRuns
SELECT count(*) FROM extraction_runs r
WHERE r.partition_id = :partition_id
--when :kind.HasValue
  AND r.kind = :kind
--endwhen
--when :from.HasValue
  AND r.started_at >= :from
--endwhen
--when :before.HasValue
  AND r.started_at < :before
--endwhen
;
