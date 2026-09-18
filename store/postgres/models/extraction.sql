-- name: InsertDocumentPendingExtraction
-- Every chunk of one document waits for the extraction of each enabled scope
-- that selects the document. A sliced scope selects a document that holds a tag
-- with its key. An unsliced scope selects a document that holds a tag that
-- starts with its match prefix, and one whose match prefix is empty selects
-- every document. A row that is there already stands.
INSERT INTO pending_extraction (chunk_id, scope_id, created_at)
SELECT c.id, s.id, :created_at
FROM documents d
JOIN scopes s ON s.partition_id = d.partition_id AND s.extraction_enabled
JOIN chunks c ON c.document_id = d.id
WHERE d.id = :document_id
  AND CASE WHEN s.kind = :unsliced
           THEN s.match_prefix = ''
                OR EXISTS (SELECT 1 FROM document_tags t
                           WHERE t.document_id = d.id
                             AND substr(t.key || ':' || t.value, 1, length(s.match_prefix))
                                 = s.match_prefix)
           ELSE EXISTS (SELECT 1 FROM document_tags t
                        WHERE t.document_id = d.id AND t.key = s.key)
      END
ON CONFLICT DO NOTHING;

-- name: InsertBackfillPendingExtraction
-- Every chunk of the documents that the backfill of one scope covers waits for
-- the extraction of that scope. Those are the documents above the backfill
-- position and above after, and at or below the ingest watermark, that the
-- scope selects in the way of InsertDocumentPendingExtraction. A scope that is
-- not enabled selects none. A row that is there already stands.
INSERT INTO pending_extraction (chunk_id, scope_id, created_at)
SELECT c.id, s.id, :created_at
FROM scopes s
JOIN documents d ON d.partition_id = s.partition_id
                AND d.id > greatest(s.backfill_position, :after)
                AND d.id <= s.ingest_watermark
JOIN chunks c ON c.document_id = d.id
WHERE s.id = :scope_id AND s.partition_id = :partition_id AND s.extraction_enabled
  AND CASE WHEN s.kind = :unsliced
           THEN s.match_prefix = ''
                OR EXISTS (SELECT 1 FROM document_tags t
                           WHERE t.document_id = d.id
                             AND substr(t.key || ':' || t.value, 1, length(s.match_prefix))
                                 = s.match_prefix)
           ELSE EXISTS (SELECT 1 FROM document_tags t
                        WHERE t.document_id = d.id AND t.key = s.key)
      END
ON CONFLICT DO NOTHING;

-- name: DeletePendingExtraction
-- The row of each chunk named for each scope named.
DELETE FROM pending_extraction
WHERE chunk_id = ANY(:chunk_ids) AND scope_id = ANY(:scope_ids);

-- name: AssignExtractionBatches
-- Puts the rows that wait and that no job holds into batches, and writes the key
-- of its batch on each row.
--
-- calls gives each scope the call it shares: the scopes of one partition that
-- hold the same instructions and the same vocabulary share one, named by the
-- lowest id among them. A vocabulary that holds nothing is one value however it
-- was written.
--
-- waiting is the rows that no job holds, in the order a batch reads them.
--
-- groups is one entry for each chunk and call: the scopes of that call that
-- wait for the chunk. read_at is the place of the entry in the order it was
-- read.
--
-- runs puts the entries of one partition, of one conversation or of one
-- document that belongs to no conversation, and of one set of scopes, in the
-- order they were said, with the entry before each one.
--
-- steps numbers every entry, run after run in the order each run was first
-- read, and states whether an entry follows the one before it with nothing
-- between. An entry follows if its chunk is the next chunk of the same
-- document, or if it is the first chunk of the document straight after in the
-- conversation and the chunk before is the last chunk of its own document.
--
-- walk goes through the steps in order and opens a batch at a step that does
-- not follow the one before, and where the open batch has met its budget of
-- chunks or of tokens. head is the step that opened the batch.
--
-- kept is the steps of the batches, and assigned is their rows, each with the
-- key of its batch, which names the first chunk and the scopes of the batch.
WITH RECURSIVE
calls AS MATERIALIZED (
    SELECT id AS scope_id,
           min(id) OVER (
               PARTITION BY partition_id, extraction_instructions, extraction_model,
                   CASE WHEN labels::text IN ('', '[]', 'null') THEN ''
                        ELSE labels::text END
           ) AS call_id
    FROM scopes
    WHERE extraction_enabled
),
waiting AS MATERIALIZED (
    SELECT p.chunk_id, p.scope_id, k.call_id, c.document_id, c.idx, c.tokens,
           d.partition_id, d.conversation, d.sequence
    FROM pending_extraction p
    JOIN calls k ON k.scope_id = p.scope_id
    JOIN chunks c ON c.id = p.chunk_id
    JOIN documents d ON d.id = c.document_id
    WHERE p.job_id IS NULL
),
groups AS MATERIALIZED (
    SELECT chunk_id, call_id, document_id, idx, tokens, partition_id, conversation, sequence,
           CASE WHEN conversation = '' THEN document_id ELSE 0 END AS lone,
           string_agg(scope_id::text, ',' ORDER BY scope_id) AS scopes,
           row_number() OVER (
               ORDER BY partition_id, conversation, sequence, document_id, idx, call_id
           ) AS read_at
    FROM waiting
    GROUP BY chunk_id, call_id, document_id, idx, tokens, partition_id, conversation, sequence
),
runs AS MATERIALIZED (
    SELECT g.*,
           min(read_at) OVER (PARTITION BY partition_id, lone, conversation, scopes) AS run_at,
           lag(document_id) OVER run AS prev_document,
           lag(idx) OVER run AS prev_idx,
           lag(sequence) OVER run AS prev_sequence
    FROM groups g
    WINDOW run AS (
        PARTITION BY partition_id, lone, conversation, scopes
        ORDER BY sequence, document_id, idx
    )
),
steps AS MATERIALIZED (
    SELECT r.chunk_id, r.call_id, r.scopes, r.tokens,
           row_number() OVER (ORDER BY r.run_at, r.sequence, r.document_id, r.idx) AS step,
           CASE
               WHEN r.prev_document IS NULL THEN false
               WHEN r.prev_document = r.document_id THEN r.idx = r.prev_idx + 1
               ELSE r.idx = 0
                   AND NOT EXISTS (
                       SELECT 1 FROM chunks later
                       WHERE later.document_id = r.prev_document AND later.idx > r.prev_idx
                   )
                   AND NOT EXISTS (
                       SELECT 1 FROM documents m
                       WHERE m.partition_id = r.partition_id
                         AND m.conversation = r.conversation
                         AND m.sequence BETWEEN r.prev_sequence AND r.sequence
                         AND (m.sequence, m.id) > (r.prev_sequence, r.prev_document)
                         AND (m.sequence, m.id) < (r.sequence, r.document_id)
                   )
           END AS follows
    FROM runs r
),
walk (step, head, chunks, tokens) AS (
    SELECT step, step, 1::bigint, tokens FROM steps WHERE step = 1
    UNION ALL
    SELECT s.step,
           CASE WHEN s.follows AND w.chunks < :chunks AND w.tokens < :tokens
                THEN w.head ELSE s.step END,
           CASE WHEN s.follows AND w.chunks < :chunks AND w.tokens < :tokens
                THEN w.chunks + 1 ELSE 1::bigint END,
           CASE WHEN s.follows AND w.chunks < :chunks AND w.tokens < :tokens
                THEN w.tokens + s.tokens ELSE s.tokens END
    FROM walk w
    JOIN steps s ON s.step = w.step + 1
),
kept AS (
    SELECT w.step, h.chunk_id AS head_chunk, h.scopes AS head_scopes
    FROM walk w
    JOIN steps h ON h.step = w.head
),
assigned AS (
    SELECT wt.chunk_id, wt.scope_id,
           'extract:' || k.head_chunk::text || ':' || k.head_scopes AS batch_key
    FROM kept k
    JOIN steps s ON s.step = k.step
    JOIN waiting wt ON wt.chunk_id = s.chunk_id AND wt.call_id = s.call_id
)
UPDATE pending_extraction SET batch_key = assigned.batch_key
FROM assigned
WHERE pending_extraction.chunk_id = assigned.chunk_id
  AND pending_extraction.scope_id = assigned.scope_id;

-- name: InsertPlannedExtractionJobs
-- Writes the job that reads each batch that AssignExtractionBatches put rows
-- in, and returns the jobs it wrote. The subject of a job is the first chunk
-- of its batch, and its payload holds the chunks in the order they were said
-- and the scopes in the order of their ids.
--
-- The key of a batch is the unique key of its job. A job that holds the key
-- already is left as it is, and the rows of the batch are held against it.
WITH
planned AS MATERIALIZED (
    SELECT p.batch_key, p.chunk_id, p.scope_id, d.partition_id, d.sequence, c.document_id, c.idx
    FROM pending_extraction p
    JOIN chunks c ON c.id = p.chunk_id
    JOIN documents d ON d.id = c.document_id
    WHERE p.batch_key IS NOT NULL
),
batch_chunks AS (
    SELECT batch_key, partition_id,
           json_agg(chunk_id ORDER BY sequence, document_id, idx) AS chunks
    FROM (SELECT DISTINCT batch_key, partition_id, chunk_id, sequence, document_id, idx
          FROM planned) AS held
    GROUP BY batch_key, partition_id
),
batch_scopes AS (
    SELECT batch_key, json_agg(scope_id ORDER BY scope_id) AS scopes
    FROM (SELECT DISTINCT batch_key, scope_id FROM planned) AS held
    GROUP BY batch_key
)
INSERT INTO jobs (
    partition_id, type, subject_type, subject_id, payload,
    attempts, run_after, created_at, unique_key
)
SELECT bc.partition_id, :job_type, :subject_type, json_array_element_text(bc.chunks, 0)::bigint,
       convert_to(json_build_object('chunks', bc.chunks, 'scopes', bs.scopes)::text, 'UTF8'),
       0, :now, :now, bc.batch_key
FROM batch_chunks bc
JOIN batch_scopes bs ON bs.batch_key = bc.batch_key
ORDER BY bc.partition_id, json_array_element_text(bc.chunks, 0)::bigint
ON CONFLICT (unique_key) WHERE unique_key IS NOT NULL DO NOTHING
RETURNING id;

-- name: HoldPlannedExtraction
-- Holds each row that a planning run put in a batch against the job of that
-- batch, and clears the key of the batch.
UPDATE pending_extraction SET job_id = j.id, batch_key = NULL
FROM jobs j
WHERE pending_extraction.batch_key IS NOT NULL
  AND j.unique_key = pending_extraction.batch_key;

-- name: InsertExtractionConflicts
-- The conflicts named, as two arrays: the fact and the chunk of one conflict
-- hold the same place in each. A row that is there already stands.
INSERT INTO extraction_conflict (fact_id, chunk_id)
SELECT x.fact_id, x.chunk_id
FROM unnest((:fact_ids)::bigint[],
            (:chunk_ids)::bigint[]) AS x(fact_id, chunk_id)
ON CONFLICT DO NOTHING;

-- name: DeleteExtractionConflicts
-- The conflicts named, as two arrays, in the way InsertExtractionConflicts
-- takes them.
DELETE FROM extraction_conflict
WHERE (fact_id, chunk_id) IN (
    SELECT x.fact_id, x.chunk_id
    FROM unnest((:fact_ids)::bigint[],
                (:chunk_ids)::bigint[]) AS x(fact_id, chunk_id)
);

-- name: AssignMergeBatches
-- Puts the conflicts that are ready to decide into merge calls, and writes the
-- key of its call on each row.
--
-- A conflict is ready if no job holds it and its chunk has been read for the
-- scope of the fact. A conflict whose other half still waits stays out until
-- that batch has run, and a conflict of a scope that is not enabled stays out
-- until the scope is enabled again.
--
-- One call reads the conflicts of one partition, one scope and one
-- conversation. The key of a call is its first conflict.
WITH
settled AS MATERIALIZED (
    SELECT x.fact_id, x.chunk_id, f.scope_id, d.partition_id, d.conversation,
           row_number() OVER (
               ORDER BY d.partition_id, f.scope_id, d.conversation, d.sequence, d.id, c.idx, x.fact_id
           ) AS read_at
    FROM extraction_conflict x
    JOIN facts f ON f.id = x.fact_id
    JOIN scopes s ON s.id = f.scope_id AND s.extraction_enabled
    JOIN chunks c ON c.id = x.chunk_id
    JOIN documents d ON d.id = c.document_id
    WHERE x.job_id IS NULL
      AND f.scope_id IS NOT NULL
      AND NOT EXISTS (
            SELECT 1 FROM pending_extraction p
            WHERE p.chunk_id = x.chunk_id AND p.scope_id = f.scope_id
        )
),
heads AS (
    SELECT partition_id, scope_id, conversation, min(read_at) AS head_at
    FROM settled
    GROUP BY partition_id, scope_id, conversation
),
assigned AS (
    SELECT s.fact_id, s.chunk_id,
           'merge_facts:' || h.fact_id::text || ':' || h.chunk_id::text AS batch_key
    FROM heads hd
    JOIN settled h ON h.read_at = hd.head_at
    JOIN settled s ON s.partition_id = hd.partition_id
                  AND s.scope_id = hd.scope_id
                  AND s.conversation = hd.conversation
)
UPDATE extraction_conflict SET batch_key = assigned.batch_key
FROM assigned
WHERE extraction_conflict.fact_id = assigned.fact_id
  AND extraction_conflict.chunk_id = assigned.chunk_id;

-- name: InsertPlannedMergeJobs
-- Writes the job that decides each call that AssignMergeBatches put conflicts
-- in, and returns the jobs it wrote. The subject of a job is the chunk of its
-- first conflict, and its payload holds the scope and the conflicts in the
-- order they were said.
--
-- The key of a call is the unique key of its job, as it is for a batch.
WITH
planned AS MATERIALIZED (
    SELECT x.batch_key, x.fact_id, x.chunk_id, f.scope_id, d.partition_id,
           d.sequence, c.document_id, c.idx
    FROM extraction_conflict x
    JOIN facts f ON f.id = x.fact_id
    JOIN chunks c ON c.id = x.chunk_id
    JOIN documents d ON d.id = c.document_id
    WHERE x.batch_key IS NOT NULL
)
INSERT INTO jobs (
    partition_id, type, subject_type, subject_id, payload,
    attempts, run_after, created_at, unique_key
)
SELECT min(partition_id), :job_type, :subject_type,
       json_array_element_text(json_agg(chunk_id ORDER BY sequence, document_id, idx, fact_id), 0)::bigint,
       convert_to(json_build_object(
           'scope', min(scope_id),
           'conflicts', json_agg(
               json_build_object('fact', fact_id, 'chunk', chunk_id)
               ORDER BY sequence, document_id, idx, fact_id)
       )::text, 'UTF8'),
       0, :now, :now, batch_key
FROM planned
GROUP BY batch_key
ORDER BY min(partition_id), batch_key
ON CONFLICT (unique_key) WHERE unique_key IS NOT NULL DO NOTHING
RETURNING id;

-- name: HoldPlannedMerges
-- Holds each conflict that a planning run put in a call against the job of
-- that call, and clears the key of the call.
UPDATE extraction_conflict SET job_id = j.id, batch_key = NULL
FROM jobs j
WHERE extraction_conflict.batch_key IS NOT NULL
  AND j.unique_key = extraction_conflict.batch_key;

-- name: SelectConsolidationWork
-- The consolidation groups that hold work for a pass, with the partition of
-- each: a fact that no pass has read, or an observation that lost a fact and
-- needs its text written again. A record whose scope was removed holds none,
-- and nothing reads it again. A record of a scope that is not enabled holds
-- none until the scope is enabled again. A fact that holds no scope tag belongs
-- to no group, because no observation can be written from it.
SELECT partition_id, partition_key, scope_id, scope_tag_key, scope_tag_value, class FROM (
    SELECT f.partition_id AS partition_id, pt.key AS partition_key,
           f.scope_id AS scope_id, f.scope_tag_key AS scope_tag_key,
           f.scope_tag_value AS scope_tag_value, f.class AS class
    FROM facts f
    JOIN scopes s ON s.id = f.scope_id AND s.consolidation_enabled
    JOIN partitions pt ON pt.id = f.partition_id
    WHERE f.consolidated_at IS NULL
      AND f.refused_reason IS NULL
      AND f.scope_tag_key <> ''
    UNION
    SELECT ob.partition_id, pt.key, ob.scope_id, ob.scope_tag_key,
           ob.scope_tag_value, ob.class
    FROM observations ob
    JOIN scopes s ON s.id = ob.scope_id AND s.consolidation_enabled
    JOIN partitions pt ON pt.id = ob.partition_id
    WHERE ob.removals <> 0
) AS held
ORDER BY partition_id, scope_id, class, scope_tag_key, scope_tag_value;

-- name: SelectPartitionConsolidationWork
-- The groups of one partition that hold work for a pass, and of one scope of
-- it where the scope is given. A scope_id of zero takes every scope. The rules
-- are the rules of SelectConsolidationWork.
SELECT partition_id, partition_key, scope_id, scope_tag_key, scope_tag_value, class FROM (
    SELECT f.partition_id AS partition_id, pt.key AS partition_key,
           f.scope_id AS scope_id, f.scope_tag_key AS scope_tag_key,
           f.scope_tag_value AS scope_tag_value, f.class AS class
    FROM facts f
    JOIN scopes s ON s.id = f.scope_id AND s.consolidation_enabled
    JOIN partitions pt ON pt.id = f.partition_id
    WHERE f.partition_id = :partition_id
      AND (:scope_id = 0 OR f.scope_id = :scope_id)
      AND f.consolidated_at IS NULL
      AND f.refused_reason IS NULL
      AND f.scope_tag_key <> ''
    UNION
    SELECT ob.partition_id, pt.key, ob.scope_id, ob.scope_tag_key,
           ob.scope_tag_value, ob.class
    FROM observations ob
    JOIN scopes s ON s.id = ob.scope_id AND s.consolidation_enabled
    JOIN partitions pt ON pt.id = ob.partition_id
    WHERE ob.partition_id = :partition_id
      AND (:scope_id = 0 OR ob.scope_id = :scope_id)
      AND ob.removals <> 0
) AS held
ORDER BY partition_id, scope_id, class, scope_tag_key, scope_tag_value;

-- name: InsertConsolidationJobs
-- Writes the pass of each group given, and returns the ids of the jobs it
-- wrote. The groups come as a JSON array of objects, each holding the
-- partition, the scope, the key and the value of the scope tag, and the class.
--
-- The key of a job names the group, so the queue holds one pass for each group
-- and a group that already has one takes no second. A job that a claimant
-- holds is left as it is, and no id of it comes back, because the pass that is
-- running reads what this call would have had it read.
--
-- The groups come as one array for each part of a group, and one group holds
-- the same place in each.
WITH work AS (
    SELECT g.partition_id, g.scope_id, g.tag_key, g.tag_value, g.class
    FROM unnest((:partition_ids)::bigint[],
                (:scope_ids)::bigint[],
                (:tag_keys)::text[],
                (:tag_values)::text[],
                (:classes)::text[])
         AS g(partition_id, scope_id, tag_key, tag_value, class)
)
INSERT INTO jobs (
    partition_id, type, subject_type, subject_id, payload,
    attempts, run_after, created_at, unique_key
)
SELECT partition_id, :job_type, :subject_type, scope_id,
       convert_to(json_build_object(
           'tag', json_build_object('Key', tag_key, 'Value', tag_value),
           'class', class)::text, 'UTF8'),
       0, :now, :now,
       'consolidate:' || scope_id::text || ':' || class || ':' || tag_key || ':' || tag_value
FROM work
ON CONFLICT (unique_key) WHERE unique_key IS NOT NULL DO UPDATE
SET run_after = least(jobs.run_after, excluded.run_after)
WHERE jobs.claimed_by IS NULL
RETURNING id;
