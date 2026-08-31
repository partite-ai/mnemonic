-- name: InsertChunks
-- The chunks of one document, as four arrays: the fields of one chunk hold the
-- same place in each. The document, the partition and the conversation are the
-- same for every chunk of the call.
INSERT INTO chunks (document_id, idx, text, indexed, partition_id, conversation, tokens)
SELECT :document_id, w.idx, w.text, w.indexed, :partition_id, :conversation, w.tokens
FROM unnest((:idxs)::bigint[],
            (:texts)::text[],
            (:indexed)::boolean[],
            (:tokens)::bigint[]) AS w(idx, text, indexed, tokens);

-- name: SelectChunks
SELECT * FROM chunks
WHERE --<when :chunk_ids.HasValues
  id = ANY(:chunk_ids)
--endwhen

-- name: SelectQueryTermStats
-- The terms of a query, in the order the query wrote them, each with the share
-- of the records that hold it, whether any record holds it, and how many
-- records the index holds.
--
-- The text goes through the same configuration as the indexes a search reads,
-- so the terms it gives are the lexemes those indexes hold. A query split any
-- other way looks up a term the index never wrote. The order is the place each
-- term first takes in the text: a search breaks a tie between two terms that
-- the same share of records hold by which came first, and that tie has to break
-- the same way every time.
--
-- An ANALYZE of the table collects the lexemes that most rows of a tsvector
-- column hold, with the share of the rows that hold each one. A search reads
-- that rather than counting rows: the catalog holds it, and counting would read
-- the index for every word of every query.
--
-- The catalog writes more frequencies than it writes lexemes, the last of them
-- describing the column rather than any one lexeme. Each frequency is read by
-- the place its lexeme takes, so the ones past the end are never read.
--
-- A term the catalog does not name is in too few rows to be collected, and the
-- probe says whether any record holds it: a term no record holds matches
-- nothing, so a search that kept it would search for nothing, and it would take
-- the place of a term that matches something. The probe reads the index of the
-- terms and no record.
--
-- Splitting the text and reading the catalog are one statement, because a store
-- of this kind answers over a network and a search would otherwise ask twice.
WITH lex AS (
    SELECT t.lexeme AS term, t.positions[1] AS at
    FROM unnest(to_tsvector('mnemonic', :text)) AS t
),
common AS (
    SELECT e.term AS term, s.most_common_elem_freqs[e.n] AS share
    FROM pg_stats s
    CROSS JOIN LATERAL unnest(s.most_common_elems::text::text[])
        WITH ORDINALITY AS e(term, n)
    WHERE s.schemaname = current_schema()
      AND s.tablename = 'memory_search'
      AND s.attname = 'search'
)
SELECT l.term AS term,
       coalesce(max(c.share), 0)::double precision AS share,
       (count(c.term) > 0 OR EXISTS (
            SELECT 1 FROM memory_search m
            WHERE m.search @@ plainto_tsquery('mnemonic', l.term))) AS held,
       greatest((SELECT held.reltuples FROM pg_class held
                      WHERE held.oid = 'memory_search'::regclass), 0)::bigint AS total
FROM lex l
LEFT JOIN common c ON c.term = l.term
GROUP BY l.at, l.term
ORDER BY l.at, l.term;

-- name: ListDocumentChunks
-- One page of the chunks of a document, in the order they were cut from it.
-- The cursor is the place of a chunk in its document, which is unique there.
SELECT
    c.*,
    lpad(c.idx::text, 20, '0') AS __cursor,
    lead(c.id) OVER (ORDER BY c.idx :order!) IS NULL AS __last
FROM chunks c
WHERE c.document_id = :document_id
--when :cursor.HasValue
  AND lpad(c.idx::text, 20, '0') :order!compare :cursor
--endwhen
ORDER BY c.idx :order!
--when :limit.HasValue
LIMIT :limit
--endwhen
;

-- name: SelectQueryTerms
-- The terms of a text, in the order the text holds them and each one time. The
-- configuration is the one the index a search reads was written with.
--
-- The text goes through the same configuration as the indexes a search reads,
-- so the terms it gives are the lexemes those indexes hold. A query split any
-- other way looks up a term the index never wrote.
--
-- The order is the place each term first holds in the text. A search breaks a
-- tie between two terms that the same share of records hold by which came
-- first, and that tie has to break the same way every time.
SELECT t.lexeme AS term
FROM unnest(to_tsvector((:config)::regconfig, :text)) AS t
ORDER BY t.positions[1], t.lexeme;
