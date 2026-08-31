package store

import "context"

// An EmbeddingReader reads the embeddings that records already hold.
type EmbeddingReader interface {
	// Embeddings returns the embedding in format f of each record named, under
	// the record it belongs to. A record with no embedding in f is absent from
	// the result.
	//
	// A record holds an embedding for each format it was written in, and two
	// vectors in different formats do not compare. The caller names the format
	// of the vectors it compares the result against.
	//
	// A caller that already has the text of a record reads its embedding
	// rather than computing it again: the vector was written when the record
	// was, and it is the same vector either way.
	Embeddings(ctx context.Context, f EmbeddingFormat, refs []RecordRef) (map[RecordRef]Embedding, error)
}

// An EmbeddingWriter stores embeddings.
type EmbeddingWriter interface {
	// PutEmbeddings writes the embedding of each record given. It replaces the
	// embedding a record already holds in the same format and leaves its other
	// formats untouched.
	PutEmbeddings(ctx context.Context, e []RecordEmbedding) error

	// AddEmbeddings writes each embedding to its record while the record holds
	// the text the embedding was computed from, and returns how many it wrote.
	// It passes over a record that already holds an embedding in that format,
	// and a record whose text changed or that is gone.
	//
	// A re-embed computes its vectors outside a transaction, so a record can
	// change while they are computed. A vector stands for the text it was
	// computed from, so this writes no vector of text that the record no longer
	// holds, and it leaves a vector that another process wrote in that format.
	AddEmbeddings(ctx context.Context, e []TextEmbedding) (int, error)
}

// A TextEmbedding is an embedding to store against a record, with the text it
// was computed from.
type TextEmbedding struct {
	Ref       RecordRef
	Text      string
	Embedding Embedding
}

// A RecordText is the text of one record, with the partition that holds it.
type RecordText struct {
	Partition Partition
	Ref       RecordRef
	Text      string
}

// A RecordEmbedding is an embedding to store against a record.
type RecordEmbedding struct {
	Ref       RecordRef
	Embedding Embedding
}
