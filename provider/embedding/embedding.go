// Package embedding holds the interface for a model that turns text into
// vectors.
//
// Mnemonic embeds each chunk of a document when it ingests the document, and
// embeds a query when it reads chunks back. A search over meaning compares the
// two.
package embedding

import "context"

// A Format is the model that produced an embedding and the number of
// dimensions it produced.
//
// A comparison runs only between two embeddings of one format, so a store
// keeps the format beside every embedding it holds.
type Format struct {
	// Model names the model that produced the embedding.
	Model string

	// Dimensions is the size of each vector that this format covers.
	Dimensions int
}

// A Result holds the vectors of one call, and the format that produced them.
//
// One call returns one format, so a Result holds the format one time and not
// on each vector. It is the format that [Embedder.Format] states, and mnemonic
// fails a call that answers with another.
type Result struct {
	// Format is the model and the size that produced every vector below.
	Format Format

	// Vectors holds one vector for each text, in the order the texts were
	// given. Every one of them holds Format.Dimensions dimensions.
	Vectors [][]float32
}

// An Embedder turns text into vectors.
type Embedder interface {
	// Format is the model and the size that this embedder produces. It holds
	// for the life of the embedder, and every result it returns carries it.
	//
	// Mnemonic reads the format before it calls the embedder. The records that
	// hold no embedding in a format are what a re-embed queues, and a store
	// finds them by the format rather than by trying each record. A provider
	// that can ask a service for a size therefore takes that size in its
	// configuration and states it here.
	Format() Format

	// Embed returns one vector for each text, in the order the texts were
	// given, with the format that produced them.
	Embed(ctx context.Context, texts []string) (Result, error)
}
