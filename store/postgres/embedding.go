package postgres

import (
	"context"

	"errors"
	"fmt"
	"time"

	"github.com/partite-ai/mnemonic/store"
	"github.com/partite-ai/mnemonic/store/postgres/models"
)

// An embeddingBatch gathers the embeddings written in one call by the format
// and the kind of record they belong to.
//
// A statement writes the embeddings of one kind of record in one format,
// because what a search narrows on is read from the record and each kind holds
// it in a table of its own. A call that writes one kind in one format therefore
// costs one statement, whatever the number of records.
type embeddingBatch struct {
	// order holds each group in the order its first embedding arrived, so the
	// statements run in the order the caller gave.
	order []embeddingGroup
	at    map[embeddingGroup]int

	ids   []models.IDs
	texts []models.Names
	// vectors holds each vector as the text that PostgreSQL reads as a vector.
	vectors []models.Names
}

// An embeddingGroup is the format and the kind of record that one statement
// writes for.
type embeddingGroup struct {
	model      string
	dimensions int64
	record     store.RecordType
}

// add puts one embedding in the group it belongs to.
func (b *embeddingBatch) add(record store.RecordType, e store.Embedding, id int64, text string) error {
	size := len(e.Vector)
	if size == 0 {
		return errors.New("write embedding: a vector of no dimensions")
	}
	if size != e.Format.Dimensions {
		return fmt.Errorf("write embedding: a format of %d dimensions with a vector of %d",
			e.Format.Dimensions, size)
	}
	switch record {
	case store.RecordChunk, store.RecordFact, store.RecordObservation:
	default:
		return fmt.Errorf("write embedding: a %s holds no embedding", record)
	}
	key := embeddingGroup{model: e.Format.Model, dimensions: int64(size), record: record}
	at, held := b.at[key]
	if !held {
		if b.at == nil {
			b.at = map[embeddingGroup]int{}
		}
		at = len(b.order)
		b.at[key] = at
		b.order = append(b.order, key)
		b.ids = append(b.ids, nil)
		b.texts = append(b.texts, nil)
		b.vectors = append(b.vectors, nil)
	}
	b.ids[at] = append(b.ids[at], id)
	b.texts[at] = append(b.texts[at], text)
	b.vectors[at] = append(b.vectors[at], models.FormatVector(e.Vector))
	return nil
}

// putEmbeddings writes the embedding of each record given, in place of the one
// it holds in the same format.
func (c *conn) putEmbeddings(ctx context.Context, es []store.RecordEmbedding) error {
	if len(es) == 0 {
		return nil
	}
	pid, err := c.partitionID(ctx)
	if err != nil {
		return err
	}
	if pid == 0 {
		return fmt.Errorf("write embedding: partition %q does not exist", c.partition)
	}
	var batch embeddingBatch
	for _, e := range es {
		if err := batch.add(e.Ref.Type, e.Embedding, e.Ref.ID, ""); err != nil {
			return err
		}
	}
	for at, group := range batch.order {
		ids, vectors := batch.ids[at], batch.vectors[at]
		switch group.record {
		case store.RecordChunk:
			err = c.q.embedding.PutChunkEmbeddings(ctx, group.model, group.dimensions, ids, vectors, pid)
		case store.RecordFact:
			err = c.q.embedding.PutFactEmbeddings(ctx, group.model, group.dimensions, ids, vectors, pid)
		case store.RecordObservation:
			err = c.q.embedding.PutObservationEmbeddings(ctx, group.model, group.dimensions, ids, vectors, pid)
		}
		if err != nil {
			return fmt.Errorf("write embedding: %w", err)
		}
	}
	return nil
}

// addEmbeddings writes each embedding to its record while the record holds the
// text it was computed from and no embedding in its format, and returns how
// many it wrote.
func (c *conn) addEmbeddings(ctx context.Context, es []store.TextEmbedding) (int, error) {
	if len(es) == 0 {
		return 0, nil
	}
	pid, err := c.partitionID(ctx)
	if err != nil {
		return 0, err
	}
	if pid == 0 {
		return 0, fmt.Errorf("write embedding: partition %q does not exist", c.partition)
	}
	var batch embeddingBatch
	for _, e := range es {
		if err := batch.add(e.Ref.Type, e.Embedding, e.Ref.ID, e.Text); err != nil {
			return 0, err
		}
	}
	written := 0
	for at, group := range batch.order {
		ids, texts, vectors := batch.ids[at], batch.texts[at], batch.vectors[at]
		// A record that holds the format already, holds other text, or is gone
		// is not returned, so the count is of the rows the statement wrote.
		var held []int64
		switch group.record {
		case store.RecordChunk:
			held, err = c.q.embedding.AddChunkEmbeddings(ctx, group.model, group.dimensions, ids, texts, vectors, pid)
		case store.RecordFact:
			held, err = c.q.embedding.AddFactEmbeddings(ctx, group.model, group.dimensions, ids, texts, vectors, pid)
		case store.RecordObservation:
			held, err = c.q.embedding.AddObservationEmbeddings(ctx, group.model, group.dimensions, ids, texts, vectors, pid)
		}
		if err != nil {
			return written, fmt.Errorf("write embedding: %w", err)
		}
		written += len(held)
	}
	return written, nil
}

// records reads the rows behind a set of references.
//
// A conclusion has no table yet. A chunk comes back without its tags, and a
// fact comes back with them.
func (c *conn) records(ctx context.Context, refs []store.RecordRef) (store.RecordSet, error) {
	var out store.RecordSet
	var ids models.IDs
	var factIDs []store.FactID
	var observationIDs []store.ObservationID
	for _, r := range refs {
		switch r.Type {
		case store.RecordChunk:
			ids = append(ids, r.ID)
		case store.RecordFact:
			factIDs = append(factIDs, store.FactID(r.ID))
		case store.RecordObservation:
			observationIDs = append(observationIDs, store.ObservationID(r.ID))
		}
	}
	if len(factIDs) > 0 {
		var err error
		if out.Facts, err = c.facts(ctx, factIDs); err != nil {
			return out, err
		}
	}
	if len(observationIDs) > 0 {
		var err error
		if out.Observations, err = c.observations(ctx, observationIDs); err != nil {
			return out, err
		}
	}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := c.q.chunk.SelectChunks(ctx, ids)
	if err != nil {
		return out, fmt.Errorf("read chunks: %w", err)
	}
	if len(rows) == 0 {
		return out, nil
	}

	// A chunk takes its time from the document it came from.
	var docIDs models.IDs
	seen := make(map[int64]bool)
	for _, r := range rows {
		if !seen[r.DocumentID] {
			seen[r.DocumentID] = true
			docIDs = append(docIDs, r.DocumentID)
		}
	}
	docs, err := c.q.document.SelectDocuments(ctx, docIDs)
	if err != nil {
		return out, fmt.Errorf("read the documents of the chunks: %w", err)
	}
	type from struct {
		saidAt   time.Time
		sequence int64
		speaker  *store.Speaker
	}
	doc := make(map[int64]from, len(docs))
	for _, d := range docs {
		held := from{saidAt: utc(d.SaidAt), sequence: d.Sequence}
		// A chunk carries the speaker of its document, so a caller that reads a
		// turn back can state who said it.
		if name, role := value(d.SpeakerName), value(d.SpeakerRole); name != "" || role != "" {
			held.speaker = &store.Speaker{Name: name, Role: store.SpeakerRole(role)}
		}
		doc[d.ID] = held
	}
	// A chunk carries the tags of its document. Extraction reads them to tag
	// the facts it writes, and a recall returns them with the chunk.
	tags, err := c.tagsOfDocuments(ctx, docIDs)
	if err != nil {
		return out, err
	}

	out.Chunks = make([]store.Chunk, len(rows))
	for i, r := range rows {
		out.Chunks[i] = store.Chunk{
			ID:       store.ChunkID(r.ID),
			Document: store.DocumentID(r.DocumentID),
			Index:    int(r.Idx),
			Text:     r.Text,
			Tokens:   int(r.Tokens),
			Sequence: doc[r.DocumentID].sequence,
			Time:     doc[r.DocumentID].saidAt,
			Tags:     tags[r.DocumentID],
			Speaker:  doc[r.DocumentID].speaker,
		}
	}
	return out, nil
}

// embeddings returns the embedding in format f of each record, under the record
// it belongs to. A record with no embedding in f is absent.
func (c *conn) embeddings(ctx context.Context, f store.EmbeddingFormat, refs []store.RecordRef) (map[store.RecordRef]store.Embedding, error) {
	if f.Model == "" || f.Dimensions <= 0 {
		return nil, fmt.Errorf("read embeddings: a format of %q and %d dimensions",
			f.Model, f.Dimensions)
	}
	if len(refs) == 0 {
		return nil, nil
	}
	byType := make(map[store.RecordType][]int64)
	for _, ref := range refs {
		byType[ref.Type] = append(byType[ref.Type], ref.ID)
	}
	pid, err := c.partitionID(ctx)
	if err != nil || pid == 0 {
		return nil, err
	}
	out := make(map[store.RecordRef]store.Embedding, len(refs))
	for kind, ids := range byType {
		found, err := c.q.embedding.SelectEmbeddingsInFormat(ctx, pid, string(kind), inValues(ids),
			f.Model, int64(f.Dimensions))
		if err != nil {
			return nil, fmt.Errorf("read the embeddings of records: %w", err)
		}
		for _, r := range found {
			vector, err := models.ParseVector(r.Embedding)
			if err != nil {
				return nil, fmt.Errorf("read the embedding of a %s: %w", kind, err)
			}
			out[store.RecordRef{Type: kind, ID: r.SubjectID}] = store.Embedding{
				Format: f, Vector: vector,
			}
		}
	}
	return out, nil
}

// embeddedIndexings are the indexings whose documents give their chunks an
// embedding. A re-embed reads the chunks of those documents and no others.
var embeddedIndexings = indexingsThatEmbed()

func indexingsThatEmbed() models.IDs {
	var out models.IDs
	for i := store.IndexAll; i <= store.IndexNone; i++ {
		if i.Embedding() {
			out = append(out, int64(i))
		}
	}
	return out
}

// recordsWithoutEmbedding returns up to limit records of one kind, of every
// partition, that hold no embedding in the format given, above an identity and
// in the order of their identity.
//
// A chunk is read only where the document it came from asks for an embedding.
// Every fact and every observation takes one, so every one of them is read.
func (c *conn) recordsWithoutEmbedding(ctx context.Context, kind store.RecordType, f store.EmbeddingFormat, after int64, limit int) ([]store.RecordText, error) {
	if f.Model == "" || f.Dimensions <= 0 {
		return nil, fmt.Errorf("read the records without an embedding: a format of %q and %d dimensions",
			f.Model, f.Dimensions)
	}
	var rows []*models.RecordText
	var err error
	page := int64(limitOf(limit).Value())
	switch kind {
	case store.RecordChunk:
		rows, err = c.q.embedding.SelectChunksWithoutEmbedding(ctx, after, embeddedIndexings,
			f.Model, int64(f.Dimensions), page)
	case store.RecordFact:
		rows, err = c.q.embedding.SelectFactsWithoutEmbedding(ctx, after, f.Model, int64(f.Dimensions), page)
	case store.RecordObservation:
		rows, err = c.q.embedding.SelectObservationsWithoutEmbedding(ctx, after, f.Model, int64(f.Dimensions), page)
	default:
		return nil, fmt.Errorf("read the records without an embedding: no records of kind %q", kind)
	}
	if err != nil {
		return nil, fmt.Errorf("read the %s records without an embedding: %w", kind, err)
	}
	out := make([]store.RecordText, len(rows))
	for i, r := range rows {
		out[i] = store.RecordText{
			Partition: store.Partition(r.PartitionKey),
			Ref:       store.RecordRef{Type: kind, ID: r.ID},
			Text:      r.Text,
		}
	}
	return out, nil
}

// cleanupEmbeddings removes every embedding whose format is not one of those
// given.
func (c *conn) cleanupEmbeddings(ctx context.Context, keep []store.EmbeddingFormat) error {
	if len(keep) == 0 {
		return fmt.Errorf("clean up embeddings: no format to keep")
	}
	formats := make(models.Names, 0, len(keep))
	for _, f := range keep {
		if f.Model == "" || f.Dimensions <= 0 {
			return fmt.Errorf("clean up embeddings: a format of %q and %d dimensions",
				f.Model, f.Dimensions)
		}
		formats = append(formats, fmt.Sprintf("%s:%d", f.Model, f.Dimensions))
	}
	if err := c.q.embedding.DeleteEmbeddingsNotIn(ctx, formats); err != nil {
		return fmt.Errorf("remove the embeddings of the formats that are gone: %w", err)
	}
	return nil
}
