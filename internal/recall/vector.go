package recall

import (
	"context"
	"errors"
	"time"

	"github.com/partite-ai/mnemonic/provider/embedding"
	"github.com/partite-ai/mnemonic/store"
)

// errNoEmbedder is why a search by meaning did not run for a query that could
// have had one.
var errNoEmbedder = errors.New("recall: the partition has no embedder")

// A Vector is a query turned into a vector, and how long that took.
type Vector struct {
	Embedding store.Embedding
	Took      time.Duration
	Err       error
}

// Embed turns the text of a query into a vector with the embedder given, and
// says how long that took. It returns a zero Vector for empty text, and a
// Vector that holds an error for a nil embedder.
//
// It is a call that leaves the process, so a caller makes it before it opens
// the transaction that [Engine.Run] reads in. A search for the text of a record
// the store holds needs none of it: the store holds that vector already.
//
// It goes straight to the embedder and not through the batcher. A batch is for
// the chunks that ingest leaves behind, where a wait costs nothing and a larger
// request costs less. A query is the opposite: somebody is waiting for it, and
// it must not queue behind work that nobody is.
func (e *Engine) Embed(ctx context.Context, em embedding.Embedder, text string) Vector {
	if text == "" {
		return Vector{}
	}
	if em == nil {
		return Vector{Err: errNoEmbedder}
	}
	at := time.Now()
	format, vector, err := embedOne(ctx, em, text)
	return vectorFrom(format, vector, err, time.Since(at))
}

// vectorFrom turns what the embedder answered into the shape a search reads.
func vectorFrom(f embedding.Format, vector []float32, err error, took time.Duration) Vector {
	return Vector{
		Embedding: store.Embedding{
			Format: store.EmbeddingFormat{Model: f.Model, Dimensions: f.Dimensions},
			Vector: vector,
		},
		Took: took,
		Err:  err,
	}
}

// embedOne turns one text into a vector. The embedder is one whose answers are
// checked, so a result that arrives holds the one vector this asked for.
func embedOne(ctx context.Context, em embedding.Embedder, text string) (embedding.Format, []float32, error) {
	res, err := em.Embed(ctx, []string{text})
	if err != nil {
		return embedding.Format{}, nil, err
	}
	return res.Format, res.Vectors[0], nil
}
