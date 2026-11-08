package sqlite

import (
	"context"
	"fmt"

	"github.com/partite-ai/modelg"

	"github.com/partite-ai/mnemonic/store"
	"github.com/partite-ai/mnemonic/store/sqlite/models"
)

// precedingChunks returns the chunks that come before one chunk, nearest first.
//
// Before means earlier in the same document, and then the documents earlier in
// the same conversation. Both sides of the comparison read the conversation
// from the documents table, so how that column is written does not matter here.
func (c *conn) precedingChunks(ctx context.Context, id store.ChunkID, limit int) ([]store.SourceChunk, error) {
	if limit < 1 {
		return nil, nil
	}
	pid, err := c.partitionID(ctx)
	if err != nil || pid == 0 {
		return nil, err
	}
	rows, err := c.q.sourceChunk.SelectSourceChunksBefore(ctx, pid, int64(id), int64(limit))
	if err != nil {
		return nil, fmt.Errorf("read the chunks before a chunk: %w", err)
	}
	return c.sourceChunksOf(ctx, rows)
}

// followingChunks returns the chunks that come after one chunk, nearest first.
// It is the mirror of precedingChunks, and it walks the other way.
func (c *conn) followingChunks(ctx context.Context, id store.ChunkID, limit int) ([]store.SourceChunk, error) {
	if limit < 1 {
		return nil, nil
	}
	pid, err := c.partitionID(ctx)
	if err != nil || pid == 0 {
		return nil, err
	}
	rows, err := c.q.sourceChunk.SelectSourceChunksAfter(ctx, pid, int64(id), int64(limit))
	if err != nil {
		return nil, fmt.Errorf("read the chunks after a chunk: %w", err)
	}
	return c.sourceChunksOf(ctx, rows)
}

// sourceChunks returns the chunks named, in the order they were said.
func (c *conn) sourceChunks(ctx context.Context, ids []store.ChunkID) ([]store.SourceChunk, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	pid, err := c.partitionID(ctx)
	if err != nil || pid == 0 {
		return nil, err
	}
	rows, err := c.q.sourceChunk.SelectSourceChunks(ctx, pid, inValues(ids))
	if err != nil {
		return nil, fmt.Errorf("read the chunks of a batch: %w", err)
	}
	return c.sourceChunksOf(ctx, rows)
}

// sourceChunksOf turns the rows of a chunk read into chunks, with the tags and
// the speaker of the document each one came from.
func (c *conn) sourceChunksOf(ctx context.Context, rows []*models.SourceChunk) ([]store.SourceChunk, error) {
	var docIDs modelg.InValues
	for _, r := range rows {
		docIDs = append(docIDs, r.DocumentID)
	}
	tags, err := c.tagsOfDocuments(ctx, docIDs)
	if err != nil {
		return nil, err
	}
	out := make([]store.SourceChunk, 0, len(rows))
	for _, r := range rows {
		one := store.SourceChunk{Chunk: store.Chunk{
			ID:       store.ChunkID(r.ID),
			Document: store.DocumentID(r.DocumentID),
			Index:    int(r.Idx),
			Text:     r.Text,
			Tokens:   int(r.Tokens),
			Sequence: r.Sequence,
			Time:     r.SaidAt,
			Tags:     tags[r.DocumentID],
		}}
		name, role := value(r.SpeakerName), value(r.SpeakerRole)
		if name != "" || role != "" {
			one.Speaker = &store.Speaker{Name: name, Role: store.SpeakerRole(role)}
		}
		out = append(out, one)
	}
	return out, nil
}
