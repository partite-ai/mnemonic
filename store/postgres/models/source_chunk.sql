-- name: SelectRecentChunkCosts
-- The chunks of the last turns of a conversation that the filter allows. A
-- chunk holds neither a time nor a tag of its own, so the filter reads the
-- document it came from. The turns are counted over every document of the
-- conversation.
--
-- A turns below zero asks for every turn there is, and a null limit is what
-- reads them all.
SELECT c.id AS id, c.document_id AS document_id, c.idx AS idx,
       c.tokens AS tokens, d.sequence AS sequence
FROM chunks c
JOIN documents d ON d.id = c.document_id
WHERE d.partition_id = :partition_id AND d.conversation = :conversation
  AND :filter!where
  AND d.sequence >= (
      SELECT min(recent.sequence) FROM (
          SELECT sequence FROM documents
          WHERE partition_id = :partition_id AND conversation = :conversation
          ORDER BY sequence DESC
          LIMIT (CASE WHEN :turns < 0 THEN NULL ELSE :turns END)) AS recent)
ORDER BY d.sequence DESC, c.idx;

-- name: SelectSourceChunksBefore
WITH here AS (
    SELECT c.idx AS idx, c.document_id AS document_id, d.partition_id AS partition_id,
           d.conversation AS conversation, d.sequence AS sequence
    FROM chunks c JOIN documents d ON d.id = c.document_id
    WHERE c.id = :chunk_id AND d.partition_id = :partition_id
)
SELECT c.id AS id, c.document_id AS document_id, c.idx AS idx, c.text AS text,
       c.tokens AS tokens, d.sequence AS sequence, d.said_at AS said_at,
       d.speaker_name AS speaker_name, d.speaker_role AS speaker_role
FROM chunks c
JOIN documents d ON d.id = c.document_id
CROSS JOIN here h
WHERE d.partition_id = h.partition_id
  AND (
        (c.document_id = h.document_id AND c.idx < h.idx)
     OR (h.conversation <> '' AND d.conversation = h.conversation
         AND d.sequence < h.sequence)
  )
ORDER BY d.sequence DESC, c.idx DESC
LIMIT :limit;

-- name: SelectSourceChunksAfter
-- The chunks that come after one chunk, nearest first. It is the mirror of
-- SelectSourceChunksBefore, and it walks the other way.
WITH here AS (
    SELECT c.idx AS idx, c.document_id AS document_id, d.partition_id AS partition_id,
           d.conversation AS conversation, d.sequence AS sequence
    FROM chunks c JOIN documents d ON d.id = c.document_id
    WHERE c.id = :chunk_id AND d.partition_id = :partition_id
)
SELECT c.id AS id, c.document_id AS document_id, c.idx AS idx, c.text AS text,
       c.tokens AS tokens, d.sequence AS sequence, d.said_at AS said_at,
       d.speaker_name AS speaker_name, d.speaker_role AS speaker_role
FROM chunks c
JOIN documents d ON d.id = c.document_id
CROSS JOIN here h
WHERE d.partition_id = h.partition_id
  AND (
        (c.document_id = h.document_id AND c.idx > h.idx)
     OR (h.conversation <> '' AND d.conversation = h.conversation
         AND d.sequence > h.sequence)
  )
ORDER BY d.sequence, c.idx
LIMIT :limit;

-- name: SelectSourceChunks
-- The chunks named, in the order they were said, each with who produced its
-- document. One extraction call reads a batch of them.
SELECT c.id AS id, c.document_id AS document_id, c.idx AS idx, c.text AS text,
       c.tokens AS tokens, d.sequence AS sequence, d.said_at AS said_at,
       d.speaker_name AS speaker_name, d.speaker_role AS speaker_role
FROM chunks c
JOIN documents d ON d.id = c.document_id
WHERE c.id = ANY(:chunk_ids) AND d.partition_id = :partition_id
ORDER BY d.sequence, d.id, c.idx;
