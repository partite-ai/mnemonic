-- name: InsertChunkEmbedding
-- The embedding of one chunk, with what a search narrows on read from the
-- chunk and its document. A chunk that is not in the partition writes nothing.
INSERT INTO embeddings (partition_id, subject_type, model, dimensions, scope_key,
                        scope_value, class, subject_id, active, facts, tags, embedding)
SELECT d.partition_id, 'chunk', :model, :dimensions, '', d.conversation, '', c.id, 1, 0,
       (SELECT json_group_array(json_array(t.key, t.value))
        FROM document_tags t WHERE t.document_id = d.id),
       :embedding
FROM chunks c
JOIN documents d ON d.id = c.document_id
WHERE c.id = :chunk_id AND d.partition_id = :partition_id;

-- name: InsertFactEmbedding
-- The embedding of one fact, with what a search narrows on read from the fact.
-- A fact that is not in the partition writes nothing.
INSERT INTO embeddings (partition_id, subject_type, model, dimensions, scope_key,
                        scope_value, class, subject_id, active, facts, tags, embedding)
SELECT f.partition_id, 'fact', :model, :dimensions,
       f.scope_tag_key, f.scope_tag_value, f.class, f.id,
       f.state = 'active', 0,
       (SELECT json_group_array(json_array(t.key, t.value))
        FROM fact_tags t WHERE t.fact_id = f.id),
       :embedding
FROM facts f
WHERE f.id = :fact_id AND f.partition_id = :partition_id;

-- name: InsertObservationEmbedding
-- The embedding of one observation, with what a search narrows on read from the
-- observation. Its scope tag is its only tag. An observation that is not in the
-- partition writes nothing.
INSERT INTO embeddings (partition_id, subject_type, model, dimensions, scope_key,
                        scope_value, class, subject_id, active, facts, tags, embedding)
SELECT o.partition_id, 'observation', :model, :dimensions,
       o.scope_tag_key, o.scope_tag_value, o.class, o.id, 1,
       (SELECT count(*) FROM observation_facts held WHERE held.observation_id = o.id),
       json_array(json_array(o.scope_tag_key, o.scope_tag_value)),
       :embedding
FROM observations o
WHERE o.id = :observation_id AND o.partition_id = :partition_id;

-- name: AddChunkEmbedding
-- The embedding of one chunk, as InsertChunkEmbedding writes it, while the chunk
-- holds the text given and no embedding in the format. It returns the chunk it
-- wrote to, and nothing where it wrote none.
INSERT INTO embeddings (partition_id, subject_type, model, dimensions, scope_key,
                        scope_value, class, subject_id, active, facts, tags, embedding)
SELECT d.partition_id, 'chunk', :model, :dimensions, '', d.conversation, '', c.id, 1, 0,
       (SELECT json_group_array(json_array(t.key, t.value))
        FROM document_tags t WHERE t.document_id = d.id),
       :embedding
FROM chunks c
JOIN documents d ON d.id = c.document_id
WHERE c.id = :chunk_id AND d.partition_id = :partition_id AND c.text = :text
ON CONFLICT DO NOTHING
RETURNING subject_id;

-- name: AddFactEmbedding
-- The embedding of one fact, as InsertFactEmbedding writes it, while the fact
-- holds the text given and no embedding in the format.
INSERT INTO embeddings (partition_id, subject_type, model, dimensions, scope_key,
                        scope_value, class, subject_id, active, facts, tags, embedding)
SELECT f.partition_id, 'fact', :model, :dimensions,
       f.scope_tag_key, f.scope_tag_value, f.class, f.id,
       f.state = 'active', 0,
       (SELECT json_group_array(json_array(t.key, t.value))
        FROM fact_tags t WHERE t.fact_id = f.id),
       :embedding
FROM facts f
WHERE f.id = :fact_id AND f.partition_id = :partition_id AND f.text = :text
ON CONFLICT DO NOTHING
RETURNING subject_id;

-- name: AddObservationEmbedding
-- The embedding of one observation, as InsertObservationEmbedding writes it,
-- while the observation holds the text given and no embedding in the format. An
-- observation whose text was written again is passed over, because the vector
-- stands for the text it held before.
INSERT INTO embeddings (partition_id, subject_type, model, dimensions, scope_key,
                        scope_value, class, subject_id, active, facts, tags, embedding)
SELECT o.partition_id, 'observation', :model, :dimensions,
       o.scope_tag_key, o.scope_tag_value, o.class, o.id, 1,
       (SELECT count(*) FROM observation_facts held WHERE held.observation_id = o.id),
       json_array(json_array(o.scope_tag_key, o.scope_tag_value)),
       :embedding
FROM observations o
WHERE o.id = :observation_id AND o.partition_id = :partition_id AND o.text = :text
ON CONFLICT DO NOTHING
RETURNING subject_id;

-- name: DeleteEmbedding
DELETE FROM embeddings
WHERE subject_type = :subject_type AND subject_id = :subject_id
  AND model = :model AND dimensions = :dimensions;

-- name: DeleteEmbeddingsOfSubject
-- Every embedding of one record, whatever format each is in.
DELETE FROM embeddings
WHERE subject_type = :subject_type AND subject_id = :subject_id;

-- name: SelectEmbeddingsInFormat
-- The vectors in one format of the records named. A record with no embedding in
-- that format is absent.
SELECT subject_id, embedding FROM embeddings
WHERE subject_type = :subject_type AND subject_id IN (:subject_ids!)
  AND model = :model AND dimensions = :dimensions;

-- name: SearchEmbeddings
-- The records of one kind nearest a vector, nearest first, among the ones a
-- filter allows. The partition, the kind and the format are the start of the
-- key, and a filter that names a scope tag narrows the key further, so the
-- search computes the distance of the vectors in that range and of no others.
-- A fact that another fact replaced is returned by no search.
--
-- The first :seeds rows hold the entities the record links to, as their
-- identities joined by commas: a fact links to its own, and an observation to
-- the entities of the facts under it. The rows after those hold none, so the
-- entities are read for the rows the limit kept and for no others.
WITH near AS (
    SELECT e.subject_id AS subject_id,
           vec_distance_cosine(e.embedding, :vector) AS distance
    FROM embeddings e
    WHERE e.partition_id = :partition_id AND e.subject_type = :subject_type
      AND e.model = :model AND e.dimensions = :dimensions
      AND e.active = 1
      AND :filter!where
    ORDER BY distance
    LIMIT :limit
), placed AS (
    SELECT subject_id, distance, row_number() OVER (ORDER BY distance) AS place
    FROM near
)
SELECT subject_id, distance,
       CASE
           WHEN place > :seeds THEN ''
           WHEN :subject_type = 'fact' THEN coalesce(
               (SELECT group_concat(fe.entity_id) FROM fact_entities fe
                WHERE fe.fact_id = placed.subject_id), '')
           WHEN :subject_type = 'observation' THEN coalesce(
               (SELECT group_concat(DISTINCT fe.entity_id)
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
  AND d.indexing IN (:indexing!)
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
DELETE FROM embeddings WHERE model || ':' || dimensions NOT IN (:formats!);
