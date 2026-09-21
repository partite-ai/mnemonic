package mnemonic

import (
	"context"
	"fmt"
	"io"
	"iter"
	"strings"
	"time"

	"github.com/partite-ai/mnemonic/internal/chunk"
	"github.com/partite-ai/mnemonic/internal/tokens"
	"github.com/partite-ai/mnemonic/store"
)

// A DocumentInput is the metadata of the content to ingest. The content itself
// is passed to [Engine.Ingest] as a reader, and mnemonic stores it as chunks.
//
// A document is immutable.
type DocumentInput struct {
	// ExternalID is the key of this document in the system the application
	// took it from. It is optional, and it is unique within a partition, so an
	// application can look a document up by its own key without keeping a
	// table of its own.
	ExternalID string

	// Format tells mnemonic how to read the content. It defaults to
	// [FormatText].
	Format Format

	// MediaType describes the content more exactly than Format does, such as
	// text/markdown. Mnemonic stores it and returns it without reading it.
	MediaType string

	// Indexing decides how the chunks of this document can be found. The zero
	// value indexes them and gives them an embedding.
	Indexing Indexing

	// Time is when the content was said. Mnemonic uses the time of the ingest
	// when this is zero.
	//
	// Recency counts from this time, so ingesting a two-year-old corpus
	// produces two-year-old memory instead of a day of very recent memory.
	Time time.Time

	// Tags select the scopes that process this document, and a recall matches
	// them. No key is reserved, because mnemonic writes no tag of its own.
	Tags []Tag

	// Conversation groups this document with the rest of its conversation. A
	// document with no conversation is on its own.
	Conversation ConversationID

	// Sequence orders this document within its conversation. An attached file
	// takes the sequence at which the agent first saw it.
	Sequence int64

	// Speaker is who produced the document. An attached file has none.
	Speaker *Speaker
}

// Ingest adds a document to a partition and returns its identity.
//
// The call writes the document and its chunks, so a working memory read sees
// the new turn as soon as it returns. An ingest does no fan-out: it does not read
// scopes and queues nothing. [Engine.PlanExtract] reads the documents an ingest
// wrote and queues the work that distills them.
//
// It returns [ErrDuplicateExternalID] when another document in the partition
// already has that external ID.
func (m *Engine) Ingest(ctx context.Context, p Partition, d DocumentInput, content io.Reader) (DocumentID, error) {
	if d.Time.IsZero() {
		d.Time = time.Now()
	}
	if content == nil {
		content = strings.NewReader("")
	}

	var id store.DocumentID
	err := m.store.Write(ctx, store.Partition(p), func(ctx context.Context, tx store.WriteTx) error {
		var err error
		if id, err = tx.PutDocument(ctx, d.toStore()); err != nil {
			return fmt.Errorf("put document: %w", err)
		}

		// The chunker reads content as the store consumes it, so neither one
		// ever holds the whole document. The store puts each chunk in the
		// pending set for every scope that selects the document.
		chunks, failed := d.chunks(content, m.budgets)
		if err := tx.PutChunks(ctx, id, d.work(), chunks); err != nil {
			return fmt.Errorf("put chunks: %w", err)
		}
		if err := *failed; err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return 0, translate(err)
	}
	return DocumentID(id), nil
}

// work returns the jobs that each chunk of this document needs: an embedding
// job when the indexing of the document asks for one.
//
// The job is not ordered: embedding reads one chunk and says nothing about
// another. Extraction is not a chunk's job: the store puts the chunk in the
// pending set for each scope that selects its document, and a planner packs
// that set into batches.
func (d DocumentInput) work() []store.ChunkJob {
	if !d.Indexing.Embedding() {
		return nil
	}
	return []store.ChunkJob{{Type: store.JobEmbed}}
}

// chunks returns the chunks of the content and a pointer to the error that
// producing them gave. The store drives the sequence, so that error is not
// final until the sequence has been read to the end.
func (d DocumentInput) chunks(content io.Reader, b chunk.Budgets) (iter.Seq[store.ChunkInput], *error) {
	var failed error
	seq := func(yield func(store.ChunkInput) bool) {
		index := 0
		for text, err := range chunk.Split(content, store.Format(d.Format), b) {
			if err != nil {
				failed = fmt.Errorf("read content: %w", err)
				return
			}
			in := store.ChunkInput{
				Index:   index,
				Text:    text,
				Tokens:  tokens.Estimate(text),
				Indexed: d.Indexing.Text(),
			}
			if !yield(in) {
				return
			}
			index++
		}
	}
	return seq, &failed
}

func (d DocumentInput) toStore() store.DocumentInput {
	in := store.DocumentInput{
		ExternalID:   d.ExternalID,
		Format:       store.Format(d.Format),
		Indexing:     store.Indexing(d.Indexing),
		MediaType:    d.MediaType,
		Time:         d.Time,
		Tags:         storeTags(d.Tags),
		Conversation: store.ConversationID(d.Conversation),
		Sequence:     d.Sequence,
	}
	if d.Speaker != nil {
		in.Speaker = &store.Speaker{
			Name: d.Speaker.Name,
			Role: store.SpeakerRole(d.Speaker.Role),
		}
	}
	return in
}

func storeTags(tags []Tag) []store.Tag {
	if tags == nil {
		return nil
	}
	out := make([]store.Tag, len(tags))
	for i, t := range tags {
		out[i] = store.Tag{Key: t.Key, Value: t.Value}
	}
	return out
}

// storeMatches turns the tag matches of a recall into what the store reads.
func storeMatches(matches []TagMatch) []store.TagMatch {
	if matches == nil {
		return nil
	}
	out := make([]store.TagMatch, len(matches))
	for i, m := range matches {
		out[i] = store.TagMatch{Key: m.Key, Values: m.Values}
	}
	return out
}
