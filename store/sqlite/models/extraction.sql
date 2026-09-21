-- name: InsertPlannedPendingExtraction
-- Every chunk of the documents that a scope selects, among the documents of a
-- partition that no planning run has read, waits for the extraction of that
-- scope.
--
-- A scope selects a document that holds a tag with the key of its match. An
-- unsliced scope that states no match selects every document. A row that is
-- there already stands.
--
-- scopes is what the caller was given, as a JSON array of objects. A scope is
-- not stored, so every statement that matches content against the scopes of a
-- call reads them from the parameter.
WITH scopes AS (
    SELECT json_extract(j.value, '$.id')                     AS id,
           json_extract(j.value, '$.kind')                   AS kind,
           json_extract(j.value, '$.key')                    AS key,
           json_extract(j.value, '$.match')                  AS match_key,
           json_extract(j.value, '$.instructions')           AS extraction_instructions,
           json_extract(j.value, '$.model')                  AS extraction_model,
           coalesce(json_extract(j.value, '$.labels'), '')   AS labels
    FROM json_each(:scopes) j
)
INSERT INTO pending_extraction (chunk_id, scope_id, created_at)
SELECT c.id, s.id, :created_at
FROM documents d
CROSS JOIN scopes s
JOIN chunks c ON c.document_id = d.id
WHERE d.partition_id = :partition_id AND NOT d.extracted
  AND (s.match_key = ''
       OR EXISTS (SELECT 1 FROM document_tags t
                  WHERE t.document_id = d.id AND t.key = s.match_key))
ON CONFLICT DO NOTHING;

-- name: MarkDocumentsExtracted
-- The documents of a partition that a planning run has read. No later run reads
-- them again, and a scope declared afterwards reads them through a backfill.
UPDATE documents SET extracted = 1
WHERE partition_id = :partition_id AND NOT extracted;

-- name: InsertBackfillPendingExtraction
-- Every chunk of the documents that the backfill of one scope covers waits for
-- the extraction of that scope: the documents a planning run has already read,
-- said on or after from, that the scope selects in the way of
-- InsertPlannedPendingExtraction.
--
-- A row that is there already stands, so a second call queues nothing new while
-- the first is still waiting. A backfill keeps no record of how far it reached.
--
-- scopes is what the caller was given, as a JSON array of objects. A scope is
-- not stored, so every statement that matches content against the scopes of a
-- call reads them from the parameter.
WITH scopes AS (
    SELECT json_extract(j.value, '$.id')                     AS id,
           json_extract(j.value, '$.kind')                   AS kind,
           json_extract(j.value, '$.key')                    AS key,
           json_extract(j.value, '$.match')                  AS match_key,
           json_extract(j.value, '$.instructions')           AS extraction_instructions,
           json_extract(j.value, '$.model')                  AS extraction_model,
           coalesce(json_extract(j.value, '$.labels'), '')   AS labels
    FROM json_each(:scopes) j
)
INSERT INTO pending_extraction (chunk_id, scope_id, created_at)
SELECT c.id, s.id, :created_at
FROM documents d
CROSS JOIN scopes s
JOIN chunks c ON c.document_id = d.id
WHERE d.partition_id = :partition_id AND d.extracted
--when :from.HasValue
  AND d.said_at >= :from
--endwhen
  AND (s.match_key = ''
       OR EXISTS (SELECT 1 FROM document_tags t
                  WHERE t.document_id = d.id AND t.key = s.match_key))
ON CONFLICT DO NOTHING;

-- name: DeletePendingExtraction
-- The row of each chunk named for each scope named.
DELETE FROM pending_extraction
WHERE chunk_id IN (:chunk_ids!) AND scope_id IN (:scope_ids!);

-- name: AssignExtractionBatches
-- Puts the rows that wait and that no job holds into batches, and writes the key
-- of its batch on each row. One planning run reads at most limit rows and puts
-- them in at most batches batches.
--
-- calls gives each scope the call it shares: the scopes of one planning run that
-- hold the same instructions and the same vocabulary share one, named by the
-- lowest id among them. A vocabulary that holds nothing is one value however it
-- was written, and a vocabulary is compared as text whether it was stored as
-- text or as a blob.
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
-- kept is the steps of the first batches, and assigned is their rows, each
-- with the key of its batch, which names the first chunk and the scopes of the
-- batch.
-- scopes is what the caller was given, as a JSON array of objects. A scope is
-- not stored, so every statement that matches content against the scopes of a
-- call reads them from the parameter.
WITH RECURSIVE
scopes AS (
    SELECT json_extract(j.value, '$.id')                     AS id,
           json_extract(j.value, '$.kind')                   AS kind,
           json_extract(j.value, '$.key')                    AS key,
           json_extract(j.value, '$.match')                  AS match_key,
           json_extract(j.value, '$.instructions')           AS extraction_instructions,
           json_extract(j.value, '$.model')                  AS extraction_model,
           coalesce(json_extract(j.value, '$.labels'), '')   AS labels
    FROM json_each(:scopes) j
),
calls AS MATERIALIZED (
    SELECT id AS scope_id,
           min(id) OVER (
               PARTITION BY extraction_instructions, extraction_model,
                   CASE WHEN CAST(labels AS TEXT) IN ('', '[]', 'null') THEN ''
                        ELSE CAST(labels AS TEXT) END
           ) AS call_id
    FROM scopes
),
waiting AS MATERIALIZED (
    SELECT p.chunk_id, p.scope_id, k.call_id, c.document_id, c.idx, c.tokens,
           d.partition_id, d.conversation, d.sequence
    FROM pending_extraction p
    JOIN calls k ON k.scope_id = p.scope_id
    JOIN chunks c ON c.id = p.chunk_id
    JOIN documents d ON d.id = c.document_id
    WHERE p.job_id IS NULL
    ORDER BY d.partition_id, d.conversation, d.sequence, d.id, c.idx, p.scope_id
),
groups AS MATERIALIZED (
    SELECT chunk_id, call_id, document_id, idx, tokens, partition_id, conversation, sequence,
           CASE WHEN conversation = '' THEN document_id ELSE 0 END AS lone,
           group_concat(scope_id, ',' ORDER BY scope_id) AS scopes,
           row_number() OVER (
               ORDER BY partition_id, conversation, sequence, document_id, idx, call_id
           ) AS read_at
    FROM waiting
    GROUP BY chunk_id, call_id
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
               WHEN r.prev_document IS NULL THEN 0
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
    SELECT step, step, 1, tokens FROM steps WHERE step = 1
    UNION ALL
    SELECT s.step,
           CASE WHEN s.follows AND w.chunks < :chunks AND w.tokens < :tokens
                THEN w.head ELSE s.step END,
           CASE WHEN s.follows AND w.chunks < :chunks AND w.tokens < :tokens
                THEN w.chunks + 1 ELSE 1 END,
           CASE WHEN s.follows AND w.chunks < :chunks AND w.tokens < :tokens
                THEN w.tokens + s.tokens ELSE s.tokens END
    FROM walk w
    JOIN steps s ON s.step = w.step + 1
),
kept AS (
    SELECT w.step, h.chunk_id AS head_chunk, h.scopes AS head_scopes
    FROM walk w
    JOIN steps h ON h.step = w.head
    WHERE w.head IN (SELECT DISTINCT head FROM walk)
),
assigned AS (
    SELECT wt.chunk_id, wt.scope_id,
           'extract:' || k.head_chunk || ':' || k.head_scopes AS batch_key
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
           json_group_array(chunk_id ORDER BY sequence, document_id, idx) AS chunks
    FROM (SELECT DISTINCT batch_key, partition_id, chunk_id, sequence, document_id, idx FROM planned)
    GROUP BY batch_key
),
batch_scopes AS (
    SELECT batch_key, json_group_array(scope_id ORDER BY scope_id) AS scopes
    FROM (SELECT DISTINCT batch_key, scope_id FROM planned)
    GROUP BY batch_key
)
INSERT INTO jobs (
    partition_id, type, subject_type, subject_id, payload,
    attempts, run_after, created_at, unique_key
)
SELECT bc.partition_id, :job_type, :subject_type, CAST(json_extract(bc.chunks, '$[0]') AS TEXT),
       CAST(json_object('chunks', json(bc.chunks), 'scopes', json(bs.scopes)) AS BLOB),
       0, :now, :now, bc.batch_key
FROM batch_chunks bc
JOIN batch_scopes bs ON bs.batch_key = bc.batch_key
ORDER BY bc.partition_id, json_extract(bc.chunks, '$[0]')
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
-- The conflicts named, as a JSON array of [fact, chunk] pairs. A row that is
-- there already stands.
INSERT INTO extraction_conflict (fact_id, chunk_id)
SELECT json_extract(j.value, '$[0]'), json_extract(j.value, '$[1]')
FROM json_each(:conflicts) j
WHERE true
ON CONFLICT DO NOTHING;

-- name: DeleteExtractionConflicts
-- The conflicts named, as a JSON array of [fact, chunk] pairs.
DELETE FROM extraction_conflict
WHERE (fact_id, chunk_id) IN (
    SELECT json_extract(j.value, '$[0]'), json_extract(j.value, '$[1]')
    FROM json_each(:conflicts) j
);

-- name: AssignMergeBatches
-- Puts the conflicts that are ready to decide into merge calls, and writes the
-- key of its call on each row. One planning run reads at most limit rows and
-- puts them in at most calls calls.
--
-- A conflict is ready if no job holds it and its chunk has been read for the
-- scope of the fact. A conflict whose other half still waits stays out until
-- that batch has run, and a conflict of a scope that is not enabled stays out
-- until the scope is enabled again.
--
-- One call reads the conflicts of one partition, one scope and one
-- conversation. The calls are counted in the order each was first read, and the
-- key of a call is its first conflict.
-- scopes is what the caller was given, as a JSON array of objects. A scope is
-- not stored, so every statement that matches content against the scopes of a
-- call reads them from the parameter.
WITH
scopes AS (
    SELECT json_extract(j.value, '$.id')                     AS id,
           json_extract(j.value, '$.kind')                   AS kind,
           json_extract(j.value, '$.key')                    AS key,
           json_extract(j.value, '$.match')                  AS match_key,
           json_extract(j.value, '$.instructions')           AS extraction_instructions,
           json_extract(j.value, '$.model')                  AS extraction_model,
           coalesce(json_extract(j.value, '$.labels'), '')   AS labels
    FROM json_each(:scopes) j
),
settled AS MATERIALIZED (
    SELECT x.fact_id, x.chunk_id, f.scope_id, d.partition_id, d.conversation,
           row_number() OVER (
               ORDER BY d.partition_id, f.scope_id, d.conversation, d.sequence, d.id, c.idx, x.fact_id
           ) AS read_at
    FROM extraction_conflict x
    JOIN facts f ON f.id = x.fact_id
    JOIN scopes s ON s.id = f.scope_id
    JOIN chunks c ON c.id = x.chunk_id
    JOIN documents d ON d.id = c.document_id
    WHERE x.job_id IS NULL
      AND f.scope_id IS NOT NULL
      AND NOT EXISTS (
            SELECT 1 FROM pending_extraction p
            WHERE p.chunk_id = x.chunk_id AND p.scope_id = f.scope_id
        )
    ORDER BY read_at
),
heads AS (
    SELECT partition_id, scope_id, conversation, min(read_at) AS head_at
    FROM settled
    GROUP BY partition_id, scope_id, conversation
    ORDER BY head_at
),
assigned AS (
    SELECT s.fact_id, s.chunk_id,
           'merge_facts:' || h.fact_id || ':' || h.chunk_id AS batch_key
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
       CAST(json_extract(json_group_array(chunk_id ORDER BY sequence, document_id, idx, fact_id), '$[0]') AS TEXT),
       CAST(json_object(
           'scope', min(scope_id),
           'conflicts', json_group_array(
               json_object('fact', fact_id, 'chunk', chunk_id)
               ORDER BY sequence, document_id, idx, fact_id)
       ) AS BLOB),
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

-- name: SelectPartitionConsolidationWork
-- The groups of one partition that hold work for a pass, among the scopes the
-- caller was given: a fact that no pass has read, or an observation that lost a
-- fact and needs its text written again. A record of a scope the caller did not
-- name holds none, and nothing reads it again until that scope is passed. A
-- fact that holds no scope tag belongs to no group, because no observation can
-- be written from it.
-- scopes is what the caller was given, as a JSON array of objects. A scope is
-- not stored, so every statement that matches content against the scopes of a
-- call reads them from the parameter.
WITH scopes AS (
    SELECT json_extract(j.value, '$.id')                     AS id,
           json_extract(j.value, '$.kind')                   AS kind,
           json_extract(j.value, '$.key')                    AS key,
           json_extract(j.value, '$.match')                  AS match_key,
           json_extract(j.value, '$.instructions')           AS extraction_instructions,
           json_extract(j.value, '$.model')                  AS extraction_model,
           coalesce(json_extract(j.value, '$.labels'), '')   AS labels
    FROM json_each(:scopes) j
)
SELECT partition_id, partition_key, scope_id, scope_tag_key, scope_tag_value, class FROM (
    SELECT f.partition_id AS partition_id, pt.key AS partition_key,
           f.scope_id AS scope_id, f.scope_tag_key AS scope_tag_key,
           f.scope_tag_value AS scope_tag_value, f.class AS class
    FROM facts f
    JOIN scopes s ON s.id = f.scope_id
    JOIN partitions pt ON pt.id = f.partition_id
    WHERE f.partition_id = :partition_id
      AND f.consolidated_at IS NULL
      AND f.refused_reason IS NULL
      AND f.scope_tag_key <> ''
    UNION
    SELECT ob.partition_id, pt.key, ob.scope_id, ob.scope_tag_key,
           ob.scope_tag_value, ob.class
    FROM observations ob
    JOIN scopes s ON s.id = ob.scope_id
    JOIN partitions pt ON pt.id = ob.partition_id
    WHERE ob.partition_id = :partition_id
      AND ob.removals <> 0
)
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
WITH work AS (
    SELECT json_extract(value, '$.partition') AS partition_id,
           json_extract(value, '$.scope') AS scope_id,
           json_extract(value, '$.key') AS tag_key,
           json_extract(value, '$.value') AS tag_value,
           json_extract(value, '$.class') AS class
    FROM json_each(:groups)
)
INSERT INTO jobs (
    partition_id, type, subject_type, subject_id, payload,
    attempts, run_after, created_at, unique_key
)
SELECT partition_id, :job_type, :subject_type, scope_id,
       CAST(json_object(
           'tag', json_object('Key', tag_key, 'Value', tag_value),
           'class', class) AS BLOB),
       0, :now, :now,
       'consolidate:' || scope_id || ':' || class || ':' || tag_key || ':' || tag_value
FROM work
WHERE true
ON CONFLICT (unique_key) WHERE unique_key IS NOT NULL DO UPDATE
SET run_after = min(jobs.run_after, excluded.run_after)
WHERE jobs.claimed_by IS NULL
RETURNING id;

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
