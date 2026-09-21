-- name: IndexMemoryFacts
-- The rows of the facts named in the index. A fact indexed again keeps its row,
-- and the terms of the index are written after this.
INSERT INTO memory_search (fact_id, kind, partition, class)
SELECT f.id, 'fact', f.partition_id, f.class
FROM facts f
WHERE f.id = ANY(:fact_ids)
ON CONFLICT (fact_id) WHERE fact_id IS NOT NULL
DO UPDATE SET class = excluded.class;

-- name: WriteMemoryTextOfFacts
-- The terms of the facts named in the index, in place of the ones they held.
--
-- The body holds the text of a fact and the names of the entities it links to,
-- so a fact whose text reads "he moved there" is found by a search for Bob.
-- The links hold one token for each entity it links to, which is how a search
-- reads the records that link to an entity and no others.
WITH
written AS MATERIALIZED (
    SELECT id, text FROM facts WHERE id = ANY(:fact_ids)
),
named AS (
    SELECT fe.fact_id,
           string_agg(e.name, ' ' ORDER BY fe.entity_id) AS names,
           string_agg('e' || fe.entity_id::text, ' ' ORDER BY fe.entity_id) AS tokens
    FROM fact_entities fe
    JOIN entities e ON e.id = fe.entity_id
    WHERE fe.fact_id IN (SELECT id FROM written)
    GROUP BY fe.fact_id
)
UPDATE memory_search s
SET body = w.text || coalesce(' ' || n.names, ''),
    links = coalesce(n.tokens, '')
FROM written w
LEFT JOIN named n ON n.fact_id = w.id
WHERE s.fact_id = w.id;

-- name: IndexMemoryObservation
-- The row of one observation in the index. An observation indexed again keeps
-- its row, and the terms of the index are written after this.
INSERT INTO memory_search (observation_id, kind, partition, class)
VALUES (:observation_id, 'observation', :partition, :class)
ON CONFLICT (observation_id) WHERE observation_id IS NOT NULL
DO UPDATE SET class = excluded.class
RETURNING id;

-- name: WriteMemoryText
-- The terms of one row of the index, in place of the ones it held.
UPDATE memory_search
SET body = :body, links = :entities
WHERE id = :id;

-- name: SearchMemoryText
-- The records that match a query, best first.
--
-- ts_rank_cd scores a record by the query terms it holds and how near they lie
-- to one another, and the normalization divides by the length of the record, so
-- a short fact that holds a word ranks above a long chunk that holds it once.
--
-- The weights state what each part of a record is worth. The text is at weight
-- A and the entity tokens at weight B, and B is worth a tenth of A: what a
-- record links to states what it is about, and the words it holds state what it
-- says.
--
-- Every kind is ranked in the one order, so a chunk and a fact compete for a
-- place as two facts do. A conversation narrows the chunks and no other kind,
-- because a fact and an observation belong to no conversation.
SELECT s.kind AS kind, coalesce(s.fact_id, s.observation_id, s.chunk_id) AS record_id,
       ts_rank_cd('{0, 0, 0.1, 1.0}', s.search, (:match)::tsquery, 1) AS score
FROM memory_search s
WHERE s.search @@ (:match)::tsquery
  AND s.partition = :partition_id
  AND s.kind = ANY(:kinds)
--when :conversation.HasValue
  AND (s.chunk_id IS NULL OR s.conversation = :conversation)
--endwhen
  AND :filter!where
ORDER BY ts_rank_cd('{0, 0, 0.1, 1.0}', s.search, (:match)::tsquery, 1) DESC, s.id
LIMIT :limit;

-- name: SelectRankAttributes
-- What a recall ranks each record named by, apart from the searches that found
-- it. The references come as an array of kinds beside an array of identities,
-- and one reference holds the same place in each. A record that is not in the
-- partition is absent.
--
-- A chunk takes the time of its document, and it is embedded if it holds an
-- embedding in the model and the dimensions given. A fact takes the day it was
-- observed and its origin. An observation takes the newest day a fact under it
-- was observed, or the time it was last written if no fact under it holds a
-- day.
WITH refs AS MATERIALIZED (
    SELECT r.kind, r.id
    FROM unnest((:kinds)::text[],
                (:record_ids)::bigint[]) AS r(kind, id)
)
SELECT 'chunk' AS subject_type, c.id AS subject_id, c.tokens AS tokens,
       d.said_at AS said, '' AS origin,
       EXISTS (SELECT 1 FROM embeddings e
               WHERE e.subject_type = 'chunk' AND e.subject_id = c.id
                 AND e.model = :model AND e.dimensions = :dimensions) AS embedded
FROM refs r
JOIN chunks c ON c.id = r.id
JOIN documents d ON d.id = c.document_id AND d.partition_id = :partition_id
WHERE r.kind = 'chunk'
UNION ALL
SELECT 'fact', f.id, f.tokens, f.observed_at, f.origin, false
FROM refs r
JOIN facts f ON f.id = r.id AND f.partition_id = :partition_id
WHERE r.kind = 'fact'
UNION ALL
SELECT 'observation', o.id, o.tokens,
       coalesce((SELECT max(held.observed_at) FROM observation_facts link
                 JOIN facts held ON held.id = link.fact_id
                 WHERE link.observation_id = o.id AND held.observed_at IS NOT NULL),
                o.updated_at),
       '', false
FROM refs r
JOIN observations o ON o.id = r.id AND o.partition_id = :partition_id
WHERE r.kind = 'observation';

-- name: SearchMemoryBM25
-- The records that match a query, best first, scored by BM25.
--
-- Two indexes are read, one over what a record says and one over what it links
-- to, and each returns its own best. A record that either index returned is
-- kept, so a record that holds no word of the query still enters where it links
-- to an entity that the search by meaning put first. That is what the entity
-- half of a search is for: it brings in records that rank on no word, and the
-- weight below states how much less they are worth.
--
-- The two scores are added under that weight. A record that one index did not
-- return counts zero there, which is what no match is worth, so a record near
-- the end of a list and a record just past it are worth nearly the same. The
-- operator gives a negative score, so the weight is positive and the order is
-- ascending.
--
-- A record that holds no term of a query scores zero against it, and an order
-- with a limit returns such a record once the ones that match run out. Each
-- list therefore keeps the records that scored below zero, which are the ones
-- that matched, and a search that matches nothing returns nothing.
--
-- A token that stands for every record is joined to the links. A row whose
-- column holds nothing is left out of an index, and a chunk links to no entity
-- at all, so without it the two indexes would cover different numbers of
-- records and score one term against two different totals. The body of a record
-- is never empty and takes no such token. Each expression is the one its index
-- is built on, and a search reads an index only where it names the same one.
WITH words AS MATERIALIZED (
    SELECT s.id AS id,
           s.body <@> to_bm25query(:words, :body_index) AS score
    FROM memory_search s
    WHERE s.partition = :partition_id
      AND s.kind = ANY(:kinds)
--when :conversation.HasValue
      AND (s.chunk_id IS NULL OR s.conversation = :conversation)
--endwhen
      AND :filter!where
    ORDER BY s.body <@> to_bm25query(:words, :body_index)
    LIMIT :limit
),
linked AS MATERIALIZED (
    SELECT s.id AS id,
           (s.links || ' eall') <@> to_bm25query(:seeds, :links_index) AS score
    FROM memory_search s
    WHERE s.partition = :partition_id
      AND s.kind = ANY(:kinds)
--when :conversation.HasValue
      AND (s.chunk_id IS NULL OR s.conversation = :conversation)
--endwhen
      AND :filter!where
    ORDER BY (s.links || ' eall') <@> to_bm25query(:seeds, :links_index)
    LIMIT :limit
)
SELECT s.kind AS kind, coalesce(s.fact_id, s.observation_id, s.chunk_id) AS record_id,
       coalesce(w.score, 0) + :link_weight * coalesce(l.score, 0) AS score
FROM (SELECT id, score FROM words WHERE score < 0) w
FULL OUTER JOIN (SELECT id, score FROM linked WHERE score < 0) l ON l.id = w.id
JOIN memory_search s ON s.id = coalesce(w.id, l.id)
ORDER BY coalesce(w.score, 0) + :link_weight * coalesce(l.score, 0), s.id
LIMIT :limit;

-- name: CreateBM25Index
-- The index that pg_textsearch reads over one expression of a record. The name,
-- the expression and the configuration are stated rather than bound, because no
-- value names an index.
CREATE INDEX IF NOT EXISTS :name!raw ON memory_search
USING bm25 ((:over!raw)) WITH (text_config = :config!raw);

-- name: DropBM25Index
DROP INDEX IF EXISTS :name!raw;

-- name: CreateLexemes
-- The lexemes of a record, which PostgreSQL's built-in full-text search reads,
-- and the index over them. They are computed from the columns the migration
-- creates, so a store that held none writes them for every record it holds.
ALTER TABLE memory_search ADD COLUMN IF NOT EXISTS :column!raw tsvector NOT NULL
    GENERATED ALWAYS AS (:computed!raw) STORED;

-- name: CreateLexemeIndex
CREATE INDEX IF NOT EXISTS :name!raw ON memory_search USING gin (:column!raw);

-- name: DropLexemes
-- The lexemes of a record and the index over them, which goes with the column
-- because it is over nothing else.
ALTER TABLE memory_search DROP COLUMN IF EXISTS :column!raw;

-- name: SelectMissingExtensions
-- The extensions named that the database does not have, in the order they were
-- named. A store creates none of them: an application does, because CREATE
-- EXTENSION needs privileges the role a store runs as is rarely granted.
SELECT w.name AS name
FROM unnest((:names)::text[]) WITH ORDINALITY AS w(name, at)
WHERE NOT EXISTS (SELECT 1 FROM pg_extension e WHERE e.extname = w.name)
ORDER BY w.at;

-- name: SelectTextSearchConfig
-- The configuration that a BM25 index is built with, under the schema it was
-- created in. A BM25 index is built by a worker that reads no search path, so
-- it is given the name in full.
--
-- It comes back quoted as a statement holds it, because the statement that
-- builds an index states the configuration rather than binds it.
SELECT quote_literal(quote_ident(n.nspname) || '.' || quote_ident(c.cfgname)) AS name
FROM pg_ts_config c
JOIN pg_namespace n ON n.oid = c.cfgnamespace
WHERE c.cfgname = :config
ORDER BY pg_catalog.pg_ts_config_is_visible(c.oid) DESC
LIMIT 1;

-- name: SelectTextIndexesBuilt
-- Whether every index named is there and was built to the end.
SELECT count(*) = coalesce(array_length((:names)::text[], 1), 0) AS built
FROM pg_class c
JOIN pg_index i ON i.indexrelid = c.oid
WHERE c.relname = ANY((:names)::text[]) AND c.relkind = 'i' AND i.indisvalid;
