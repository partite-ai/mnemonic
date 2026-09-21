package store

import (
	"context"
	"iter"
	"time"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mnemonic/page"
)

// A Document is the unit of ingest. All content enters mnemonic as one.
//
// A document never changes. A conversation grows by new documents, a correction
// is a new turn, and a new version of a file is a new document. An application
// adds a document or removes it, and nothing edits one in place.
type Document struct {
	ID DocumentID

	// ExternalID is the key of this document in the system the application took
	// it from. It is optional, and it is unique within a partition, so an
	// application can look a document up by its own key without keeping a table
	// of its own.
	ExternalID string

	// Format is how the chunker read the content. The application declares it,
	// and mnemonic guesses nothing from the bytes.
	Format Format

	// Indexing is how the chunks of this document can be found. It decides
	// which chunks take an embedding, so a re-embed reads it rather than
	// reading which chunks hold a vector already.
	Indexing Indexing

	// MediaType describes the content more exactly than Format does, such as
	// text/markdown. Mnemonic stores it and returns it without reading it.
	MediaType string

	// Time is when the content was said, which the application supplies.
	// Mnemonic uses the time of ingest when the application supplies none.
	// Recency counts from this time, so a two-year-old corpus produces
	// two-year-old facts.
	Time time.Time

	Tags []Tag

	// Conversation groups this document with the rest of its conversation. A
	// document with no conversation is on its own.
	Conversation ConversationID

	// Sequence orders this document within its conversation. The application
	// supplies it. An attached file takes the sequence at which the agent first
	// saw it.
	Sequence int64

	// Speaker is who produced the document. An attached file has none.
	Speaker *Speaker

	// IngestedAt is when mnemonic stored the document. Nothing in mnemonic
	// reads it.
	IngestedAt time.Time

	// Preview is the start of the text of the first chunk, cut to the number of
	// characters the search asks for. It is empty when the search does not ask
	// for one, and when the document has no chunks.
	Preview string

	// PreviewTruncated is true when the document has more text than Preview
	// shows, either because the first chunk is longer than the cut or because
	// chunks follow it.
	PreviewTruncated bool
}

// A Format is how to read the content of a document. The application declares
// it, so the chunker can settle on one strategy and read no further than its
// budgets need.
type Format uint8

const (
	// FormatText is unstructured content. Mnemonic splits it on the best
	// boundary the text offers.
	FormatText Format = iota

	// FormatJSON is one JSON value. An array is split into whole elements, and
	// any other value is kept whole up to the structured budget.
	FormatJSON

	// FormatJSONLines is one JSON value on each line. Whole lines are packed
	// together up to the chunk budget.
	FormatJSONLines
)

// Indexing is how the chunks of a document can be found. The zero value puts
// them in the lexical index and gives them an embedding.
//
// A store keeps it on the document and reads it back. It says which chunks take
// an embedding, which is what [SystemReadTx.RecordsWithoutEmbedding] reads: a
// chunk of a document that asks for none takes none, whatever vectors the
// chunks around it hold.
type Indexing uint8

const (
	// IndexAll puts the chunks in the lexical index and gives each an
	// embedding.
	IndexAll Indexing = iota

	// IndexTextOnly puts them in the lexical index and gives them no
	// embedding, and IndexEmbeddingOnly does the opposite.
	IndexTextOnly
	IndexEmbeddingOnly

	// IndexNone leaves them out of both. Their text is still stored, and a
	// recall that names a conversation and no query still returns them.
	IndexNone
)

// Text reports whether the chunks of a document go in the lexical index, and
// Embedding whether they take an embedding.
func (i Indexing) Text() bool { return i == IndexAll || i == IndexTextOnly }

// Embedding reports whether the chunks of a document take an embedding.
func (i Indexing) Embedding() bool { return i == IndexAll || i == IndexEmbeddingOnly }

// A Chunk is one part of the text of a document. Mnemonic divides each
// document into chunks, and a chunk is the unit that recall selects and
// extraction reads.
//
// A chunk names the document it came from, and everything else about that
// document is read through it. A chunk carries the sequence of that document,
// so a set of chunks of one conversation is put in the order they were said
// without reading the documents again.
type Chunk struct {
	ID       ChunkID
	Document DocumentID

	// Index is the position of this chunk in its document, from zero.
	Index int

	Text string

	// Tokens is what this chunk costs against a budget, as the token estimate
	// of mnemonic measured it when the chunk was written.
	Tokens int

	// Sequence orders the document of this chunk within its conversation.
	Sequence int64

	// Tags are the tags of the document.
	Tags []Tag

	// Time is the time of the document.
	Time time.Time

	// Speaker is who produced the document of this chunk. It is nil for a
	// document that names none.
	//
	// A turn away from its speaker says less: "I made this bowl" states who
	// made it only when the name is beside it. Extraction reads the speaker
	// with the text for that reason, and a recall returns it so that a caller
	// can state who said each turn it read back.
	Speaker *Speaker
}

// A SourceChunk is one chunk as an extraction call reads it.
//
// It is a [Chunk], and it is the type that the reads of extraction return. The
// speaker is on the chunk itself, because a recall returns it as well.
type SourceChunk struct {
	Chunk
}

// A ChunkCost is one chunk without its text: what it costs against a budget,
// and where it sits in its conversation.
//
// A recall with no query walks the last turns of a conversation with these, and
// reads the text of the chunks its budget holds, so the text of a chunk it does
// not return is never read.
type ChunkCost struct {
	ID       ChunkID
	Document DocumentID

	// Index is the position of this chunk in its document, from zero, and
	// Sequence orders that document within its conversation.
	Index    int
	Sequence int64

	// Tokens is what this chunk costs against a budget.
	Tokens int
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
// document is cut into chunks so that mnemonic can work on it, and the words of
// those chunks are the words of the document. A document whose chunks are not
// indexed is therefore matched by no search.
type DocumentSearch struct {
	page.Parameters[DocumentSort]

	// Conversation narrows the list to the documents of one conversation, and
	// Tag to the documents that carry one tag. Each is a filter of its own, and
	// a list that sets both returns the documents that answer both.
	Conversation optional.Optional[ConversationID]
	Tag          optional.Optional[Tag]

	// Preview is how many characters of the text of each document to read with
	// it, taken from the start of its first chunk. Zero does not read any,
	// which saves one index lookup per document.
	Preview int
}

// A ChunkSort is what a list of chunks is ordered by.
type ChunkSort int

// ChunkByIndex orders the chunks of a document by their place in it, which is
// the order they were cut from its content. It is the only order a list of
// chunks takes, because a chunk means nothing away from the one before it.
const ChunkByIndex ChunkSort = iota

// A ChunkSearch is what a list of chunks takes: where the page starts and how
// many chunks it holds. The search of the parameters matches nothing, because
// the words of a chunk are what a recall reads.
type ChunkSearch = page.Parameters[ChunkSort]

// A DocumentReader reads documents and their chunks.
type DocumentReader interface {
	// Document returns one document, and [ErrNotFound] when there is none.
	Document(ctx context.Context, id DocumentID) (Document, error)

	// ListDocuments returns one page of the documents of the partition.
	//
	// A store orders them by something unique, so one cursor names one document
	// and a page neither repeats a document nor passes one over.
	ListDocuments(ctx context.Context, p DocumentSearch) (page.Set[Document], error)

	// CountDocuments returns how many documents of the partition the search
	// matches, over every page. It reads what narrows the search and nothing
	// else.
	CountDocuments(ctx context.Context, p DocumentSearch) (int, error)

	// DocumentByExternalID returns the document that holds an external
	// identity, and [ErrNotFound] when there is none.
	DocumentByExternalID(ctx context.Context, externalID string) (Document, error)

	// Chunks returns one page of the chunks of a document, in the order they
	// were cut from its content.
	//
	// A chunk has no life of its own: it exists because a document was
	// ingested, it goes when that document goes, and this is the one way to
	// read the chunks of one document.
	Chunks(ctx context.Context, id DocumentID, p ChunkSearch) (page.Set[Chunk], error)

	// RecentChunks returns the chunks of the last turns of a conversation,
	// newest turn first and in chunk order within a turn. It returns every
	// chunk of a conversation shorter than the number of turns asked for, and
	// a turns of zero or less asks for every turn there is.
	//
	// The filter narrows the chunks as a search of chunks reads it: by the tags
	// and the time window of the document of each chunk. The turns are counted
	// over every document of the conversation, whatever the filter allows.
	//
	// It reads no text. A recall with no query walks it back from the newest
	// turn to fill its budget, and a recall with a query reads it to learn how
	// near the head of a conversation a chunk sits.
	RecentChunks(ctx context.Context, c ConversationID, turns int, f RecallFilter) ([]ChunkCost, error)

	// SourceChunksBefore returns the chunks that come before one chunk, newest
	// first, up to limit of them. Each carries who produced its document.
	//
	// Before means earlier in the same document, and then the chunks of the
	// documents earlier in the same conversation. A chunk of a document that
	// belongs to no conversation is preceded only by the chunks of its own
	// document.
	//
	// Extraction reads it for the background of a chunk: what was said just
	// before it. Nearest first, so a caller that can afford only a few takes
	// the ones closest to the chunk it started from.
	SourceChunksBefore(ctx context.Context, id ChunkID, limit int) ([]SourceChunk, error)

	// SourceChunksAfter returns the chunks that come after one chunk, nearest
	// first, up to limit of them. It is the mirror of SourceChunksBefore: after
	// means later in the same document, and then the chunks of the documents
	// later in the same conversation.
	//
	// An application reads it to show what was said around a chunk it holds.
	// Nearest first, so a caller that can afford only a few takes the ones
	// closest to the chunk it started from.
	SourceChunksAfter(ctx context.Context, id ChunkID, limit int) ([]SourceChunk, error)

	// SourceChunks returns the specified chunks, along with metadata from their
	// document needed during the extraction process.
	SourceChunks(ctx context.Context, ids []ChunkID) ([]SourceChunk, error)
}

// A DocumentWriter adds and removes documents.
type DocumentWriter interface {
	// PutDocument writes a document and assigns its identity, which is higher
	// than that of every document already in the partition.
	//
	// It returns [ErrDuplicateExternalID] when another document of the
	// partition holds the external identity.
	PutDocument(ctx context.Context, d DocumentInput) (DocumentID, error)

	// PutChunks writes the chunks of a document, the jobs that every chunk of
	// it takes, and the rows of the pending set that its extraction needs. It
	// reads the sequence to the end, or until one of its own calls fails.
	//
	// The chunks arrive one at a time and mnemonic never holds them all, so a
	// provider must write each one as it comes instead of collecting them.
	// This is the only path by which document content is stored: the document
	// row keeps no copy of it.
	//
	// Each chunk waits in the pending set for each enabled scope that selects
	// the document: every sliced scope whose key a tag of the document holds,
	// and every unsliced scope whose match prefix one of those tags starts
	// with. Every chunk of a document takes the same jobs and waits
	// for the same scopes, so a provider writes that work for all of them after
	// the last chunk, in the same transaction. A chunk and the work it needs
	// commit together, so no chunk waits on work that was never written.
	PutChunks(ctx context.Context, d DocumentID, jobs []ChunkJob, chunks iter.Seq[ChunkInput]) error

	// DeleteDocument removes a document, its raw content and its chunks. The
	// facts extracted from those chunks go with it, the way
	// [FactWriter.DeleteFacts] removes facts: every observation that held one
	// of them is marked dirty, and each chain of merged facts is kept whole.
	DeleteDocument(ctx context.Context, id DocumentID) error

	// DeleteConversation removes every document of one conversation, with the
	// same cascade, and reports how many it removed. A conversation that holds
	// no document is not an error.
	DeleteConversation(ctx context.Context, c ConversationID) (int, error)

	// DeleteDocumentsByTag removes every document in the partition that holds
	// the tag, with the same cascade, and reports how many it removed.
	DeleteDocumentsByTag(ctx context.Context, t Tag) (int, error)
}

// A DocumentInput is a document to write. Mnemonic assigns the identity and the
// time of ingest, so those are absent.
type DocumentInput struct {
	ExternalID   string
	Format       Format
	Indexing     Indexing
	MediaType    string
	Time         time.Time
	Tags         []Tag
	Conversation ConversationID
	Sequence     int64
	Speaker      *Speaker
}

// A ChunkInput is one chunk of a document to write. Its tags, its time and its
// sequence come from the document, and its work from the write of the whole
// document.
type ChunkInput struct {
	Index int
	Text  string

	// Tokens is what this chunk costs against a budget.
	Tokens int

	// Indexed puts the text of this chunk in the lexical index, so that
	// [RecallReader.SearchText] finds it. A chunk that is not indexed is still
	// written, and its work still runs.
	Indexed bool
}
