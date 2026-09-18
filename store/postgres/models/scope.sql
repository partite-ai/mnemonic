-- name: SelectScopes
-- The columns are named because the row holds the lexemes of the search as
-- well, which nothing outside the search reads.
SELECT id, partition_id, kind, key, value, match_prefix, extraction_instructions,
       consolidation_instructions, extraction_model, consolidation_model,
       ingest_watermark, backfill_position, labels, name, description,
       extraction_enabled, consolidation_enabled, created_at, updated_at
FROM scopes WHERE partition_id = :partition_id ORDER BY id;

-- name: SelectScope
SELECT id, partition_id, kind, key, value, match_prefix, extraction_instructions,
       consolidation_instructions, extraction_model, consolidation_model,
       ingest_watermark, backfill_position, labels, name, description,
       extraction_enabled, consolidation_enabled, created_at, updated_at
FROM scopes WHERE id = :scope_id AND partition_id = :partition_id;

-- name: InsertScope
INSERT INTO scopes (partition_id, kind, key, value, match_prefix, name, description,
                    extraction_instructions, consolidation_instructions,
                    extraction_model, consolidation_model, labels,
                    extraction_enabled, consolidation_enabled,
                    ingest_watermark, created_at, updated_at)
VALUES (:partition_id, :kind, :key, :value, :match_prefix, :name, :description,
        :extraction_instructions, :consolidation_instructions,
        :extraction_model, :consolidation_model, :labels,
        :extraction_enabled, :consolidation_enabled,
        :ingest_watermark, :created_at, :updated_at)
RETURNING id, partition_id, kind, key, value, match_prefix, extraction_instructions,
       consolidation_instructions, extraction_model, consolidation_model,
       ingest_watermark, backfill_position, labels, name, description,
       extraction_enabled, consolidation_enabled, created_at, updated_at;

-- name: UpdateScope
-- What an application writes on a scope. The fields it leaves out stay as they
-- are, and the kind, the key, the value, the backfill and the time it was
-- created are not here to write: the model holds them immutable, so they are
-- absent from the parameters this takes.
UPDATE scopes SET updated_at = :updated_at
--when :name.IsSet
    , name = :name
--endwhen
--when :description.IsSet
    , description = :description
--endwhen
--when :extraction_instructions.IsSet
    , extraction_instructions = :extraction_instructions
--endwhen
--when :consolidation_instructions.IsSet
    , consolidation_instructions = :consolidation_instructions
--endwhen
--when :labels.IsSet
    , labels = :labels
--endwhen
--when :extraction_model.IsSet
    , extraction_model = :extraction_model
--endwhen
--when :consolidation_model.IsSet
    , consolidation_model = :consolidation_model
--endwhen
--when :match.IsSet
    , match_prefix = :match
--endwhen
--when :extraction_enabled.IsSet
    , extraction_enabled = :extraction_enabled
--endwhen
--when :consolidation_enabled.IsSet
    , consolidation_enabled = :consolidation_enabled
--endwhen
WHERE id = :scope_id AND partition_id = :partition_id
RETURNING id, partition_id, kind, key, value, match_prefix, extraction_instructions,
       consolidation_instructions, extraction_model, consolidation_model,
       ingest_watermark, backfill_position, labels, name, description,
       extraction_enabled, consolidation_enabled, created_at, updated_at;

-- name: ListScopes
-- One page of the scopes of a partition. The cursor of a row is the value the
-- list is ordered by, and the flag on the last row of the page says whether the
-- query held any more: the window runs over the rows the filter allows, which
-- the database reads before it takes the page.
SELECT
    s.id, s.partition_id, s.kind, s.key, s.value, s.match_prefix,
    s.extraction_instructions, s.consolidation_instructions, s.ingest_watermark,
    s.backfill_position, s.labels, s.name, s.description,
    s.extraction_enabled, s.consolidation_enabled,
    s.created_at, s.updated_at,
    :sort! AS __cursor,
    lead(s.id) OVER (ORDER BY :sort! :order!) IS NULL AS __last
FROM scopes s
WHERE s.partition_id = :partition_id
--when :cursor.HasValue
  AND :sort! :order!compare :cursor
--endwhen
--when :search.HasValue
  AND s.search @@ (:search)::tsquery
--endwhen
ORDER BY :sort! :order!
--when :limit.HasValue
LIMIT :limit
--endwhen
;

-- name: CountScopes
-- How many scopes the search matches, over every page.
SELECT count(*) FROM scopes s
WHERE s.partition_id = :partition_id
--when :search.HasValue
  AND s.search @@ (:search)::tsquery
--endwhen
;

-- name: DeleteScope
DELETE FROM scopes WHERE id = :scope_id AND partition_id = :partition_id;

-- name: DeleteScopeObservations
-- The observations of one scope. Their facts go with them through the rows
-- that hold an observation to its facts.
DELETE FROM observations WHERE scope_id = :scope_id;

-- name: DeleteScopeMergeJobs
-- The merge jobs that hold a conflict of a fact of one scope. A merge job reads
-- the facts of one scope, so each of these reads only facts the clear removes.
-- It runs before the facts go, because the conflicts go with them.
DELETE FROM jobs
WHERE id IN (
    SELECT xc.job_id FROM extraction_conflict xc
    JOIN facts f ON f.id = xc.fact_id
    WHERE f.scope_id = :scope_id AND xc.job_id IS NOT NULL
);

-- name: DeleteScopeExtractionJobs
-- The extraction jobs that hold a chunk that waits for one scope. A job that
-- also holds the chunks of another scope goes as well, and the rows of that
-- scope return to the pending set, so a planner writes their work again.
DELETE FROM jobs
WHERE id IN (
    SELECT job_id FROM pending_extraction
    WHERE scope_id = :scope_id AND job_id IS NOT NULL
);

-- name: DeleteScopePendingExtraction
DELETE FROM pending_extraction WHERE scope_id = :scope_id;

-- name: DeleteScopeFacts
-- The facts that extraction took from chunks. A fact an application wrote has
-- no chunk and stays: clearing a scope is what a backfill undoes, and a
-- backfill reads documents, so it could never write that fact again.
DELETE FROM facts WHERE scope_id = :scope_id AND chunk_id IS NOT NULL;

-- name: ResetBackfill
-- A clear returns the backfill to its start and stamps the content the
-- partition holds at the clear, so the backfill that follows reads what came
-- before it and ingest covers what comes after.
UPDATE scopes SET ingest_watermark = :watermark, backfill_position = 0
WHERE id = :scope_id AND partition_id = :partition_id;

-- name: CompleteBackfill
-- The backfill of a scope that extracts has queued everything up to its
-- watermark.
UPDATE scopes SET backfill_position = ingest_watermark
WHERE id = :scope_id AND partition_id = :partition_id AND extraction_enabled;

-- name: PSpace
SELECT id FROM scopes WHERE search @@ :search ::tsquery;
