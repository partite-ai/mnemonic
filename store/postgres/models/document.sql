-- name: InsertDocument
INSERT INTO documents (
    partition_id, external_id, format, indexing, media_type, said_at,
    ingested_at, conversation, sequence, speaker_name, speaker_role
) VALUES (
    :partition_id, :external_id, :format, :indexing, :media_type, :said_at,
    :ingested_at, :conversation, :sequence, :speaker_name, :speaker_role
)
RETURNING *;

-- name: InsertDocumentTags
-- The tags of a document, as an array of keys beside an array of values: the
-- key and the value of one tag hold the same place in each. A tag that is
-- there already stands.
INSERT INTO document_tags (document_id, key, value)
SELECT :document_id, t.key, t.value
FROM unnest((:keys)::text[], (:values)::text[]) AS t(key, value)
ON CONFLICT DO NOTHING;

-- name: DeleteDocument
DELETE FROM documents WHERE id = :document_id AND partition_id = :partition_id;

-- name: SelectDocuments
SELECT * FROM documents
WHERE --<when :document_ids.HasValues
  id = ANY(:document_ids)
--endwhen

-- name: SelectDocument
-- One document, with its tags as a JSON array on the row.
SELECT d.*,
    (SELECT jsonb_agg(jsonb_build_object('key', t.key, 'value', t.value)
                           ORDER BY t.key, t.value)
          FROM document_tags t WHERE t.document_id = d.id)::text AS tags
FROM documents d
WHERE d.id = :document_id AND d.partition_id = :partition_id;

-- name: SelectDocumentByExternalID
-- The document that holds an external identity, with its tags as a JSON array
-- on the row.
SELECT d.*,
    (SELECT jsonb_agg(jsonb_build_object('key', t.key, 'value', t.value)
                           ORDER BY t.key, t.value)
          FROM document_tags t WHERE t.document_id = d.id)::text AS tags
FROM documents d
WHERE d.partition_id = :partition_id AND d.external_id = :external_id;

-- name: SelectDocumentTags
-- The tags of the documents named, under the document each one belongs to.
SELECT document_id, key, value FROM document_tags
WHERE document_id = ANY(:document_ids)
ORDER BY document_id, key, value;

-- name: ListDocuments
-- One page of the documents of a partition, each with its tags as a JSON array
-- on the row. A search matches the text of a document, which is the text of the
-- chunks it was cut into.
--
-- A preview of more than zero characters reads that many from the start of the
-- first chunk of each document, and says whether the document has more text
-- than that: a first chunk longer than the cut, or a chunk after it. The CASE
-- keeps both reads out of a list that did not ask for a preview.
SELECT
    d.*,
    (SELECT jsonb_agg(jsonb_build_object('key', t.key, 'value', t.value)
                           ORDER BY t.key, t.value)
          FROM document_tags t WHERE t.document_id = d.id)::text AS tags,
    CASE WHEN :preview > 0 THEN
        coalesce((SELECT left(c.text, :preview) FROM chunks c
                  WHERE c.document_id = d.id ORDER BY c.idx LIMIT 1), '')
    ELSE '' END AS preview,
    CASE WHEN :preview > 0 THEN
        EXISTS (SELECT 1 FROM chunks c WHERE c.document_id = d.id
                AND (c.idx > 0 OR length(c.text) > :preview))
    ELSE false END AS preview_truncated,
    :sort! AS __cursor,
    lead(d.id) OVER (ORDER BY :sort! :order!) IS NULL AS __last
FROM documents d
WHERE d.partition_id = :partition_id
--when :cursor.HasValue
  AND :sort! :order!compare :cursor
--endwhen
--when :conversation.HasValue
  AND d.conversation = :conversation
--endwhen
--when :tag_key.HasValue
  AND EXISTS (SELECT 1 FROM document_tags t
              WHERE t.document_id = d.id AND t.key = :tag_key AND t.value = :tag_value)
--endwhen
--when :search.HasValue
  AND d.id IN (SELECT c.document_id FROM chunks c
               JOIN memory_search ms ON ms.chunk_id = c.id
               WHERE :search!where)
--endwhen
ORDER BY :sort! :order!
--when :limit.HasValue
LIMIT :limit
--endwhen
;

-- name: CountDocuments
SELECT count(*) FROM documents d
WHERE d.partition_id = :partition_id
--when :conversation.HasValue
  AND d.conversation = :conversation
--endwhen
--when :tag_key.HasValue
  AND EXISTS (SELECT 1 FROM document_tags t
              WHERE t.document_id = d.id AND t.key = :tag_key AND t.value = :tag_value)
--endwhen
--when :search.HasValue
  AND d.id IN (SELECT c.document_id FROM chunks c
               JOIN memory_search ms ON ms.chunk_id = c.id
               WHERE :search!where)
--endwhen
;

-- name: SelectConversationSizeInDocuments
SELECT count(*) FROM documents
WHERE partition_id = :partition_id AND conversation = :conversation;

-- name: DeleteConversationDocuments
-- Every document of one conversation. The chunks and the facts of each go with
-- it through the foreign keys, and the triggers on chunks take the work and the
-- embeddings that named them.
DELETE FROM documents
WHERE partition_id = :partition_id AND conversation = :conversation;

-- name: CountDocumentsByTag
SELECT count(*) FROM documents d
WHERE d.partition_id = :partition_id
  AND EXISTS (SELECT 1 FROM document_tags t
              WHERE t.document_id = d.id AND t.key = :key AND t.value = :value);

-- name: DeleteDocumentsByTag
-- Every document of a partition that carries one tag. The chunks and the facts
-- of each go with it through the foreign keys.
DELETE FROM documents
WHERE partition_id = :partition_id
  AND id IN (SELECT document_id FROM document_tags WHERE key = :key AND value = :value);
