-- name: InsertChunk
INSERT INTO chunks (document_id, idx, text, indexed, partition, conversation, tokens)
VALUES (:document_id, :idx, :text, :indexed, :partition, :conversation, :tokens)
RETURNING *;

-- name: SelectChunks
SELECT * FROM chunks
WHERE --<when :chunk_ids.HasValues
  id IN (:chunk_ids!)
--endwhen

-- name: SelectTermCounts
-- How many records hold each term in their body, and how many records the
-- index holds. The triggers on memory_search keep the count of records in one
-- row, so reading it reads no record.
SELECT v.term AS term, v.doc AS records,
       (SELECT records FROM memory_search_count WHERE id = 1) AS total
FROM memory_fts_vocab v
WHERE v.col = 'body' AND v.term IN (:terms!);

-- name: ListDocumentChunks
-- One page of the chunks of a document, in the order they were cut from it.
-- The cursor is the place of a chunk in its document, which is unique there.
SELECT
    c.*,
    printf('%020d', c.idx) AS __cursor,
    lead(c.id) OVER (ORDER BY c.idx :order!) IS NULL AS __last
FROM chunks c
WHERE c.document_id = :document_id
--when :cursor.HasValue
  AND printf('%020d', c.idx) :order!compare :cursor
--endwhen
ORDER BY c.idx :order!
--when :limit.HasValue
LIMIT :limit
--endwhen
;
