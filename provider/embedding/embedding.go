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

// A Selection is what mnemonic states when it asks a [Provider] for embedders.
//
// The partition is what an application reads to give one tenant an embedding
// model of its own. Nothing else about the work is here, because a provider
// answers before the text is in hand.
type Selection struct {
	// Partition is the key of the partition the work belongs to.
	Partition string
}

// A Set is the embedders of one partition.
//
// A zero Set holds no embedder. The records of that partition then take no
// vector, and a recall over it runs no search over meaning.
type Set struct {
	// Active is the embedder that a query embeds with, and whose format a
	// comparison reads.
	Active Embedder

	// Pending is a second embedder, in the format an application is building
	// out. Every record that mnemonic writes takes a vector from it beside the
	// one from Active. It is nil for a partition that moves to no new format.
	//
	// A Set with a pending embedder and no active one is a fault, and so is a
	// Set whose two embedders state one format.
	Pending Embedder
}

// A Provider returns the embedders of one partition.
//
// Mnemonic calls it before it embeds. An engine reads the set of a partition
// one time and holds it, so a change to which embedder a partition uses applies
// when a new engine opens. The format of a partition holds while its records do
// in any case: a vector of one format is compared with no vector of another, so
// a partition that takes a new format reads nothing it wrote before a re-embed
// writes that format for it.
//
// A provider that returns an error stops the piece of work that asked. That
// work stays in the queue and runs again.
//
// An implementation is safe to call from several goroutines at once.
type Provider interface {
	Embedders(ctx context.Context, s Selection) (Set, error)
}

// SingleEmbedder returns a [Provider] that answers every selection with active,
// and with the first of pending where one is given. It is what an application
// supplies when one embedding model serves every partition.
func SingleEmbedder(active Embedder, pending ...Embedder) Provider {
	set := Set{Active: active}
	if len(pending) > 0 {
		set.Pending = pending[0]
	}
	return oneSet{set}
}

type oneSet struct{ set Set }

func (o oneSet) Embedders(context.Context, Selection) (Set, error) { return o.set, nil }
