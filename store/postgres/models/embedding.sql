-- name: PutChunkEmbeddings
-- The embeddings of a set of chunks, as arrays: the chunk and the vector of one
-- embedding hold the same place in each. What a search narrows on is read from
-- the chunk and its document in the same statement, so a row holds what its
-- chunk holds when it is written. A chunk that is not in the partition writes
-- nothing.
--
-- An embedding of a chunk in the same format stands in the key of the table, so
-- a write that meets one replaces the vector and everything a search narrows
-- on. This both adds and replaces, and a caller that writes a second vector for
-- a chunk needs no removal first.
INSERT INTO embeddings (partition_id, subject_type, model, dimensions, scope_key,
                        scope_value, class, subject_id, active, facts, tags, embedding)
SELECT d.partition_id, 'chunk', :model, :dimensions, '', d.conversation, '', c.id, true, 0,
       coalesce((SELECT jsonb_agg(jsonb_build_array(t.key, t.value))
                 FROM document_tags t WHERE t.document_id = d.id), '[]'::jsonb),
       (w.embedding)::vector
FROM unnest((:chunk_ids)::bigint[],
            (:embeddings)::text[]) AS w(chunk_id, embedding)
JOIN chunks c ON c.id = w.chunk_id
JOIN documents d ON d.id = c.document_id
WHERE d.partition_id = :partition_id
ON CONFLICT (partition_id, subject_type, subject_id, model, dimensions) DO UPDATE
SET scope_key = excluded.scope_key, scope_value = excluded.scope_value,
    class = excluded.class, active = excluded.active, facts = excluded.facts,
    tags = excluded.tags, embedding = excluded.embedding;

-- name: PutFactEmbeddings
-- The embeddings of a set of facts, as PutChunkEmbeddings writes those of
-- chunks. What a search narrows on is read from the fact.
INSERT INTO embeddings (partition_id, subject_type, model, dimensions, scope_key,
                        scope_value, class, subject_id, active, facts, tags, embedding)
SELECT f.partition_id, 'fact', :model, :dimensions,
       f.scope_tag_key, f.scope_tag_value, f.class, f.id,
       f.state = 'active', 0,
       coalesce((SELECT jsonb_agg(jsonb_build_array(t.key, t.value))
                 FROM fact_tags t WHERE t.fact_id = f.id), '[]'::jsonb),
       (w.embedding)::vector
FROM unnest((:fact_ids)::bigint[],
            (:embeddings)::text[]) AS w(fact_id, embedding)
JOIN facts f ON f.id = w.fact_id
WHERE f.partition_id = :partition_id
ON CONFLICT (partition_id, subject_type, subject_id, model, dimensions) DO UPDATE
SET scope_key = excluded.scope_key, scope_value = excluded.scope_value,
    class = excluded.class, active = excluded.active, facts = excluded.facts,
    tags = excluded.tags, embedding = excluded.embedding;

-- name: PutObservationEmbeddings
-- The embeddings of a set of observations, as PutChunkEmbeddings writes those
-- of chunks. What a search narrows on is read from the observation, and its
-- scope tag is its only tag.
INSERT INTO embeddings (partition_id, subject_type, model, dimensions, scope_key,
                        scope_value, class, subject_id, active, facts, tags, embedding)
SELECT o.partition_id, 'observation', :model, :dimensions,
       o.scope_tag_key, o.scope_tag_value, o.class, o.id, true,
       (SELECT count(*) FROM observation_facts held WHERE held.observation_id = o.id),
       jsonb_build_array(jsonb_build_array(o.scope_tag_key, o.scope_tag_value)),
       (w.embedding)::vector
FROM unnest((:observation_ids)::bigint[],
            (:embeddings)::text[]) AS w(observation_id, embedding)
JOIN observations o ON o.id = w.observation_id
WHERE o.partition_id = :partition_id
ON CONFLICT (partition_id, subject_type, subject_id, model, dimensions) DO UPDATE
SET scope_key = excluded.scope_key, scope_value = excluded.scope_value,
    class = excluded.class, active = excluded.active, facts = excluded.facts,
    tags = excluded.tags, embedding = excluded.embedding;

-- name: AddChunkEmbeddings
-- The embeddings of a set of chunks, as PutChunkEmbeddings writes them, while
-- each chunk holds the text its vector was computed from and no embedding in
-- the format. It returns the chunks it wrote to, so a caller counts them. A
-- chunk whose text was written again is passed over, because the vector stands
-- for the text the chunk held before.
INSERT INTO embeddings (partition_id, subject_type, model, dimensions, scope_key,
                        scope_value, class, subject_id, active, facts, tags, embedding)
SELECT d.partition_id, 'chunk', :model, :dimensions, '', d.conversation, '', c.id, true, 0,
       coalesce((SELECT jsonb_agg(jsonb_build_array(t.key, t.value))
                 FROM document_tags t WHERE t.document_id = d.id), '[]'::jsonb),
       (w.embedding)::vector
FROM unnest((:chunk_ids)::bigint[],
            (:texts)::text[],
            (:embeddings)::text[]) AS w(chunk_id, text, embedding)
JOIN chunks c ON c.id = w.chunk_id
JOIN documents d ON d.id = c.document_id
WHERE d.partition_id = :partition_id AND c.text = w.text
ON CONFLICT DO NOTHING
RETURNING subject_id;

-- name: AddFactEmbeddings
-- The embeddings of a set of facts, as AddChunkEmbeddings writes those of
-- chunks.
INSERT INTO embeddings (partition_id, subject_type, model, dimensions, scope_key,
                        scope_value, class, subject_id, active, facts, tags, embedding)
SELECT f.partition_id, 'fact', :model, :dimensions,
       f.scope_tag_key, f.scope_tag_value, f.class, f.id,
       f.state = 'active', 0,
       coalesce((SELECT jsonb_agg(jsonb_build_array(t.key, t.value))
                 FROM fact_tags t WHERE t.fact_id = f.id), '[]'::jsonb),
       (w.embedding)::vector
FROM unnest((:fact_ids)::bigint[],
            (:texts)::text[],
            (:embeddings)::text[]) AS w(fact_id, text, embedding)
JOIN facts f ON f.id = w.fact_id
WHERE f.partition_id = :partition_id AND f.text = w.text
ON CONFLICT DO NOTHING
RETURNING subject_id;

-- name: AddObservationEmbeddings
-- The embeddings of a set of observations, as AddChunkEmbeddings writes those
-- of chunks.
INSERT INTO embeddings (partition_id, subject_type, model, dimensions, scope_key,
                        scope_value, class, subject_id, active, facts, tags, embedding)
SELECT o.partition_id, 'observation', :model, :dimensions,
       o.scope_tag_key, o.scope_tag_value, o.class, o.id, true,
       (SELECT count(*) FROM observation_facts held WHERE held.observation_id = o.id),
       jsonb_build_array(jsonb_build_array(o.scope_tag_key, o.scope_tag_value)),
       (w.embedding)::vector
FROM unnest((:observation_ids)::bigint[],
            (:texts)::text[],
            (:embeddings)::text[]) AS w(observation_id, text, embedding)
JOIN observations o ON o.id = w.observation_id
WHERE o.partition_id = :partition_id AND o.text = w.text
ON CONFLICT DO NOTHING
RETURNING subject_id;

-- name: DeleteEmbeddingsOfSubject
-- Every embedding of one record, whatever format each is in.
DELETE FROM embeddings
WHERE partition_id = :partition_id
  AND subject_type = :subject_type AND subject_id = :subject_id;

-- name: SelectEmbeddingsInFormat
-- The vectors in one format of the records named. A record with no embedding in
-- that format is absent.
SELECT subject_id, embedding::text AS embedding FROM embeddings
WHERE partition_id = :partition_id
  AND subject_type = :subject_type AND subject_id = ANY(:subject_ids)
  AND model = :model AND dimensions = :dimensions;

-- name: SearchEmbeddings
-- The records of one kind nearest a vector, nearest first, among the ones a
-- filter allows. The partition, the kind and the format are the start of the
-- key, and a filter that names a scope tag narrows the key further, so the
-- search computes the distance of the vectors in that range and of no others.
-- A fact that another fact replaced is returned by no search.
--
-- The distance is the cosine distance, which is one minus the cosine of the
-- angle between the two vectors. Nothing here reads the length of a vector, so
-- an embedder that returns vectors of any length is measured correctly.
--
-- The width of the format is written into the statement as a number rather than
-- bound as a parameter, and it gives the vectors of the row and of the search a
-- declared width. An index over the vectors of one width is an index over that
-- expression, and it narrows to that width, so both have to read as they do
-- here for the search to use one. A search of a width no index covers reads
-- every vector the filter allows, which is what every search does until an
-- index is built.
--
-- A search over an index reads the nearest vectors it finds in an order that is
-- near enough, rather than holding back a row until it is sure no nearer one
-- follows. It reads them faster that way, and it reads more of them for the
-- same work, so it finds more of the nearest. near therefore holds what the
-- index gave, and placed puts that in the order of the distance, which is the
-- order this returns. near is materialized so the limit is taken over what the
-- index gave and the order is put back after it.
--
-- The first :seeds rows hold the entities the record links to, as their
-- identities joined by commas: a fact links to its own, and an observation to
-- the entities of the facts under it. The rows after those hold none, so the
-- entities are read for the rows the limit kept and for no others.
WITH near AS MATERIALIZED (
    SELECT e.subject_id AS subject_id,
           e.embedding::vector(:width!) <=> (:vector)::vector(:width!) AS distance
    FROM embeddings e
    WHERE e.partition_id = :partition_id AND e.subject_type = :subject_type
      AND e.model = :model AND e.dimensions = :width!
      AND e.active
      AND :filter!where
    ORDER BY distance
    LIMIT :limit
), placed AS (
    SELECT subject_id, distance, row_number() OVER (ORDER BY distance) AS place
    FROM near
)
SELECT subject_id, distance,
       CASE
           WHEN place > (:seeds)::bigint THEN ''
           WHEN :subject_type = 'fact'::text THEN coalesce(
               (SELECT string_agg(fe.entity_id::text, ',' ORDER BY fe.entity_id)
                FROM fact_entities fe
                WHERE fe.fact_id = placed.subject_id), '')
           WHEN :subject_type = 'observation'::text THEN coalesce(
               (SELECT string_agg(DISTINCT fe.entity_id::text, ',')
                FROM observation_facts held
                JOIN fact_entities fe ON fe.fact_id = held.fact_id
                WHERE held.observation_id = placed.subject_id), '')
           ELSE ''
       END AS entities
FROM placed
ORDER BY distance;

-- name: SelectChunksWithoutEmbedding
-- Up to :limit chunks above :after that hold no embedding in this format, in
-- the order of their identity, with the partition and the text of each.
--
-- A chunk is read if the document it came from asks for an embedding, which the
-- caller states by naming the indexings that do. A chunk of a document that
-- asks for none is passed over, and one that asks for an embedding is read
-- whatever vectors it holds already, so a chunk whose embedding work never ran
-- takes this format.
SELECT c.id AS id, pt.key AS partition_key, c.text AS text
FROM chunks c
JOIN documents d ON d.id = c.document_id
JOIN partitions pt ON pt.id = d.partition_id
WHERE c.id > :after
  AND d.indexing = ANY(:indexing)
  AND NOT EXISTS (
        SELECT 1 FROM embeddings e
        WHERE e.subject_type = 'chunk' AND e.subject_id = c.id
          AND e.model = :model AND e.dimensions = :dimensions
    )
ORDER BY c.id
LIMIT :limit;

-- name: SelectFactsWithoutEmbedding
-- The same for facts, which every one of them takes, so there is no indexing to
-- read.
SELECT f.id AS id, pt.key AS partition_key, f.text AS text
FROM facts f
JOIN partitions pt ON pt.id = f.partition_id
WHERE f.id > :after
  AND NOT EXISTS (
        SELECT 1 FROM embeddings e
        WHERE e.subject_type = 'fact' AND e.subject_id = f.id
          AND e.model = :model AND e.dimensions = :dimensions
    )
ORDER BY f.id
LIMIT :limit;

-- name: SelectObservationsWithoutEmbedding
-- The same for observations.
SELECT o.id AS id, pt.key AS partition_key, o.text AS text
FROM observations o
JOIN partitions pt ON pt.id = o.partition_id
WHERE o.id > :after
  AND NOT EXISTS (
        SELECT 1 FROM embeddings e
        WHERE e.subject_type = 'observation' AND e.subject_id = o.id
          AND e.model = :model AND e.dimensions = :dimensions
    )
ORDER BY o.id
LIMIT :limit;

-- name: DeleteEmbeddingsNotIn
-- Every embedding whose format is none of those given.
DELETE FROM embeddings
WHERE NOT (model || ':' || dimensions::text = ANY(:formats));
