// Package embed holds the wrapper that checks what an embedder returns, and
// the call that embeds a set of texts in requests of a size.
package embed

import (
	"context"
	"errors"
	"fmt"

	"github.com/partite-ai/mnemonic/provider/embedding"
	"github.com/partite-ai/mnemonic/store"
)

// Texts returns the embedding of each text from one embedder, in the order the
// texts were given. It sends the texts in requests of at most size texts, one
// request after another.
//
// A request that fails leaves each of its texts with no embedding: the entry
// of that text holds no vector. The other requests still run, and Texts
// returns the errors of the requests that failed, joined.
func Texts(ctx context.Context, em embedding.Embedder, texts []string, size int) ([]store.Embedding, error) {
	out := make([]store.Embedding, len(texts))
	size = max(size, 1)
	var failed []error
	for at := 0; at < len(texts); at += size {
		end := min(at+size, len(texts))
		got, err := em.Embed(ctx, texts[at:end])
		if err != nil {
			failed = append(failed, err)
			continue
		}
		format := store.EmbeddingFormat{Model: got.Format.Model, Dimensions: got.Format.Dimensions}
		// A checked embedder returns one vector for each text. An embedder that
		// is not checked may return more, and those have no text.
		for i, vector := range got.Vectors[:min(len(got.Vectors), end-at)] {
			out[at+i] = store.Embedding{Format: format, Vector: vector}
		}
	}
	return out, errors.Join(failed...)
}

// Checked returns an embedder that checks the answers of the one given, and
// fails a request whose answer does not describe itself.
//
// A provider that returns the wrong number of vectors, or vectors that do not
// hold the number of dimensions its format states, has answered a different
// question. Writing that to the store would put a vector under the wrong record
// and leave a search comparing lengths that do not match. The check is here, on
// arrival, so that nothing which reads an embedder repeats it.
//
// The format of the answer must be the one the embedder states. Mnemonic reads
// that format to find the records that hold no embedding in it, so a provider
// that states one format and writes another would leave those records behind
// on every pass.
//
// It returns nil for a nil embedder, so an engine with none stays an engine
// with none.
func Checked(em embedding.Embedder) embedding.Embedder {
	if em == nil {
		return nil
	}
	return checked{em}
}

// A checked embedder is one whose answers are checked.
type checked struct{ embedding.Embedder }

func (c checked) Embed(ctx context.Context, texts []string) (embedding.Result, error) {
	res, err := c.Embedder.Embed(ctx, texts)
	if err != nil {
		return res, err
	}
	if err := describes(res, len(texts)); err != nil {
		return embedding.Result{}, err
	}
	if want := c.Embedder.Format(); res.Format != want {
		return embedding.Result{}, fmt.Errorf("embed: a result in format %s of %d dimensions,"+
			" want the %s of %d dimensions the embedder states",
			res.Format.Model, res.Format.Dimensions, want.Model, want.Dimensions)
	}
	return res, nil
}

// describes reports whether a result answers the texts it was given.
func describes(res embedding.Result, texts int) error {
	if len(res.Vectors) != texts {
		return fmt.Errorf("embed: %d vectors for %d texts", len(res.Vectors), texts)
	}
	if res.Format.Dimensions == 0 {
		return errors.New("embed: a format of no dimensions")
	}
	for _, v := range res.Vectors {
		if len(v) != res.Format.Dimensions {
			return fmt.Errorf("embed: a format of %d dimensions with a vector of %d",
				res.Format.Dimensions, len(v))
		}
	}
	return nil
}
