package mnemonic

import (
	"context"
	"errors"
	"time"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mnemonic/page"
	"github.com/partite-ai/mnemonic/store"
)

// A Document is one document that a partition holds, as an ingest wrote it.
//
// A document never changes. A conversation grows by new documents, a correction
// is a new turn, and a new version of a file is a new document. An application
// adds a document or removes it, and nothing edits one in place.
type Document struct {
	ID DocumentID

	// ExternalID is the key of this document in the system the application took
	// it from. It is optional, and it is unique within a partition.
	ExternalID string

	// Format is how the chunker read the content, and MediaType describes the
	// content more exactly, such as text/markdown. Mnemonic stores MediaType
	// and returns it without reading it.
	Format    Format
	MediaType string

	// Time is when the content was said. Recency counts from this time.
	Time time.Time

	Tags []Tag

	// Conversation groups this document with the rest of its conversation, and
	// Sequence orders it within that conversation. A document with no
	// conversation is on its own.
	Conversation ConversationID
	Sequence     int64

	// Speaker is who produced the document. An attached file has none.
	Speaker *Speaker

	// IngestedAt is when mnemonic stored the document.
	IngestedAt time.Time

	// Preview is the start of the text of the document, cut to the number of
	// characters [DocumentSearch] asks for. It is empty when the search does
	// not ask for one, and when the document has no chunks.
	Preview string

	// PreviewTruncated is true when the document has more text than Preview
	// shows. An application that shows a preview as the whole of a short
	// document reads this to know which ones are short.
	PreviewTruncated bool
}

// A Chunk is one part of the text of a document. Mnemonic divides each
// document into chunks, and a chunk is the unit that recall selects and
// extraction reads.
type Chunk struct {
	ID       ChunkID
	Document DocumentID

	// Index is the position of this chunk in its document, from zero.
	Index int

	Text string

	// Sequence orders the document of this chunk within its conversation.
	Sequence int64

	// Tags are the tags of the document, and Time is the time of the document.
	Tags []Tag
	Time time.Time

	// Speaker is who produced the document of this chunk. It is nil for a
	// document that names none.
	//
	// A turn away from its speaker says less: "I made this bowl" states who
	// made it only when the name is beside it. An application that shows a
	// chunk back states who said it from this.
	Speaker *Speaker
}

// A DocumentSort is what a list of documents is ordered by.
type DocumentSort int

const (
	// DocumentByTime orders by when the content was said, which is the zero
	// value. An application supplies that time, and mnemonic takes the time of
	// the ingest when it supplies none.
	DocumentByTime DocumentSort = iota

	// DocumentByIngest orders by when mnemonic stored the document, which is
	// the order the documents of a partition arrived in.
	DocumentByIngest
)

// A DocumentSearch is what a list of documents takes: where the page starts,
// how many documents it holds, what they are ordered by, and what narrows them.
//
// The search matches the text of a document, which is the text of its chunks. A
// document whose chunks are not indexed is therefore matched by no search.
type DocumentSearch struct {
	page.Parameters[DocumentSort]

	// Conversation narrows the list to the documents of one conversation, and
	// Tag to the documents that carry one tag. A list that sets both returns
	// the documents that answer both.
	Conversation optional.Optional[ConversationID]
	Tag          optional.Optional[Tag]

	// Preview is how many characters of the text of each document to read with
	// it, taken from the start of its first chunk. Zero does not read any.
	//
	// Use it for a list that shows what each document says.
	// [Engine.DocumentChunks] reads the whole text.
	Preview int
}

// A ChunkSort is what a list of chunks is ordered by.
type ChunkSort int

// ChunkByIndex orders the chunks of a document by their place in it, which is
// the order they were cut from its content. It is the only order a list of
// chunks takes.
const ChunkByIndex ChunkSort = iota

// A ChunkSearch is what a list of chunks takes: where the page starts and how
// many chunks it holds. The search of the parameters matches nothing.
type ChunkSearch = page.Parameters[ChunkSort]

// Document returns one document of a partition, and [ErrNotFound] when the
// partition holds no such document.
//
// A document never changes, so there is no operation that writes one. Content
// enters mnemonic through [Engine.Ingest], and it leaves through
// [Engine.DeleteDocument].
func (e *Engine) Document(ctx context.Context, p Partition, id DocumentID) (Document, error) {
	var out Document
	err := e.store.Read(ctx, store.Partition(p), func(ctx context.Context, tx store.ReadTx) error {
		held, err := tx.Document(ctx, store.DocumentID(id))
		out = documentOf(held)
		return err
	})
	return out, translate(err)
}

// DocumentByExternalID returns the document that holds an external identity,
// and [ErrNotFound] when the partition holds none.
//
// An external identity is unique in its partition, so it names one document.
// This is how an application that lost the answer to an ingest learns whether
// the ingest landed.
func (e *Engine) DocumentByExternalID(ctx context.Context, p Partition, externalID string) (Document, error) {
	var out Document
	err := e.store.Read(ctx, store.Partition(p), func(ctx context.Context, tx store.ReadTx) error {
		held, err := tx.DocumentByExternalID(ctx, externalID)
		out = documentOf(held)
		return err
	})
	return out, translate(err)
}

// DeleteConversation removes every document of one conversation, with
// everything that came from each of them.
//
// It is what an application calls to forget a conversation whole. Each document
// goes the way [Engine.DeleteDocument] takes one: its chunks and its facts go
// with it, the observations that held those facts are marked for the next pass
// of their scope, and the chain of merged facts is kept whole across the
// removal. The whole conversation goes in one transaction, so a reader sees all
// of it or none of it.
//
// It reports how many documents it removed, and no conversation of that name is
// no error.
func (e *Engine) DeleteConversation(ctx context.Context, p Partition, c ConversationID) (int, error) {
	if c == "" {
		return 0, errors.New("mnemonic: a removal of no conversation")
	}
	var removed int
	err := e.store.Write(ctx, store.Partition(p), func(ctx context.Context, tx store.WriteTx) error {
		var err error
		removed, err = tx.DeleteConversation(ctx, store.ConversationID(c))
		return err
	})
	return removed, translate(err)
}

// Documents returns one page of the documents of a partition.
//
// The search matches the text of a document, which is the text of its chunks:
// mnemonic cuts a document into chunks to work on it, and the words of those
// chunks are the words of the document. A document ingested with [IndexNone]
// holds no indexed chunk, so no search matches it.
//
// A caller reads the next page by passing back the cursor of this one, and it
// stops when [page.Set.Last] is true.
func (e *Engine) Documents(ctx context.Context, p Partition, s DocumentSearch) (page.Set[Document], error) {
	var out page.Set[Document]
	err := e.store.Read(ctx, store.Partition(p), func(ctx context.Context, tx store.ReadTx) error {
		held, err := tx.ListDocuments(ctx, s.toStore())
		out = setOf(held, documentOf)
		return err
	})
	return out, translate(err)
}

// CountDocuments returns how many documents of a partition the search matches,
// over every page. It reads what narrows the search and nothing else.
func (e *Engine) CountDocuments(ctx context.Context, p Partition, s DocumentSearch) (int, error) {
	var out int
	err := e.store.Read(ctx, store.Partition(p), func(ctx context.Context, tx store.ReadTx) error {
		var err error
		out, err = tx.CountDocuments(ctx, s.toStore())
		return err
	})
	return out, translate(err)
}

// DocumentChunks returns one page of the chunks of a document, in the order
// they were cut from its content. It returns [ErrNotFound] when the partition
// holds no such document.
//
// This is how the content of a document is read back, because mnemonic keeps no
// copy of it beside the chunks. A chunk has no life of its own: it exists
// because the document was ingested, and it goes when the document goes.
func (e *Engine) DocumentChunks(ctx context.Context, p Partition, id DocumentID, s ChunkSearch) (page.Set[Chunk], error) {
	var out page.Set[Chunk]
	err := e.store.Read(ctx, store.Partition(p), func(ctx context.Context, tx store.ReadTx) error {
		held, err := tx.Chunks(ctx, store.DocumentID(id), parametersOf[store.ChunkSort](s))
		out = setOf(held, chunkOf)
		return err
	})
	return out, translate(err)
}

// Chunks returns the chunks named, in the order they were said. A chunk that
// the partition does not hold is left out, so a caller that needs to know reads
// the count of what came back.
//
// It is how an application follows a chunk that a recall named: the provenance
// of a fact is the chunk it was taken from, and this reads that chunk.
func (e *Engine) Chunks(ctx context.Context, p Partition, ids []ChunkID) ([]Chunk, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	held := make([]store.ChunkID, 0, len(ids))
	for _, id := range ids {
		held = append(held, store.ChunkID(id))
	}
	var out []Chunk
	err := e.store.Read(ctx, store.Partition(p), func(ctx context.Context, tx store.ReadTx) error {
		rows, err := tx.SourceChunks(ctx, held)
		out = chunksOf(rows)
		return err
	})
	return out, translate(err)
}

// ChunksBefore returns the chunks that come before one chunk, nearest first, up
// to limit of them.
//
// Before means earlier in the same document, and then the chunks of the
// documents earlier in the same conversation. A chunk of a document that
// belongs to no conversation is preceded only by the chunks of its own
// document.
//
// It is what an application reads to show what was said around a chunk it
// holds. Nearest first, so a caller that can afford only a few takes the ones
// closest to the chunk it started from.
func (e *Engine) ChunksBefore(ctx context.Context, p Partition, id ChunkID, limit int) ([]Chunk, error) {
	var out []Chunk
	err := e.store.Read(ctx, store.Partition(p), func(ctx context.Context, tx store.ReadTx) error {
		rows, err := tx.SourceChunksBefore(ctx, store.ChunkID(id), limit)
		out = chunksOf(rows)
		return err
	})
	return out, translate(err)
}

// ChunksAfter returns the chunks that come after one chunk, nearest first, up
// to limit of them. It is the mirror of [Engine.ChunksBefore].
func (e *Engine) ChunksAfter(ctx context.Context, p Partition, id ChunkID, limit int) ([]Chunk, error) {
	var out []Chunk
	err := e.store.Read(ctx, store.Partition(p), func(ctx context.Context, tx store.ReadTx) error {
		rows, err := tx.SourceChunksAfter(ctx, store.ChunkID(id), limit)
		out = chunksOf(rows)
		return err
	})
	return out, translate(err)
}

// chunksOf reads the chunks of a source chunk read.
func chunksOf(held []store.SourceChunk) []Chunk {
	out := make([]Chunk, 0, len(held))
	for _, one := range held {
		out = append(out, chunkOf(one.Chunk))
	}
	return out
}

// DeleteDocument removes a document and everything that came from it: its
// chunks, and the facts that extraction took from those chunks.
//
// Every observation that held one of those facts is marked in the same commit,
// and the next pass of its scope writes it again from the facts that remain.
// So a removal is complete for a recall of facts at once, and for a recall of
// observations once that pass has run. An observation keeps its text until
// then, because a rebuild is a call to a model and nothing makes it
// immediate.
//
// It returns [ErrNotFound] when the partition holds no such document.
func (e *Engine) DeleteDocument(ctx context.Context, p Partition, id DocumentID) error {
	return translate(e.store.Write(ctx, store.Partition(p), func(ctx context.Context, tx store.WriteTx) error {
		if _, err := tx.Document(ctx, store.DocumentID(id)); err != nil {
			return err
		}
		return tx.DeleteDocument(ctx, store.DocumentID(id))
	}))
}

// DeleteDocumentsByTag removes every document of a partition that carries one
// tag, with everything that came from each, and reports how many it removed.
//
// This is the first half of forgetting a person: an application that tagged the
// content when it ingested it removes the documents by that tag, and then the
// facts and the observations that carry it. The facts of these documents go
// with them, and a fact that the application wrote has no document, so
// [Engine.DeleteFactsByTag] is what reaches those.
func (e *Engine) DeleteDocumentsByTag(ctx context.Context, p Partition, t Tag) (int, error) {
	var removed int
	err := e.store.Write(ctx, store.Partition(p), func(ctx context.Context, tx store.WriteTx) error {
		var err error
		removed, err = tx.DeleteDocumentsByTag(ctx, store.Tag(t))
		return err
	})
	return removed, translate(err)
}

// documentOf turns a document the store holds into what a caller reads.
func documentOf(d store.Document) Document {
	out := Document{
		ID:               DocumentID(d.ID),
		ExternalID:       d.ExternalID,
		Format:           Format(d.Format),
		MediaType:        d.MediaType,
		Time:             d.Time,
		Tags:             sliceOf(d.Tags, tagOf),
		Conversation:     ConversationID(d.Conversation),
		Sequence:         d.Sequence,
		IngestedAt:       d.IngestedAt,
		Preview:          d.Preview,
		PreviewTruncated: d.PreviewTruncated,
	}
	if d.Speaker != nil {
		out.Speaker = &Speaker{Name: d.Speaker.Name, Role: SpeakerRole(d.Speaker.Role)}
	}
	return out
}

// chunkOf turns a chunk the store holds into what a caller reads.
func chunkOf(c store.Chunk) Chunk {
	return Chunk{
		ID:       ChunkID(c.ID),
		Document: DocumentID(c.Document),
		Index:    c.Index,
		Text:     c.Text,
		Sequence: c.Sequence,
		Tags:     sliceOf(c.Tags, tagOf),
		Time:     c.Time,
		Speaker:  speakerOf(c.Speaker),
	}
}

// toStore turns a search into what the store reads.
func (s DocumentSearch) toStore() store.DocumentSearch {
	return store.DocumentSearch{
		Parameters: parametersOf[store.DocumentSort](s.Parameters),
		Conversation: optionalOf(s.Conversation, func(c ConversationID) store.ConversationID {
			return store.ConversationID(c)
		}),
		Tag:     optionalOf(s.Tag, storeTag),
		Preview: s.Preview,
	}
}
