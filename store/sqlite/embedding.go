package sqlite

import (
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/partite-ai/modelg"
	"github.com/partite-ai/optional"

	"github.com/partite-ai/mnemonic/store"
	"github.com/partite-ai/mnemonic/store/sqlite/models"
)

// putEmbeddings writes the embedding of each record given, in place of the one
// it holds in the same format.
func (c *conn) putEmbeddings(ctx context.Context, es []store.RecordEmbedding) error {
	pid, err := c.partitionID(ctx)
	if err != nil {
		return err
	}
	if pid == 0 {
		return fmt.Errorf("write embedding: partition %q does not exist", c.partition)
	}
	for _, e := range es {
		size := len(e.Embedding.Vector)
		if size == 0 {
			return fmt.Errorf("write embedding: a vector of no dimensions")
		}
		if size != e.Embedding.Format.Dimensions {
			return fmt.Errorf("write embedding: a format of %d dimensions with a vector of %d",
				e.Embedding.Format.Dimensions, size)
		}
		if err := c.putEmbedding(ctx, pid, e); err != nil {
			return err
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
	written := 0
	for _, e := range es {
		size := len(e.Embedding.Vector)
		if size != e.Embedding.Format.Dimensions || size == 0 {
			return written, fmt.Errorf("write embedding: a format of %d dimensions with a vector of %d",
				e.Embedding.Format.Dimensions, size)
		}
		model, vector := e.Embedding.Format.Model, encodeVector(e.Embedding.Vector)
		var held optional.Optional[int64]
		switch e.Ref.Type {
		case store.RecordChunk:
			held, err = c.q.embedding.AddChunkEmbedding(ctx, model, int64(size), vector, e.Ref.ID, pid, e.Text)
		case store.RecordFact:
			held, err = c.q.embedding.AddFactEmbedding(ctx, model, int64(size), vector, e.Ref.ID, pid, e.Text)
		case store.RecordObservation:
			held, err = c.q.embedding.AddObservationEmbedding(ctx, model, int64(size), vector, e.Ref.ID, pid, e.Text)
		default:
			return written, fmt.Errorf("write embedding: a %s holds no embedding", e.Ref.Type)
		}
		if errors.Is(err, sql.ErrNoRows) {
			// The record holds the format already, holds other text, or is
			// gone, so the statement wrote nothing.
			continue
		}
		if err != nil {
			return written, fmt.Errorf("write embedding: %w", err)
		}
		if held.HasValue() {
			written++
		}
	}
	return written, nil
}

// putEmbedding writes one embedding. What a search narrows on is read from the
// record in the same statement, so the row holds what the record holds when it
// is written. A record that is not in the partition writes nothing.
func (c *conn) putEmbedding(ctx context.Context, pid int64, e store.RecordEmbedding) error {
	model := e.Embedding.Format.Model
	size := int64(len(e.Embedding.Vector))
	if err := c.q.embedding.DeleteEmbedding(ctx, string(e.Ref.Type), e.Ref.ID, model, size); err != nil {
		return fmt.Errorf("write embedding: %w", err)
	}
	vector := encodeVector(e.Embedding.Vector)
	var err error
	switch e.Ref.Type {
	case store.RecordChunk:
		err = c.q.embedding.InsertChunkEmbedding(ctx, model, size, vector, e.Ref.ID, pid)
	case store.RecordFact:
		err = c.q.embedding.InsertFactEmbedding(ctx, model, size, vector, e.Ref.ID, pid)
	case store.RecordObservation:
		err = c.q.embedding.InsertObservationEmbedding(ctx, model, size, vector, e.Ref.ID, pid)
	default:
		return fmt.Errorf("write embedding: a %s holds no embedding", e.Ref.Type)
	}
	if err != nil {
		return fmt.Errorf("write embedding: %w", err)
	}
	return nil
}

// records reads the rows behind a set of references.
//
// A conclusion has no table yet. A chunk comes back without its tags, and a
// fact comes back with them.
func (c *conn) records(ctx context.Context, refs []store.RecordRef) (store.RecordSet, error) {
	var out store.RecordSet
	var ids modelg.InValues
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
	var docIDs modelg.InValues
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
		held := from{saidAt: d.SaidAt, sequence: d.Sequence}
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
	out := make(map[store.RecordRef]store.Embedding, len(refs))
	for kind, ids := range byType {
		found, err := c.q.embedding.SelectEmbeddingsInFormat(ctx, string(kind), inValues(ids),
			f.Model, int64(f.Dimensions))
		if err != nil {
			return nil, fmt.Errorf("read the embeddings of records: %w", err)
		}
		for _, r := range found {
			out[store.RecordRef{Type: kind, ID: r.SubjectID}] = store.Embedding{
				Format: f, Vector: decodeVector(r.Embedding),
			}
		}
	}
	return out, nil
}

// encodeVector writes each dimension as a little-endian float32, which is the
// form that vec_distance_cosine reads.
func encodeVector(v []float32) []byte {
	out := make([]byte, len(v)*4)
	for i, f := range v {
		binary.LittleEndian.PutUint32(out[i*4:], math.Float32bits(f))
	}
	return out
}

// decodeVector reads back what encodeVector wrote.
func decodeVector(b []byte) []float32 {
	out := make([]float32, len(b)/4)
	for i := range out {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[i*4:]))
	}
	return out
}

// embeddedIndexings are the indexings whose documents give their chunks an
// embedding. A re-embed reads the chunks of those documents and no others.
var embeddedIndexings = indexingsThatEmbed()

func indexingsThatEmbed() modelg.InValues {
	var out modelg.InValues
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
	formats := make(modelg.InValues, 0, len(keep))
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
