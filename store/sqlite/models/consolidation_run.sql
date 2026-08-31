-- name: InsertConsolidationRun
INSERT INTO consolidation_runs (
    partition_id, scope_id, scope_tag_key, scope_tag_value, class,
    started_at, finished_at, error,
    facts, refused, unassigned, duplicates, restored, failed,
    rebuilt, archived, stale,
    created, updated, deleted, merged, split,
    batches, calls, waves, open_batches, open_facts, oversized,
    wave_ns, open_ns, contend_ns, split_ns, embed_ns,
    input_tokens, cached_tokens, output_tokens, tokens
) VALUES (
    :partition_id, :scope_id, :scope_tag_key, :scope_tag_value, :class,
    :started_at, :finished_at, :error,
    :facts, :refused, :unassigned, :duplicates, :restored, :failed,
    :rebuilt, :archived, :stale,
    :created, :updated, :deleted, :merged, :split,
    :batches, :calls, :waves, :open_batches, :open_facts, :oversized,
    :wave_ns, :open_ns, :contend_ns, :split_ns, :embed_ns,
    :input_tokens, :cached_tokens, :output_tokens, :tokens
)
RETURNING *;

-- name: TrimConsolidationRuns
-- The runs of one group above the number a store keeps. The newest are kept,
-- so a group that is consolidated often holds the same stretch of history as
-- one that is not.
DELETE FROM consolidation_runs
WHERE scope_id = :scope_id AND class = :class
  AND scope_tag_key = :key AND scope_tag_value = :value
  AND id NOT IN (
    SELECT id FROM consolidation_runs
    WHERE scope_id = :scope_id AND class = :class
      AND scope_tag_key = :key AND scope_tag_value = :value
    ORDER BY id DESC LIMIT :cap
);

-- name: ListConsolidationRuns
SELECT
    r.*,
    :sort! AS __cursor,
    lead(r.id) OVER (ORDER BY :sort! :order!) IS NULL AS __last
FROM consolidation_runs r
WHERE r.partition_id = :partition_id
--when :cursor.HasValue
  AND :sort! :order!compare :cursor
--endwhen
--when :scope_id.HasValue
  AND r.scope_id = :scope_id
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

-- name: CountConsolidationRuns
SELECT count(*) FROM consolidation_runs r
WHERE r.partition_id = :partition_id
--when :scope_id.HasValue
  AND r.scope_id = :scope_id
--endwhen
--when :from.HasValue
  AND r.started_at >= :from
--endwhen
--when :before.HasValue
  AND r.started_at < :before
--endwhen
;
