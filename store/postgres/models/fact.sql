-- name: InsertFacts
-- The facts of one scope, as arrays: the fields of one fact hold the same place
-- in each. It returns the identity of each fact in that same order.
--
-- The identities are drawn before the rows are written, so the place of a fact
-- in the input is what its identity is read back by. A statement that let the
-- table give out the identities would have to read them back in the order the
-- rows went in, which no INSERT states.
--
-- A chunk of nothing is written as nothing, because a fact written by hand
-- comes from no chunk.
WITH work AS MATERIALIZED (
    SELECT w.*, nextval(pg_get_serial_sequence('facts', 'id')) AS id
    FROM unnest((:chunk_ids)::bigint[],
                (:texts)::text[],
                (:classes)::text[],
                (:origins)::text[],
                (:observed_ats)::timestamptz[],
                (:period_starts)::timestamptz[],
                (:period_ends)::timestamptz[],
                (:tokens)::bigint[],
                (:scope_tag_values)::text[]) WITH ORDINALITY
         AS w(chunk_id, text, class, origin, observed_at, period_start,
              period_end, tokens, scope_tag_value, place)
), written AS (
    INSERT INTO facts (id, partition_id, scope_id, chunk_id, text, class, origin,
                       observed_at, period_start, period_end, tokens, state,
                       scope_tag_key, scope_tag_value)
    SELECT w.id, :partition_id, :scope_id, nullif(w.chunk_id, 0), w.text, w.class,
           w.origin, w.observed_at, w.period_start, w.period_end, w.tokens,
           :state, :scope_tag_key, w.scope_tag_value
    FROM work w
)
-- A statement runs the writes of every CTE it holds, whether or not it reads
-- what they return, so the rows go in and the identities come back in order.
SELECT w.id FROM work w ORDER BY w.place;

-- name: SelectFacts
SELECT * FROM facts
WHERE partition_id = :partition_id AND id = ANY(:fact_ids);

-- name: InsertFactTags
-- The tags of facts, as three arrays: the fact, the key and the value of one
-- tag hold the same place in each. A tag that is there already stands.
INSERT INTO fact_tags (fact_id, key, value)
SELECT t.fact_id, t.key, t.value
FROM unnest((:fact_ids)::bigint[],
            (:keys)::text[],
            (:values)::text[]) AS t(fact_id, key, value)
ON CONFLICT DO NOTHING;

-- name: InsertFactEntities
-- The entity links of facts, as two arrays: the fact and the entity of one link
-- hold the same place in each. A link that is there already stands.
INSERT INTO fact_entities (fact_id, entity_id)
SELECT l.fact_id, l.entity_id
FROM unnest((:fact_ids)::bigint[],
            (:entity_ids)::bigint[]) AS l(fact_id, entity_id)
ON CONFLICT DO NOTHING;

-- name: SelectFactTags
SELECT fact_id, key, value FROM fact_tags WHERE fact_id = ANY(:fact_ids);

-- name: SelectFactEntities
-- The entity links of the facts named, one row for each link, in the order of
-- the fact and then of the entity.
SELECT fact_id, entity_id FROM fact_entities
WHERE fact_id = ANY(:fact_ids)
ORDER BY fact_id, entity_id;

-- name: SelectUnconsolidatedFacts
-- The oldest facts of one consolidation group that consolidation has not read,
-- above a cursor and up to the watermark of the pass, each with the vector it
-- holds in the format given. A fact written after the pass began is above the
-- watermark and waits for the next one, which is what lets a pass over a store
-- that is still being written to end.
--
-- A pass orders the facts it reads by meaning, so the vector of a fact comes
-- back with the fact. A fact that holds no vector in that format holds null
-- here.
SELECT f.*, e.embedding::text AS embedding
FROM facts f
LEFT JOIN embeddings e ON e.subject_type = 'fact' AND e.subject_id = f.id
                      AND e.model = :model AND e.dimensions = :dimensions
WHERE f.scope_id = :scope_id AND f.class = :class
  AND f.scope_tag_key = :key AND f.scope_tag_value = :value
  AND f.consolidated_at IS NULL AND f.refused_reason IS NULL
  AND f.id > :after AND f.id <= :watermark
ORDER BY f.id LIMIT :limit;

-- name: SelectHighestFact
-- The largest id a scope holds, taken over every fact and not the pending ones
-- alone: a fact that consolidation puts back into the pending set keeps the id
-- it always had, and a watermark taken over the pending set would shut it out.
SELECT coalesce(max(id), 0) AS id FROM facts WHERE scope_id = :scope_id;

-- name: SelectFactsOfChunks
SELECT * FROM facts
WHERE chunk_id = ANY(:chunk_ids) AND state = :state
ORDER BY id;

-- name: MarkFactsMerged
-- The fact that replaces each fact named, as three arrays: the fact, the fact
-- that replaces it and the reason hold the same place in each. The fact that
-- replaces a fact is recorded with the state, so the chain of versions of one
-- claim reads back. A fact that is already merged is left as it is, so two
-- calls over one fact have the result of one.
UPDATE facts
SET state = :state,
    merged_into = m.into_fact,
    merged_reason = m.reason
FROM unnest((:fact_ids)::bigint[],
            (:into_facts)::bigint[],
            (:reasons)::text[]) AS m(fact_id, into_fact, reason)
WHERE facts.id = m.fact_id AND facts.state <> :state;

-- name: MarkFactsConsolidated
UPDATE facts SET consolidated_at = :at
WHERE id = ANY(:fact_ids) AND consolidated_at IS NULL;

-- name: MarkFactsPending
-- The facts named go back in the pending set, which MarkFactsConsolidated took
-- them out of. A fact that is already pending and a fact that a model refused
-- are both left as they are.
UPDATE facts SET consolidated_at = NULL
WHERE partition_id = :partition_id AND id = ANY(:fact_ids)
  AND consolidated_at IS NOT NULL AND refused_reason IS NULL;

-- name: RefuseFactConsolidation
UPDATE facts SET refused_reason = :reason WHERE id = :fact_id;

-- name: CountSelectedFacts
SELECT count(*) FROM facts WHERE :going!;

-- name: RelinkMerges
-- Keeps the chains of merged facts whole across a removal, before the removal.
--
-- A merged fact that stays and names a fact that goes is written to name the
-- first fact down its chain that stays, and it keeps its reason. When the chain
-- ends inside the removal, the fact is made active again: nothing that stays
-- replaces it, and a merged fact that names nothing is returned by no recall.
--
-- chain walks each of those chains through the facts that go, one link at a
-- time. A walk stops at a fact that stays, or at a fact that goes and that no
-- fact replaced. A chain holds no loop, and UNION ends one all the same, with
-- the fact made active.
WITH RECURSIVE
going AS MATERIALIZED (
    SELECT id, state, merged_into FROM facts WHERE :going!
),
chain (fact, at) AS (
    SELECT held.id, held.merged_into FROM facts held
    WHERE held.merged_into IN (SELECT id FROM going)
      AND held.state = :merged
      AND held.id NOT IN (SELECT id FROM going)
    UNION
    SELECT chain.fact, going.merged_into FROM chain
    JOIN going ON going.id = chain.at
    WHERE going.state = :merged AND going.merged_into IS NOT NULL
),
target (fact, into_fact) AS (
    SELECT fact, max(at) FILTER (WHERE at NOT IN (SELECT id FROM going))
    FROM chain
    GROUP BY fact
)
UPDATE facts
SET merged_into = target.into_fact,
    merged_reason = CASE WHEN target.into_fact IS NULL THEN NULL ELSE facts.merged_reason END,
    state = CASE WHEN target.into_fact IS NULL THEN :active ELSE facts.state END
FROM target
WHERE facts.id = target.fact;

-- name: DeleteFacts
DELETE FROM facts WHERE :going!;

-- name: ListFacts
-- One page of the facts of a partition. A search matches the text of a fact,
-- which the index that holds the claims of a partition reads.
SELECT
    f.*,
    :sort! AS __cursor,
    lead(f.id) OVER (ORDER BY :sort! :order!) IS NULL AS __last
FROM facts f
WHERE f.partition_id = :partition_id
--when :cursor.HasValue
  AND :sort! :order!compare :cursor
--endwhen
--when :origin.HasValue
  AND f.origin = :origin
--endwhen
--when :state.HasValue
  AND f.state = :state
--endwhen
--when :document_id.HasValue
  AND f.chunk_id IN (SELECT c.id FROM chunks c WHERE c.document_id = :document_id)
--endwhen
--when :conversation.HasValue
  AND f.chunk_id IN (SELECT c.id FROM chunks c
                     JOIN documents d ON d.id = c.document_id
                     WHERE d.conversation = :conversation)
--endwhen
--when :tag_key.HasValue
  AND EXISTS (SELECT 1 FROM fact_tags t
              WHERE t.fact_id = f.id AND t.key = :tag_key AND t.value = :tag_value)
--endwhen
--when :search.HasValue
  AND f.id IN (SELECT ms.fact_id FROM memory_search ms
               WHERE ms.fact_id IS NOT NULL AND :search!where)
--endwhen
ORDER BY :sort! :order!
--when :limit.HasValue
LIMIT :limit
--endwhen
;

-- name: CountFacts
SELECT count(*) FROM facts f
WHERE f.partition_id = :partition_id
--when :origin.HasValue
  AND f.origin = :origin
--endwhen
--when :state.HasValue
  AND f.state = :state
--endwhen
--when :document_id.HasValue
  AND f.chunk_id IN (SELECT c.id FROM chunks c WHERE c.document_id = :document_id)
--endwhen
--when :conversation.HasValue
  AND f.chunk_id IN (SELECT c.id FROM chunks c
                     JOIN documents d ON d.id = c.document_id
                     WHERE d.conversation = :conversation)
--endwhen
--when :tag_key.HasValue
  AND EXISTS (SELECT 1 FROM fact_tags t
              WHERE t.fact_id = f.id AND t.key = :tag_key AND t.value = :tag_value)
--endwhen
--when :search.HasValue
  AND f.id IN (SELECT ms.fact_id FROM memory_search ms
               WHERE ms.fact_id IS NOT NULL AND :search!where)
--endwhen
;

-- name: CountRefusedFacts
SELECT count(*) FROM facts
WHERE partition_id = :partition_id AND refused_reason IS NOT NULL;

-- name: ResetRefusedFacts
-- The facts a model or its provider refused, back in the pending set. The
-- reason goes with the mark, because a fact that waits to be read again holds
-- no record of a refusal that no longer stands.
UPDATE facts SET refused_reason = NULL, consolidated_at = NULL
WHERE partition_id = :partition_id AND refused_reason IS NOT NULL;

-- name: CountReadFacts
SELECT count(*) FROM facts
WHERE partition_id = :partition_id
  AND (consolidated_at IS NOT NULL OR refused_reason IS NOT NULL);

-- name: ResetAllFacts
-- Every fact that consolidation has read or refused, back in the pending set.
-- Both marks go for each of them: a fact leaves the pending set by either one,
-- and this returns it to that set whichever one took it out.
UPDATE facts SET refused_reason = NULL, consolidated_at = NULL
WHERE partition_id = :partition_id
  AND (consolidated_at IS NOT NULL OR refused_reason IS NOT NULL);
