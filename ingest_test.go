package mnemonic

import (
	"context"
	"errors"
	"iter"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/partite-ai/mnemonic/internal/tokens"
	"github.com/partite-ai/mnemonic/store"
)

// fakeTx records what ingest asked the store to do. It embeds the interface,
// so any method that ingest calls without this test wiring it panics rather
// than answering with a zero value.
type fakeTx struct {
	store.WriteTx

	calls  []string
	scopes []store.Scope
	doc    store.DocumentInput
	chunks []store.ChunkInput
	jobs   []store.ChunkJob
	forDoc store.DocumentID

	records    store.RecordSet
	embeddings []store.RecordEmbedding
	readDoc    store.Document

	putDocErr    error
	stopAfter    int // stop reading chunks after this many, 0 for all
	putChunksErr error
}

func (f *fakeTx) Records(context.Context, []store.RecordRef) (store.RecordSet, error) {
	return f.records, nil
}

func (f *fakeTx) Document(_ context.Context, id store.DocumentID) (store.Document, error) {
	if f.readDoc.ID != id {
		return store.Document{}, store.ErrNotFound
	}
	return f.readDoc, nil
}

func (f *fakeTx) PutEmbeddings(_ context.Context, e []store.RecordEmbedding) error {
	f.embeddings = append(f.embeddings, e...)
	return nil
}

func (f *fakeTx) CreatePartition(context.Context) error {
	f.calls = append(f.calls, "CreatePartition")
	return nil
}

func (f *fakeTx) Scopes(context.Context) ([]store.Scope, error) {
	f.calls = append(f.calls, "Scopes")
	return f.scopes, nil
}

func (f *fakeTx) PutDocument(_ context.Context, d store.DocumentInput) (store.DocumentID, error) {
	f.calls = append(f.calls, "PutDocument")
	f.doc = d
	if f.putDocErr != nil {
		return 0, f.putDocErr
	}
	return 42, nil
}

func (f *fakeTx) PutChunks(_ context.Context, d store.DocumentID, jobs []store.ChunkJob, chunks iter.Seq[store.ChunkInput]) error {
	f.calls = append(f.calls, "PutChunks")
	f.forDoc = d
	f.jobs = jobs
	for c := range chunks {
		f.chunks = append(f.chunks, c)
		if f.stopAfter > 0 && len(f.chunks) == f.stopAfter {
			break
		}
	}
	return f.putChunksErr
}

// embeds returns the count of embedding jobs each chunk takes. A write that
// wrote no chunk takes none.
func (f *fakeTx) embeds() int {
	if len(f.chunks) == 0 {
		return 0
	}
	n := 0
	for _, w := range f.jobs {
		if w.Type == store.JobEmbed {
			n++
		}
	}
	return n
}

type fakeStore struct {
	// Embedded so that a method these tests have no business calling panics
	// rather than answering with a zero value.
	store.Store

	tx     *fakeTx
	writes int
	part   store.Partition

	claim    *fakeClaimant
	claimErr error
	opened   int
	reads    int
}

func (f *fakeStore) Claimant(context.Context) (store.Claimant, error) {
	f.opened++
	if f.claimErr != nil {
		return nil, f.claimErr
	}
	if f.claim == nil {
		f.claim = &fakeClaimant{}
	}
	return f.claim, nil
}

func (f *fakeStore) Write(ctx context.Context, p store.Partition, fn func(context.Context, store.WriteTx) error) error {
	f.writes++
	f.part = p
	return fn(ctx, f.tx)
}

// WriteSystem runs the callback over a transaction that holds nothing. The
// planner opens one before it claims, and these tests queue no work of their
// own.
func (f *fakeStore) WriteSystem(ctx context.Context, fn func(context.Context, store.SystemWriteTx) error) error {
	return fn(ctx, &fakeSystemTx{})
}

// A fakeSystemTx holds an empty pending set, so the planner packs nothing.
type fakeSystemTx struct {
	store.SystemWriteTx
}

func (f *fakeSystemTx) PlanExtraction(context.Context, store.ExtractionPlan) (int, error) {
	return 0, nil
}

func (f *fakeSystemTx) PlanMerges(context.Context) (int, error) {
	return 0, nil
}

func (f *fakeSystemTx) PendingConsolidation(context.Context, int) ([]store.GroupRef, error) {
	return nil, nil
}

func (f *fakeSystemTx) EnsureSchedule(context.Context, string, time.Time) error { return nil }

func (f *fakeStore) Read(ctx context.Context, p store.Partition, fn func(context.Context, store.ReadTx) error) error {
	f.reads++
	return fn(ctx, f.tx)
}

// newEngine returns an engine that takes no work.
func newEngine(t *testing.T, s store.Store, opts ...Option) *Engine {
	t.Helper()
	e, err := New(s, append(opts, WithoutWork())...)
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	t.Cleanup(func() { e.Close(false) })
	return e
}

func newFake(t *testing.T, scopes ...store.Scope) (*Engine, *fakeStore) {
	t.Helper()
	s := &fakeStore{tx: &fakeTx{scopes: scopes}}
	// These tests exercise ingest, so the engine takes no work.
	e, err := New(s, WithoutWork())
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	t.Cleanup(func() { e.Close(false) })
	return e, s
}

func ingest(m *Engine, d DocumentInput, content string) (DocumentID, error) {
	return m.Ingest(context.Background(), "tenant", d, strings.NewReader(content))
}

func TestIngestWritesTheDocumentAndItsChunks(t *testing.T) {
	m, s := newFake(t, store.Scope{ID: 7, Key: "user", ExtractionEnabled: true, ConsolidationEnabled: true})

	id, err := ingest(m, DocumentInput{
		ExternalID: "msg-1",
		Tags:       []Tag{{Key: "user", Value: "bob"}},
	}, "Bob moved to San Francisco in March.")
	if err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	if id != 42 {
		t.Errorf("Ingest() = %d, want the identity the store assigned", id)
	}
	if s.writes != 1 {
		t.Errorf("opened %d write transactions, want 1", s.writes)
	}
	if s.part != "tenant" {
		t.Errorf("wrote to partition %q, want %q", s.part, "tenant")
	}
	if s.tx.doc.ExternalID != "msg-1" {
		t.Errorf("external id = %q, want %q", s.tx.doc.ExternalID, "msg-1")
	}
	if len(s.tx.chunks) != 1 || s.tx.chunks[0].Text != "Bob moved to San Francisco in March." {
		t.Errorf("chunks = %v, want the whole text as one chunk", s.tx.chunks)
	}
	if s.tx.forDoc != 42 {
		t.Errorf("chunks written for document %d, want 42", s.tx.forDoc)
	}
}

// Ingest reads no scope and creates no partition. It writes the document and
// its chunks, and the store puts the chunks in the pending set.
func TestIngestWritesTheDocumentAndItsChunksAlone(t *testing.T) {
	m, s := newFake(t, store.Scope{ID: 7, Key: "user", ExtractionEnabled: true, ConsolidationEnabled: true})
	if _, err := ingest(m, DocumentInput{Tags: []Tag{{Key: "user", Value: "bob"}}}, "hello"); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	want := []string{"PutDocument", "PutChunks"}
	if !slices.Equal(s.tx.calls, want) {
		t.Errorf("calls = %v, want %v", s.tx.calls, want)
	}
}

func TestIngestTurnsIndexingIntoWorkAndAFlag(t *testing.T) {
	cases := []struct {
		indexing Indexing
		indexed  bool
		embeds   int
	}{
		{IndexAll, true, 1},
		{IndexTextOnly, true, 0},
		{IndexEmbeddingOnly, false, 1},
		{IndexNone, false, 0},
	}
	for _, c := range cases {
		m, s := newFake(t, store.Scope{ID: 1, Key: "user", ExtractionEnabled: true, ConsolidationEnabled: true})
		if _, err := ingest(m, DocumentInput{
			Indexing: c.indexing,
			Tags:     []Tag{{Key: "user", Value: "bob"}},
		}, "hello"); err != nil {
			t.Fatalf("Ingest() = %v", err)
		}
		if got := s.tx.chunks[0].Indexed; got != c.indexed {
			t.Errorf("indexing %v: chunk indexed = %v, want %v", c.indexing, got, c.indexed)
		}
		if embeds := s.tx.embeds(); embeds != c.embeds {
			t.Errorf("indexing %v: wrote %d embedding jobs, want %d", c.indexing, embeds, c.embeds)
		}
	}
}

func TestIngestOfEmptyContentWritesTheDocumentAndNoChunk(t *testing.T) {
	m, s := newFake(t)
	if _, err := m.Ingest(context.Background(), "tenant", DocumentInput{MediaType: "text/plain"}, nil); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	if len(s.tx.chunks) != 0 {
		t.Errorf("chunks = %v, want none", s.tx.chunks)
	}
	if !slices.Contains(s.tx.calls, "PutDocument") {
		t.Errorf("calls = %v, want the document written", s.tx.calls)
	}
}

func TestIngestCarriesTheFormatAndTheIndexing(t *testing.T) {
	m, s := newFake(t)
	if _, err := ingest(m, DocumentInput{
		Format:    FormatJSONLines,
		MediaType: "application/x-ndjson",
		Indexing:  IndexNone,
	}, `{"a":1}`+"\n"+`{"a":2}`+"\n"); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	if s.tx.doc.Format != store.FormatJSONLines {
		t.Errorf("format = %v, want JSON lines", s.tx.doc.Format)
	}
	if s.tx.doc.MediaType != "application/x-ndjson" {
		t.Errorf("media type = %q", s.tx.doc.MediaType)
	}
	// The declared format decides how the content was read.
	if len(s.tx.chunks) != 1 || !strings.Contains(s.tx.chunks[0].Text, `{"a":2}`) {
		t.Errorf("chunks = %v, want the two lines packed as JSON lines", s.tx.chunks)
	}
}

func TestIngestFillsTheTimeWhenTheApplicationGivesNone(t *testing.T) {
	m, s := newFake(t)
	before := time.Now()
	if _, err := ingest(m, DocumentInput{}, "hello"); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	if got := s.tx.doc.Time; got.Before(before) || got.After(time.Now()) {
		t.Errorf("time = %v, want the time of the ingest", got)
	}
}

func TestIngestKeepsTheTimeTheApplicationGave(t *testing.T) {
	m, s := newFake(t)
	said := time.Date(2024, 3, 14, 9, 0, 0, 0, time.UTC)
	if _, err := ingest(m, DocumentInput{Time: said}, "hello"); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	if !s.tx.doc.Time.Equal(said) {
		t.Errorf("time = %v, want %v", s.tx.doc.Time, said)
	}
}

func TestIngestCarriesTheSpeaker(t *testing.T) {
	m, s := newFake(t)
	if _, err := ingest(m, DocumentInput{Speaker: &Speaker{Name: "Bob", Role: SpeakerExternal}}, "hello"); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	got := s.tx.doc.Speaker
	if got == nil || got.Name != "Bob" || got.Role != store.SpeakerExternal {
		t.Errorf("speaker = %+v, want Bob as external", got)
	}
}

// No tag key is reserved, because mnemonic writes no tag of its own. A key of
// any shape is ingested and matched like the rest.
func TestIngestTakesATagKeyOfAnyShape(t *testing.T) {
	m, s := newFake(t)
	if _, err := ingest(m, DocumentInput{Tags: []Tag{{Key: "$$scope", Value: "mine"}}}, "hello"); err != nil {
		t.Errorf("Ingest() = %v, want the document written", err)
	}
	if s.writes != 1 {
		t.Errorf("opened %d write transactions, want the one that wrote it", s.writes)
	}
	if len(s.tx.doc.Tags) != 1 || s.tx.doc.Tags[0].Key != "$$scope" {
		t.Errorf("the document holds the tags %v, want the one it was given", s.tx.doc.Tags)
	}
}

func TestIngestReportsADuplicateExternalIDInItsOwnVocabulary(t *testing.T) {
	m, s := newFake(t)
	s.tx.putDocErr = store.ErrDuplicateExternalID

	_, err := ingest(m, DocumentInput{ExternalID: "msg-1"}, "hello")
	if !errors.Is(err, ErrDuplicateExternalID) {
		t.Fatalf("Ingest() = %v, want ErrDuplicateExternalID", err)
	}
	if errors.Is(err, store.ErrDuplicateExternalID) {
		t.Error("Ingest() leaked the error of the store to the caller")
	}
}

func TestIngestSplitsWithTheBudgetTheOptionGave(t *testing.T) {
	s := &fakeStore{tx: &fakeTx{}}
	m := newEngine(t, s, WithChunkBudget(20))

	if _, err := m.Ingest(context.Background(), "tenant", DocumentInput{},
		strings.NewReader(strings.Repeat("word ", 40))); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	if len(s.tx.chunks) < 5 {
		t.Errorf("wrote %d chunks, want the text cut to the budget", len(s.tx.chunks))
	}
	for i, c := range s.tx.chunks {
		if c.Index != i {
			t.Errorf("chunk %d carries index %d", i, c.Index)
		}
		if len([]rune(c.Text)) > 20 {
			t.Errorf("chunk %d is %d characters, want 20 at most", i, len([]rune(c.Text)))
		}
	}
}

func TestIngestReportsAContentThatFailsToRead(t *testing.T) {
	s := &fakeStore{tx: &fakeTx{}}
	m := newEngine(t, s)
	want := errors.New("connection reset")

	_, err := m.Ingest(context.Background(), "tenant", DocumentInput{Format: FormatJSON},
		&failingReader{head: `[{"a":1},`, err: want})
	if !errors.Is(err, want) {
		t.Errorf("Ingest() = %v, want %v", err, want)
	}
}

func TestIngestStopsWhenTheStoreStopsReadingChunks(t *testing.T) {
	s := &fakeStore{tx: &fakeTx{stopAfter: 2}}
	m := newEngine(t, s, WithChunkBudget(20))

	if _, err := m.Ingest(context.Background(), "tenant", DocumentInput{},
		strings.NewReader(strings.Repeat("word ", 200))); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	if len(s.tx.chunks) != 2 {
		t.Errorf("read %d chunks, want the 2 the store took", len(s.tx.chunks))
	}
}

type failingReader struct {
	head string
	err  error
}

func (f *failingReader) Read(p []byte) (int, error) {
	if f.head != "" {
		n := copy(p, f.head)
		f.head = f.head[n:]
		return n, nil
	}
	return 0, f.err
}

// A document of several chunks gives the store the jobs of every chunk once.
func TestIngestGivesTheStoreTheWorkOfEveryChunk(t *testing.T) {
	s := &fakeStore{tx: &fakeTx{scopes: []store.Scope{{ID: 1, Key: "user", ExtractionEnabled: true, ConsolidationEnabled: true}}}}
	m := newEngine(t, s, WithChunkBudget(20))

	if _, err := m.Ingest(context.Background(), "tenant", DocumentInput{
		Tags: []Tag{{Key: "user", Value: "bob"}},
	}, strings.NewReader(strings.Repeat("word ", 40))); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	if len(s.tx.chunks) < 5 {
		t.Fatalf("wrote %d chunks, want several", len(s.tx.chunks))
	}
	if len(s.tx.jobs) != 1 || s.tx.jobs[0].Type != store.JobEmbed {
		t.Errorf("the chunks take the jobs %+v, want an embedding", s.tx.jobs)
	}
}

// Every record costs the estimate against a budget, so the costs that one
// budget adds up are in one unit. A chunk holds the estimate of its text.
func TestIngestWritesTheEstimateOfEachChunk(t *testing.T) {
	s := &fakeStore{tx: &fakeTx{}}
	m := newEngine(t, s)

	const text = "Bob moved to San Francisco in March."
	if _, err := m.Ingest(context.Background(), "tenant", DocumentInput{},
		strings.NewReader(text)); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	if len(s.tx.chunks) != 1 {
		t.Fatalf("wrote %d chunks, want 1", len(s.tx.chunks))
	}
	if got, want := s.tx.chunks[0].Tokens, tokens.Estimate(text); got != want {
		t.Errorf("chunk holds %d tokens, want the estimate of %d", got, want)
	}
}
