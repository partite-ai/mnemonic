package sqlite

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/partite-ai/mnemonic"
	"github.com/partite-ai/mnemonic/provider/embedding"
)

// byPartition answers with the embedder that its map holds for a partition,
// and with no embedder for a partition the map does not hold.
type byPartition map[string]embedding.Set

func (b byPartition) Embedders(_ context.Context, s embedding.Selection) (embedding.Set, error) {
	return b[s.Partition], nil
}

// failingProvider answers every selection with an error.
type failingProvider struct{}

func (failingProvider) Embedders(context.Context, embedding.Selection) (embedding.Set, error) {
	return embedding.Set{}, fmt.Errorf("no embedder for this partition")
}

// providerEngine opens an engine over a store, with the embedding provider
// given.
func providerEngine(t *testing.T, s *Store, p embedding.Provider) *mnemonic.Engine {
	t.Helper()
	e, err := mnemonic.New(s,
		mnemonic.WithEmbeddingProvider(p),
		mnemonic.WithWorkers(2),
		mnemonic.WithWorkFailurePolicy(quiet),
	)
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	t.Cleanup(func() { e.Close(false) })
	return e
}

func TestAnEmbeddingProviderGivesEachPartitionItsOwnFormat(t *testing.T) {
	s := open(t)
	e := providerEngine(t, s, byPartition{
		"one": {Active: namedEmbedder{"first", 3}},
		"two": {Active: namedEmbedder{"second", 4}},
	})

	ingested(t, s, e, "Bob moved to San Francisco in March.", "one")
	ingested(t, s, e, "Ann moved to Lisbon in April.", "two")

	if got := count(t, s, `SELECT count(*) FROM embeddings WHERE model = 'first'`); got != 1 {
		t.Errorf("%d vectors of the format of the first partition, want one", got)
	}
	if got := count(t, s, `SELECT count(*) FROM embeddings WHERE model = 'second'`); got != 1 {
		t.Errorf("%d vectors of the format of the second partition, want one", got)
	}
}

func TestAPartitionWithNoEmbedderTakesNoVector(t *testing.T) {
	s := open(t)
	e := providerEngine(t, s, byPartition{"one": {Active: namedEmbedder{"first", 3}}})

	ingested(t, s, e, "Bob moved to San Francisco in March.", "one")

	// The second partition has no embedder, so its embedding work stays in the
	// queue for a process that can run it.
	p := mnemonic.Partition("two")
	prepareIn(t, e, p)
	if _, err := e.Ingest(t.Context(), p, mnemonic.DocumentInput{},
		strings.NewReader("Ann moved to Lisbon in April.")); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM embeddings`); got != 1 {
		t.Errorf("%d vectors, want the one of the partition that has an embedder", got)
	}
}

func TestAProviderThatFailsLeavesTheEmbeddingWorkInTheQueue(t *testing.T) {
	s := open(t)
	e := providerEngine(t, s, failingProvider{})

	p := mnemonic.Partition("one")
	prepareIn(t, e, p)
	if _, err := e.Ingest(t.Context(), p, mnemonic.DocumentInput{},
		strings.NewReader("Bob moved to San Francisco in March.")); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM embeddings`); got != 0 {
		t.Errorf("%d vectors, want none: the provider answered with no embedder", got)
	}
}

func TestAnEmbedderAndAnEmbeddingProviderIsAFault(t *testing.T) {
	s := open(t)
	_, err := mnemonic.New(s,
		mnemonic.WithEmbedder(namedEmbedder{"first", 3}),
		mnemonic.WithEmbeddingProvider(byPartition{}),
	)
	if err == nil {
		t.Error("New() = nil, want an error for an engine given both")
	}
}
