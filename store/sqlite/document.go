package sqlite

import (
	"context"
	"fmt"
	"iter"
	"time"

	"github.com/partite-ai/modelg"
	"github.com/partite-ai/optional"
	"zombiezen.com/go/sqlite"

	"github.com/partite-ai/mnemonic/page"
	"github.com/partite-ai/mnemonic/store"
	"github.com/partite-ai/mnemonic/store/sqlite/models"
)

func (c *conn) putDocument(ctx context.Context, d store.DocumentInput) (store.DocumentID, error) {
	pid, err := c.partitionID(ctx)
	if err != nil {
		return 0, err
	}
	if pid == 0 {
		return 0, fmt.Errorf("write document: partition %q does not exist", c.partition)
	}
	params := &models.DocumentCreateParams{
		PartitionID:  pid,
		ExternalID:   text(d.ExternalID),
		Format:       int64(d.Format),
		Indexing:     int64(d.Indexing),
		MediaType:    d.MediaType,
		SaidAt:       stamp(d.Time),
		IngestedAt:   stamp(time.Now()),
		Conversation: string(d.Conversation),
		Sequence:     d.Sequence,
	}
	if d.Speaker != nil {
		params.SpeakerName = text(d.Speaker.Name)
		params.SpeakerRole = text(string(d.Speaker.Role))
	}
	row, err := c.q.document.InsertDocument(ctx, params)
	if err != nil {
		// The only unique index this insert can break is the one over the
		// external identity of a partition.
		if sqlite.ErrCode(err) == sqlite.ResultConstraintUnique {
			return 0, store.ErrDuplicateExternalID
		}
		return 0, fmt.Errorf("write document: %w", err)
	}
	if len(d.Tags) > 0 {
		pairs := make([][2]string, len(d.Tags))
		for i, t := range d.Tags {
			pairs[i] = [2]string{t.Key, t.Value}
		}
		tags, err := jsonText(pairs)
		if err != nil {
			return 0, err
		}
		if err := c.q.document.InsertDocumentTags(ctx, row.ID, tags); err != nil {
			return 0, fmt.Errorf("write the tags of a document: %w", err)
		}
	}
	return store.DocumentID(row.ID), nil
}

// putChunks writes each chunk as it arrives, and then the work of every chunk
// of the document: one statement for the rows of the pending set, and one for
// each job. It gathers nothing, so the content of a document never sits in
// memory whole.
func (c *conn) putChunks(ctx context.Context, d store.DocumentID, jobs []store.ChunkJob, chunks iter.Seq[store.ChunkInput]) error {
	pid, err := c.partitionID(ctx)
	if err != nil {
		return err
	}
	// The partition and the conversation of the document go on every chunk,
	// because the full-text index reads them from the chunk row.
	doc, err := c.document(ctx, d)
	if err != nil {
		return fmt.Errorf("read the document to chunk: %w", err)
	}
	partition, conversation := partitionToken(pid), conversationToken(doc.Conversation)

	now := stamp(time.Now())
	for in := range chunks {
		_, err := c.q.chunk.InsertChunk(ctx, &models.ChunkCreateParams{
			DocumentID:   int64(d),
			Idx:          int64(in.Index),
			Text:         in.Text,
			Indexed:      flag(in.Indexed),
			Partition:    partition,
			Conversation: conversation,
			Tokens:       int64(in.Tokens),
		})
		if err != nil {
			return fmt.Errorf("write chunk: %w", err)
		}
	}

	err = c.q.extraction.InsertDocumentPendingExtraction(ctx, int64(d), store.ScopeTagKey, now)
	if err != nil {
		return fmt.Errorf("write the chunks that wait for extraction: %w", err)
	}
	for _, j := range jobs {
		err := c.q.job.InsertDocumentChunkJobs(ctx, pid, string(j.Type),
			string(store.RecordChunk), j.Payload, now, int64(d))
		if err != nil {
			return fmt.Errorf("queue the work of the chunks: %w", err)
		}
	}
	return nil
}

// document reads one document of this partition.
func (c *conn) document(ctx context.Context, id store.DocumentID) (store.Document, error) {
	pid, err := c.partitionID(ctx)
	if err != nil {
		return store.Document{}, err
	}
	row, ok, err := found(c.q.document.SelectDocument(ctx, int64(id), pid))
	if err != nil {
		return store.Document{}, fmt.Errorf("read document: %w", err)
	}
	if !ok {
		return store.Document{}, store.ErrNotFound
	}
	return documentFrom(row), nil
}

// documentByExternalID returns the document that holds a key of the
// application's own. The key is unique in a partition, so it names one.
func (c *conn) documentByExternalID(ctx context.Context, externalID string) (store.Document, error) {
	pid, err := c.partitionID(ctx)
	if err != nil {
		return store.Document{}, err
	}
	if pid == 0 {
		return store.Document{}, store.ErrNotFound
	}
	row, ok, err := found(c.q.document.SelectDocumentByExternalID(ctx, pid, externalID))
	if err != nil {
		return store.Document{}, fmt.Errorf("read document by external id: %w", err)
	}
	if !ok {
		return store.Document{}, store.ErrNotFound
	}
	return documentFrom(row), nil
}

// documentFrom turns a row into a document. The row holds the tags of the
// document, so this reads nothing.
func documentFrom(row *models.TaggedDocument) store.Document {
	out := store.Document{
		ID:           store.DocumentID(row.ID),
		ExternalID:   value(row.ExternalID),
		Format:       store.Format(row.Format),
		Indexing:     store.Indexing(row.Indexing),
		MediaType:    row.MediaType,
		Time:         row.SaidAt,
		IngestedAt:   row.IngestedAt,
		Conversation: store.ConversationID(row.Conversation),
		Sequence:     row.Sequence,
	}
	if name, role := value(row.SpeakerName), value(row.SpeakerRole); name != "" || role != "" {
		out.Speaker = &store.Speaker{Name: name, Role: store.SpeakerRole(role)}
	}
	if len(row.Tags) > 0 {
		out.Tags = row.Tags
	}
	return out
}

// deleteDocument removes a document. Its chunks and its facts go with it
// through the foreign keys, and the triggers on chunks take the work and the
// embeddings that named them.
func (c *conn) deleteDocument(ctx context.Context, id store.DocumentID) error {
	pid, err := c.partitionID(ctx)
	if err != nil {
		return err
	}
	if pid == 0 {
		return nil
	}
	if err := c.beforeFactRemoval(ctx, models.FactSelection{Partition: pid, Document: int64(id)}); err != nil {
		return err
	}
	if err := c.q.document.DeleteDocument(ctx, int64(id), pid); err != nil {
		return fmt.Errorf("remove document: %w", err)
	}
	return nil
}

// stamp is a time as the store keeps it: the moment in UTC.
//
// A time is stored as text and it is compared as text, so the offset has to be
// the same on every row. A time that is not known is the zero time, which is
// the first moment there is and reads back as the zero time.
func stamp(t time.Time) time.Time {
	return t.UTC()
}

// text is a column that holds a string or null. An application that has no
// value supplies the empty string, which is stored as null.
func text(s string) optional.Optional[string] {
	if s == "" {
		return optional.Nil[string]()
	}
	return optional.Of(s)
}

func flag(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// chunksOf returns one page of the chunks of a document.
func (c *conn) chunksOf(ctx context.Context, id store.DocumentID, p store.ChunkSearch) (page.Set[store.Chunk], error) {
	var out page.Set[store.Chunk]
	held, err := c.document(ctx, id)
	if err != nil {
		return out, err
	}
	cursor, limit := cursorOf(p.Cursor), limitOf(p.Limit)
	rows, err := c.q.chunk.ListDocumentChunks(ctx, order(p.Order), int64(id), cursor, limit)
	if err != nil {
		return out, fmt.Errorf("read the chunks of a document: %w", err)
	}
	for row := range rows.Rows() {
		out.Records = append(out.Records, store.Chunk{
			ID:       store.ChunkID(row.ID),
			Document: id,
			Index:    int(row.Idx),
			Text:     row.Text,
			Tokens:   int(row.Tokens),
			Sequence: held.Sequence,
			Time:     held.Time,
			Tags:     held.Tags,
		})
	}
	out.Cursor, _ = rows.EndCursor()
	out.Last = rows.IsLast()
	return out, nil
}

// listDocuments returns one page of the documents of this partition.
func (c *conn) listDocuments(ctx context.Context, p store.DocumentSearch) (page.Set[store.Document], error) {
	var out page.Set[store.Document]
	pid, err := c.partitionID(ctx)
	if err != nil || pid == 0 {
		out.Last = true
		return out, err
	}
	search, ok, err := c.memorySearchFor(ctx, p.Search)
	if err != nil || !ok {
		out.Last = true
		return out, err
	}
	cursor, limit := cursorOf(p.Cursor), limitOf(p.Limit)
	conversation, key, value := documentFilters(p)
	rows, err := c.q.document.ListDocuments(ctx, documentSort(p.Sort), order(p.Order),
		pid, cursor, conversation, key, value, search, limit)
	if err != nil {
		return out, fmt.Errorf("list the documents of a partition: %w", err)
	}
	for row := range rows.Rows() {
		out.Records = append(out.Records, documentFrom(row))
	}
	out.Cursor, _ = rows.EndCursor()
	out.Last = rows.IsLast()
	return out, nil
}

// countDocuments returns how many documents the search matches.
func (c *conn) countDocuments(ctx context.Context, p store.DocumentSearch) (int, error) {
	pid, err := c.partitionID(ctx)
	if err != nil || pid == 0 {
		return 0, err
	}
	search, ok, err := c.memorySearchFor(ctx, p.Search)
	if err != nil || !ok {
		return 0, err
	}
	conversation, key, value := documentFilters(p)
	n, err := c.q.document.CountDocuments(ctx, pid, conversation, key, value, search)
	if err != nil {
		return 0, fmt.Errorf("count the documents of a partition: %w", err)
	}
	return int(n), nil
}

// documentFilters turns what narrows a list into what the query reads.
func documentFilters(p store.DocumentSearch) (conversation, key, value optional.Optional[string]) {
	conversation, key, value = optional.Nil[string](), optional.Nil[string](), optional.Nil[string]()
	if p.Conversation.HasValue() {
		conversation = optional.Of(string(p.Conversation.Value()))
	}
	if p.Tag.HasValue() {
		held := p.Tag.Value()
		key, value = optional.Of(held.Key), optional.Of(held.Value)
	}
	return conversation, key, value
}

// documentSort turns what a caller asked for into what a query writes.
func documentSort(s store.DocumentSort) models.DocumentSort {
	if s == store.DocumentByIngest {
		return models.DocumentByIngest
	}
	return models.DocumentByTime
}

// deleteConversation removes every document of one conversation, in one
// statement. Their chunks and their facts go with them through the foreign
// keys.
func (c *conn) deleteConversation(ctx context.Context, id store.ConversationID) (int, error) {
	pid, err := c.partitionID(ctx)
	if err != nil || pid == 0 {
		return 0, err
	}
	n, err := c.q.document.SelectConversationSizeInDocuments(ctx, pid, string(id))
	if err != nil {
		return 0, fmt.Errorf("count the documents of a conversation: %w", err)
	}
	if n == 0 {
		return 0, nil
	}
	going := models.FactSelection{Partition: pid, Conversation: string(id)}
	if err := c.beforeFactRemoval(ctx, going); err != nil {
		return 0, err
	}
	if err := c.q.document.DeleteConversationDocuments(ctx, pid, string(id)); err != nil {
		return 0, fmt.Errorf("remove the documents of a conversation: %w", err)
	}
	return int(n), nil
}

// deleteDocumentsByTag removes every document that holds one tag. Their chunks
// and their facts go with them through the foreign keys.
func (c *conn) deleteDocumentsByTag(ctx context.Context, t store.Tag) (int, error) {
	pid, err := c.partitionID(ctx)
	if err != nil || pid == 0 {
		return 0, err
	}
	n, err := c.q.document.CountDocumentsByTag(ctx, pid, t.Key, t.Value)
	if err != nil {
		return 0, fmt.Errorf("count the documents of a tag: %w", err)
	}
	if n == 0 {
		return 0, nil
	}
	going := models.FactSelection{Partition: pid, DocumentTag: &models.Tag{Key: t.Key, Value: t.Value}}
	if err := c.beforeFactRemoval(ctx, going); err != nil {
		return 0, err
	}
	if err := c.q.document.DeleteDocumentsByTag(ctx, pid, t.Key, t.Value); err != nil {
		return 0, fmt.Errorf("remove the documents of a tag: %w", err)
	}
	return int(n), nil
}

// latestDocumentID returns the highest document identity in the partition,
// which a scope takes as its ingest watermark.
func (c *conn) latestDocumentID(ctx context.Context) (store.DocumentID, error) {
	pid, err := c.partitionID(ctx)
	if err != nil || pid == 0 {
		return 0, err
	}
	id, err := c.q.document.SelectLatestDocumentID(ctx, pid)
	if err != nil {
		return 0, fmt.Errorf("read the highest document identity: %w", err)
	}
	return store.DocumentID(id), nil
}

// tagsOfDocuments returns the tags of each document named, under the document
// they belong to. The tags of a chunk are the tags of its document, so every
// read that returns chunks reads them here.
func (c *conn) tagsOfDocuments(ctx context.Context, ids modelg.InValues) (map[int64][]store.Tag, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := c.q.document.SelectDocumentTags(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("read the tags of documents: %w", err)
	}
	out := make(map[int64][]store.Tag, len(ids))
	for _, r := range rows {
		out[r.DocumentID] = append(out[r.DocumentID],
			store.Tag{Key: r.Key, Value: r.Value})
	}
	return out, nil
}
