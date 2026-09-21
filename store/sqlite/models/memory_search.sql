-- name: IndexMemoryFacts
-- The rows of the facts named in the index. A fact indexed again keeps its row,
-- and the text of the index is written after this.
INSERT INTO memory_search (fact_id, kind, partition, class)
SELECT f.id, 'fact', f.partition_id, f.class
FROM facts f
WHERE f.id IN (:fact_ids!)
ON CONFLICT (fact_id) WHERE fact_id IS NOT NULL
DO UPDATE SET class = excluded.class;

-- name: WriteMemoryTextOfFacts
-- The tokens of the facts named in the index, in place of the ones they held.
-- The body holds the text of a fact and the names of the entities it links to,
-- so a fact whose text reads "he moved there" is found by a search for Bob.
-- The entities column holds one token for each entity it links to.
WITH
written AS MATERIALIZED (
    SELECT id, text FROM facts WHERE id IN (:fact_ids!)
),
named AS (
    SELECT fe.fact_id,
           group_concat(e.name, ' ' ORDER BY fe.entity_id) AS names,
           group_concat('e' || fe.entity_id, ' ' ORDER BY fe.entity_id) AS tokens
    FROM fact_entities fe
    JOIN entities e ON e.id = fe.entity_id
    WHERE fe.fact_id IN (SELECT id FROM written)
    GROUP BY fe.fact_id
)
INSERT OR REPLACE INTO memory_fts (rowid, body, entities, kind, partition, conversation)
SELECT s.id, w.text || coalesce(' ' || n.names, ''), coalesce(n.tokens, ''), :kind, :partition, ''
FROM written w
JOIN memory_search s ON s.fact_id = w.id
LEFT JOIN named n ON n.fact_id = w.id;

-- name: IndexMemoryObservation
-- The row of one observation in the index. An observation indexed again keeps
-- its row, and the text of the index is written after this.
INSERT INTO memory_search (observation_id, kind, partition, class)
VALUES (:observation_id, 'observation', :partition, :class)
ON CONFLICT (observation_id) WHERE observation_id IS NOT NULL
DO UPDATE SET class = excluded.class
RETURNING id;

-- name: WriteMemoryText
-- The tokens of one row of the index, in place of the ones it held.
INSERT OR REPLACE INTO memory_fts (rowid, body, entities, kind, partition, conversation)
VALUES (:id, :body, :entities, :kind, :partition, '');

-- name: SearchMemoryText
-- The body and the entities of a record on one scale. BM25 weighs each term by
-- how many records hold it, so a rare word and a rare entity are both strong
-- and a common one of either is weak, and it divides by the length of the
-- field, so a record that names many entities is not held to be about each of
-- them. The entities column carries a tenth of the weight of the body: what a
-- record links to states what it is about, and the words it holds state what
-- it says.
--
-- Every kind is ranked in the one order, so a chunk and a fact compete for a
-- place as two facts do.
SELECT s.kind AS kind, coalesce(s.fact_id, s.observation_id, s.chunk_id) AS record_id,
       bm25(memory_fts, 1.0, 0.1, 0.0, 0.0, 0.0) AS score
FROM memory_fts f
JOIN memory_search s ON s.id = f.rowid
WHERE memory_fts MATCH :match AND s.partition = :partition_id
  AND :filter!where
ORDER BY bm25(memory_fts, 1.0, 0.1, 0.0, 0.0, 0.0) LIMIT :limit;

-- name: SelectRankAttributes
-- What a recall ranks each record named by, apart from the searches that found
-- it. refs is a JSON array of [kind, id] pairs. A record that is not in the
-- partition is absent.
--
-- A chunk takes the time of its document, and it is embedded if it holds an
-- embedding in the model and the dimensions given. A fact takes the day it was
-- observed and its origin. An observation takes the newest day a fact under it
-- was observed, or the time it was last written if no fact under it holds a
-- day.
WITH refs AS MATERIALIZED (
    SELECT json_extract(j.value, '$[0]') AS kind, json_extract(j.value, '$[1]') AS id
    FROM json_each(:refs) j
)
SELECT 'chunk' AS subject_type, c.id AS subject_id, c.tokens AS tokens, d.said_at AS said,
       '' AS origin,
       EXISTS (SELECT 1 FROM embeddings e
               WHERE e.subject_type = 'chunk' AND e.subject_id = c.id
                 AND e.model = :model AND e.dimensions = :dimensions) AS embedded
FROM refs r
JOIN chunks c ON c.id = r.id
JOIN documents d ON d.id = c.document_id AND d.partition_id = :partition_id
WHERE r.kind = 'chunk'
UNION ALL
SELECT 'fact', f.id, f.tokens, f.observed_at, f.origin, 0
FROM refs r
JOIN facts f ON f.id = r.id AND f.partition_id = :partition_id
WHERE r.kind = 'fact'
UNION ALL
SELECT 'observation', o.id, o.tokens,
       coalesce((SELECT max(held.observed_at) FROM observation_facts link
                 JOIN facts held ON held.id = link.fact_id
                 WHERE link.observation_id = o.id AND held.observed_at IS NOT NULL),
                o.updated_at),
       '', 0
FROM refs r
JOIN observations o ON o.id = r.id AND o.partition_id = :partition_id
WHERE r.kind = 'observation';
