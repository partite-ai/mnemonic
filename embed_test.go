package mnemonic

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/partite-ai/mnemonic/provider"
	"github.com/partite-ai/mnemonic/provider/embedding"
	"github.com/partite-ai/mnemonic/store"
)

type fakeEmbedder struct {
	vectors [][]float32
	err     error
	saw     []string

	// states is the format this embedder reports. It defaults to the size of
	// the vectors, so a test that gives vectors of a size states that size,
	// and a test of what a fault does states one of its own.
	states embedding.Format
}

func (f *fakeEmbedder) Format() embedding.Format {
	if f.states != (embedding.Format{}) {
		return f.states
	}
	size := 3
	if len(f.vectors) > 0 && len(f.vectors[0]) > 0 {
		size = len(f.vectors[0])
	}
	return embedding.Format{Model: "fake", Dimensions: size}
}

func (f *fakeEmbedder) Embed(_ context.Context, texts []string) (embedding.Result, error) {
	f.saw = append(f.saw, texts...)
	if f.err != nil {
		return embedding.Result{}, f.err
	}
	size := 0
	if len(f.vectors) > 0 {
		size = len(f.vectors[0])
	}
	return embedding.Result{
		Format:  embedding.Format{Model: "fake", Dimensions: size},
		Vectors: f.vectors,
	}, nil
}

// embedWork returns an engine, its store and one piece of embedding work over
// a chunk that holds text.
func embedWork(t *testing.T, em embedding.Embedder) (*fakeStore, *fakeClaimant, WorkItem) {
	t.Helper()
	s := &fakeStore{tx: &fakeTx{
		records: store.RecordSet{Chunks: []store.Chunk{
			{ID: 7, Document: 3, Text: "Bob moved to San Francisco."},
		}},
		readDoc: store.Document{ID: 3, Conversation: "conv-9"},
	}}
	c := &fakeClaimant{store: s, drained: make(chan struct{})}
	s.claim = c

	opts := []Option{}
	if em != nil {
		opts = append(opts, WithEmbedder(em))
	}
	e, err := New(s, opts...)
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	t.Cleanup(func() { e.Close(false) })

	job := store.Job{
		ID:        1,
		Partition: "tenant",
		Type:      store.JobEmbed,
		Subject:   store.JobSubject{Type: store.RecordChunk, ID: "7"},
	}
	return s, c, WorkItem{Type: WorkTypeEmbed, Partition: "tenant", engine: e, claim: c, job: job}
}

func TestEmbedWritesTheEmbeddingAndTakesTheWorkOut(t *testing.T) {
	em := &fakeEmbedder{vectors: [][]float32{{1, 2, 3}}}
	s, c, item := embedWork(t, em)

	if err := item.Run(t.Context(), nil); err != nil {
		t.Fatalf("Run() = %v", err)
	}
	if !slices.Equal(em.saw, []string{"Bob moved to San Francisco."}) {
		t.Errorf("embedded %q, want the text of the chunk", em.saw)
	}
	if len(s.tx.embeddings) != 1 {
		t.Fatalf("wrote %d embeddings, want 1", len(s.tx.embeddings))
	}
	got := s.tx.embeddings[0]
	if got.Ref != (store.RecordRef{Type: store.RecordChunk, ID: 7}) {
		t.Errorf("embedding written for %v, want the chunk the work named", got.Ref)
	}
	want := store.EmbeddingFormat{Model: "fake", Dimensions: 3}
	if got.Embedding.Format != want {
		t.Errorf("format = %v, want %v", got.Embedding.Format, want)
	}
	if !slices.Equal(got.Embedding.Vector, []float32{1, 2, 3}) {
		t.Errorf("vector = %v", got.Embedding.Vector)
	}
	if !slices.Equal(c.done, []store.JobID{1}) {
		t.Errorf("done = %v, want the work taken out of the queue", c.done)
	}
}

func TestAnEngineWithNoEmbedderLeavesTheWork(t *testing.T) {
	s, c, item := embedWork(t, nil)

	if err := item.Run(t.Context(), nil); err != nil {
		t.Fatalf("Run() = %v", err)
	}
	if !slices.Equal(c.retried, []store.JobID{1}) {
		t.Errorf("retried = %v, want the work left for a process that can run it", c.retried)
	}
	if len(c.done) != 0 || len(s.tx.embeddings) != 0 {
		t.Error("Run() wrote something without an embedder")
	}
	if len(c.reasons) != 1 || !strings.Contains(c.reasons[0], "embedder") {
		t.Errorf("reason = %q, want it to name the missing embedder", c.reasons)
	}
}

func TestContentThatIsRefusedIsSetAside(t *testing.T) {
	em := &fakeEmbedder{err: &provider.Refusal{Reason: "input is too long"}}
	_, c, item := embedWork(t, em)

	if err := item.Run(t.Context(), nil); err != nil {
		t.Fatalf("Run() = %v", err)
	}
	if !slices.Equal(c.abandoned, []store.JobID{1}) {
		t.Errorf("abandoned = %v, want the work set aside", c.abandoned)
	}
	if len(c.retried) != 0 {
		t.Error("Run() returned refused work to the queue, where it would fail again")
	}
	if len(c.reasons) != 1 || !strings.Contains(c.reasons[0], "input is too long") {
		t.Errorf("reason = %q, want the reason the provider gave", c.reasons)
	}
}

func TestAFaultThatMayPassReturnsTheWork(t *testing.T) {
	em := &fakeEmbedder{err: errors.New("connection reset")}
	_, c, item := embedWork(t, em)

	if err := item.Run(t.Context(), nil); err != nil {
		t.Fatalf("Run() = %v", err)
	}
	if !slices.Equal(c.retried, []store.JobID{1}) {
		t.Errorf("retried = %v, want the work returned to the queue", c.retried)
	}
	if len(c.abandoned) != 0 {
		t.Error("Run() set aside work that may succeed later")
	}
}

func TestARecordThatIsGoneTakesTheWorkOut(t *testing.T) {
	em := &fakeEmbedder{vectors: [][]float32{{1, 2, 3}}}
	s, c, item := embedWork(t, em)
	s.tx.records = store.RecordSet{}

	if err := item.Run(t.Context(), nil); err != nil {
		t.Fatalf("Run() = %v", err)
	}
	if !slices.Equal(c.done, []store.JobID{1}) {
		t.Errorf("done = %v, want the work taken out of the queue", c.done)
	}
	if len(em.saw) != 0 {
		t.Error("Run() embedded a record that is no longer there")
	}
	if len(s.tx.embeddings) != 0 {
		t.Error("Run() wrote an embedding for a record that is no longer there")
	}
}

func TestWorkThisProcessDoesNotKnowIsLeftAlone(t *testing.T) {
	em := &fakeEmbedder{vectors: [][]float32{{1, 2, 3}}}
	_, c, item := embedWork(t, em)
	item.Type = "something-else"

	if err := item.Run(t.Context(), nil); err != nil {
		t.Fatalf("Run() = %v", err)
	}
	if !slices.Equal(c.retried, []store.JobID{1}) {
		t.Errorf("retried = %v, want the work left for a process that knows it", c.retried)
	}
}

func TestAnEmbedderCanBeSetOnlyOnce(t *testing.T) {
	em := &fakeEmbedder{}
	s := &fakeStore{tx: &fakeTx{}}
	if _, err := New(s, WithEmbedder(em), WithEmbedder(em)); err == nil {
		t.Error("New() = nil, want an error for two embedders")
	}
	if _, err := New(s, WithEmbedder(nil)); err == nil {
		t.Error("New() = nil, want an error for an embedder that is nil")
	}
}

func TestTheStoredSizeComesFromTheVector(t *testing.T) {
	// The embedder asks for no size in particular, so what the model gave is
	// what the record holds.
	em := &fakeEmbedder{vectors: [][]float32{{1, 2, 3, 4, 5}}}
	s, _, item := embedWork(t, em)

	if err := item.Run(t.Context(), nil); err != nil {
		t.Fatalf("Run() = %v", err)
	}
	got := s.tx.embeddings[0].Embedding.Format
	if got.Dimensions != 5 {
		t.Errorf("format holds %d dimensions, want the 5 that arrived", got.Dimensions)
	}
	if got.Model != "fake" {
		t.Errorf("format holds model %q", got.Model)
	}
}

func TestAnEmbeddingOfNoDimensionsIsAFault(t *testing.T) {
	em := &fakeEmbedder{
		vectors: [][]float32{{}},
		states:  embedding.Format{Model: "fake", Dimensions: 3},
	}
	s, c, item := embedWork(t, em)

	if err := item.Run(t.Context(), nil); err != nil {
		t.Fatalf("Run() = %v", err)
	}
	if len(s.tx.embeddings) != 0 {
		t.Error("Run() wrote an embedding of no dimensions")
	}
	if len(c.retried) != 1 {
		t.Errorf("retried = %v, want the work returned to the queue", c.retried)
	}
}
