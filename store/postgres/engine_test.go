package postgres

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/partite-ai/mnemonic"
	"github.com/partite-ai/mnemonic/provider/embedding"
	"github.com/partite-ai/mnemonic/store"
	"github.com/partite-ai/mnemonic/store/postgres/models"
)

// fakeEmbedder answers with a vector for each text and records what it saw.
type fakeEmbedder struct {
	mu  sync.Mutex
	saw []string
}

func (f *fakeEmbedder) Format() embedding.Format {
	return embedding.Format{Model: "fake", Dimensions: 3}
}

func (f *fakeEmbedder) Embed(_ context.Context, texts []string) (embedding.Result, error) {
	f.mu.Lock()
	f.saw = append(f.saw, texts...)
	f.mu.Unlock()

	vectors := make([][]float32, len(texts))
	for i := range vectors {
		vectors[i] = []float32{1.5, -2.5, 3.5}
	}
	return embedding.Result{
		Format:  embedding.Format{Model: "fake", Dimensions: 3},
		Vectors: vectors,
	}, nil
}

func (f *fakeEmbedder) seen() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.saw...)
}

// vectors counts the vectors of one size.
func vectors(t *testing.T, s *Store, dimensions int, where string, args ...any) int64 {
	t.Helper()
	query := "SELECT count(*) FROM embeddings WHERE dimensions = $1"
	if where != "" {
		query += " AND " + where
	}
	args = append([]any{dimensions}, args...)
	var n int64
	err := s.read(t.Context(), func(ctx context.Context, c *conn) error {
		for row, err := range c.Query(ctx, query, args...) {
			if err != nil {
				return err
			}
			if err := row.Scan(&n); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("count the vectors of %d dimensions: %v", dimensions, err)
	}
	return n
}

// waitFor runs an engine's work until the condition holds, or gives up.
//
// An engine runs no work of its own, so a test that waits for the result of
// work runs that work here. It takes what is waiting, runs it, and looks again.
func waitFor(t *testing.T, e *mnemonic.Engine, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		// The work runs before the condition is read. An ingest leaves its
		// chunks waiting for nothing until a planning run packs them, so a
		// condition over the queue is true before anything has been planned.
		ran := runWork(t, e)
		if cond() {
			return
		}
		if !ran {
			time.Sleep(10 * time.Millisecond)
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

// runWork packs what is waiting for extraction, takes the work that is waiting
// and runs it. It reports whether it ran any.
//
// The packing is here because an engine plans nothing of its own: a chunk that
// an ingest left waiting becomes work when something calls for it.
func runWork(t *testing.T, e *mnemonic.Engine) bool {
	t.Helper()
	if err := e.PlanExtract(t.Context(), "tenant", scopesOf("tenant")); err != nil {
		t.Logf("PlanExtraction() = %v", err)
	}
	items, err := e.TakeWork(t.Context(), 8, mnemonic.WorkFilter{})
	if err != nil {
		return false
	}
	for _, item := range items {
		if err := item.Run(t.Context(), scopesOf("tenant")); err != nil {
			t.Logf("work of kind %s failed: %v", item.Type, err)
		}
	}
	return len(items) > 0
}

func TestAnEngineEmbedsWhatItIngests(t *testing.T) {
	s := open(t)
	em := &fakeEmbedder{}
	e, err := mnemonic.New(s, mnemonic.WithEmbedder(em), mnemonic.WithWorkFailurePolicy(quiet))
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	defer e.Close(false)
	prepare(t)

	const text = "Bob moved to San Francisco in March."
	if _, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{},
		strings.NewReader(text)); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}

	waitFor(t, e, "the embedding to be written", func() bool {
		return vectors(t, s, 3, "") == 1
	})
	waitFor(t, e, "the embedding work to leave the queue", func() bool {
		return count(t, s, `SELECT count(*) FROM jobs WHERE type = 'embed'`) == 0
	})

	if saw := em.seen(); len(saw) != 1 || saw[0] != text {
		t.Errorf("embedded %q, want the text of the chunk", saw)
	}
	if got := vectors(t, s, 3, "subject_type = 'chunk' AND model = 'fake'"); got != 1 {
		t.Errorf("vectors of the right shape = %d, want 1", got)
	}

	// The engine has no extraction model, so the chunk waits in the pending
	// set for a process that has one.
	if got := count(t, s, `SELECT count(*) FROM pending_extraction`); got != 1 {
		t.Errorf("%d chunks wait for extraction, want the one that was ingested", got)
	}
}

func TestAnEngineEmbedsEveryChunkOfALongDocument(t *testing.T) {
	s := open(t)
	em := &fakeEmbedder{}
	e, err := mnemonic.New(s,
		mnemonic.WithEmbedder(em), mnemonic.WithChunkBudget(40),
		mnemonic.WithWorkFailurePolicy(quiet))
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	defer e.Close(false)
	prepare(t)

	if _, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{},
		strings.NewReader(strings.Repeat("word ", 100))); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	chunks := count(t, s, `SELECT count(*) FROM chunks`)
	if chunks < 5 {
		t.Fatalf("chunks = %d, want several", chunks)
	}
	waitFor(t, e, "every chunk to be embedded", func() bool {
		return vectors(t, s, 3, "") == chunks
	})
}

func TestTheVectorComesBackAsItWasWritten(t *testing.T) {
	s := open(t)
	em := &fakeEmbedder{}
	e, err := mnemonic.New(s, mnemonic.WithEmbedder(em),
		mnemonic.WithWorkFailurePolicy(quiet))
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	defer e.Close(false)
	prepare(t)

	if _, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{},
		strings.NewReader("hello")); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	waitFor(t, e, "the embedding to be written", func() bool {
		return vectors(t, s, 3, "") == 1
	})

	// The vector sits in its row, as the embedder wrote it.
	var raw string
	err = s.read(t.Context(), func(ctx context.Context, c *conn) error {
		for row, err := range c.Query(ctx, `SELECT CAST(embedding AS text) FROM embeddings WHERE dimensions = 3`) {
			if err != nil {
				return err
			}
			if err := row.Scan(&raw); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("read the vector: %v", err)
	}
	got, err := models.ParseVector(raw)
	if err != nil {
		t.Fatalf("ParseVector() = %v", err)
	}
	want := []float32{1.5, -2.5, 3.5}
	if len(got) != len(want) {
		t.Fatalf("vector of %d dimensions, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("vector = %v, want %v", got, want)
			break
		}
	}
}

func TestTheNearestEmbeddingIsFound(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	if _, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{},
		strings.NewReader("one. two. three.")); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}

	// Give three chunks three vectors that are far apart, so the nearest is
	// beyond doubt.
	var ids []int64
	if err := s.read(t.Context(), func(ctx context.Context, c *conn) error {
		for row, err := range c.Query(ctx, `SELECT id FROM chunks ORDER BY id`) {
			if err != nil {
				return err
			}
			var id int64
			if err := row.Scan(&id); err != nil {
				return err
			}
			ids = append(ids, id)
		}
		return nil
	}); err != nil {
		t.Fatalf("read the chunks: %v", err)
	}
	if len(ids) == 0 {
		t.Fatal("the document made no chunks")
	}

	vectors := [][]float32{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}}
	err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		for i, id := range ids {
			v := vectors[i%len(vectors)]
			if err := tx.PutEmbeddings(ctx, []store.RecordEmbedding{{
				Ref: store.RecordRef{Type: store.RecordChunk, ID: id},
				Embedding: store.Embedding{
					Format: store.EmbeddingFormat{Model: "test", Dimensions: 3},
					Vector: v,
				},
			}}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("write the embeddings: %v", err)
	}

	// A query beside the second vector finds the record that holds it.
	want := ids[1%len(ids)]
	var got int64
	err = s.read(t.Context(), func(ctx context.Context, c *conn) error {
		for row, err := range c.Query(ctx, `
			SELECT subject_id FROM embeddings
			WHERE model = 'test' AND dimensions = 3
			ORDER BY embedding <=> CAST($1 AS vector) LIMIT 1`,
			models.FormatVector([]float32{0, 0.9, 0})) {
			if err != nil {
				return err
			}
			if err := row.Scan(&got); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("search for the nearest vector: %v", err)
	}
	if got != want {
		t.Errorf("the nearest record is %d, want %d", got, want)
	}
}

func TestASecondEmbeddingOfOneFormatReplacesTheFirst(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	if _, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{},
		strings.NewReader("hello")); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	ref := store.RecordRef{Type: store.RecordChunk, ID: 1}
	put := func(v []float32) {
		t.Helper()
		err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
			return tx.PutEmbeddings(ctx, []store.RecordEmbedding{{
				Ref: ref,
				Embedding: store.Embedding{
					Format: store.EmbeddingFormat{Model: "test", Dimensions: 3},
					Vector: v,
				},
			}})
		})
		if err != nil {
			t.Fatalf("PutEmbeddings() = %v", err)
		}
	}
	put([]float32{1, 2, 3})
	put([]float32{4, 5, 6})

	if got := vectors(t, s, 3, ""); got != 1 {
		t.Errorf("vectors = %d, want the second to replace the first", got)
	}
}

func TestARecordCanHoldTwoFormatsAtOnce(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	if _, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{},
		strings.NewReader("hello")); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	ref := store.RecordRef{Type: store.RecordChunk, ID: 1}
	err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		return tx.PutEmbeddings(ctx, []store.RecordEmbedding{
			{Ref: ref, Embedding: store.Embedding{
				Format: store.EmbeddingFormat{Model: "old", Dimensions: 3},
				Vector: []float32{1, 2, 3}}},
			{Ref: ref, Embedding: store.Embedding{
				Format: store.EmbeddingFormat{Model: "new", Dimensions: 4},
				Vector: []float32{1, 2, 3, 4}}},
		})
	})
	if err != nil {
		t.Fatalf("PutEmbeddings() = %v", err)
	}
	// The records in the old format keep answering while the new one is
	// written, so each size holds a table of its own.
	if got := vectors(t, s, 3, ""); got != 1 {
		t.Errorf("vectors of 3 dimensions = %d, want 1", got)
	}
	if got := vectors(t, s, 4, ""); got != 1 {
		t.Errorf("vectors of 4 dimensions = %d, want 1", got)
	}
}

func TestRemovingAChunkRemovesItsVector(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	id, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{},
		strings.NewReader("hello"))
	if err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	err = s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		return tx.PutEmbeddings(ctx, []store.RecordEmbedding{{
			Ref: store.RecordRef{Type: store.RecordChunk, ID: 1},
			Embedding: store.Embedding{
				Format: store.EmbeddingFormat{Model: "test", Dimensions: 3},
				Vector: []float32{1, 2, 3},
			},
		}})
	})
	if err != nil {
		t.Fatalf("PutEmbeddings() = %v", err)
	}

	err = s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		return tx.DeleteDocument(ctx, store.DocumentID(id))
	})
	if err != nil {
		t.Fatalf("DeleteDocument() = %v", err)
	}
	if got := vectors(t, s, 3, ""); got != 0 {
		t.Errorf("vectors = %d, want none after the document went", got)
	}
}

func TestASearchReadsOneConversationAtATime(t *testing.T) {
	s := open(t)
	em := &fakeEmbedder{}
	e, err := mnemonic.New(s, mnemonic.WithEmbedder(em),
		mnemonic.WithWorkFailurePolicy(quiet))
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	defer e.Close(false)
	prepare(t)

	// Two chunks of two conversations, embedded alike.
	for _, c := range []mnemonic.ConversationID{"conv-1", "conv-2"} {
		if _, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{Conversation: c},
			strings.NewReader("hello")); err != nil {
			t.Fatalf("Ingest() = %v", err)
		}
	}
	waitFor(t, e, "both vectors to be written", func() bool {
		return vectors(t, s, 3, "") == 2
	})

	var got []int64
	err = s.read(t.Context(), func(ctx context.Context, c *conn) error {
		for row, err := range c.Query(ctx, `
			SELECT subject_id FROM embeddings
			WHERE model = 'fake' AND dimensions = 3 AND subject_type = 'chunk'
			  AND scope_value = 'conv-1'
			ORDER BY embedding <=> CAST($1 AS vector) LIMIT 10`,
			models.FormatVector([]float32{1.5, -2.5, 3.5})) {
			if err != nil {
				return err
			}
			var id int64
			if err := row.Scan(&id); err != nil {
				return err
			}
			got = append(got, id)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("search one conversation: %v", err)
	}
	if len(got) != 1 {
		t.Errorf("the search found %v, want the one chunk of that conversation", got)
	}
}

func TestASearchReadsOneKindOfRecordAtATime(t *testing.T) {
	s := open(t)
	facts, pass := consolidated(t, s, "Bob moved to Lisbon", "Bob rents a flat")
	var chunk int64
	var observation store.ObservationID
	err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		var err error
		observation, err = tx.CreateObservation(ctx, store.ObservationCreate{
			Scope: pass.Scope, ScopeTag: allTag, Class: store.ClassWorld,
			Topic: "where Bob lives", Text: "Bob moved to Lisbon and rents a flat.",
			Facts: facts, Tokens: 8,
		})
		if err != nil {
			return err
		}
		held, err := tx.Facts(ctx, facts[:1])
		if err != nil {
			return err
		}
		chunk = int64(held[0].Chunk)

		// A chunk and an observation with the same vector.
		return tx.PutEmbeddings(ctx, []store.RecordEmbedding{
			{
				Ref: store.RecordRef{Type: store.RecordChunk, ID: chunk},
				Embedding: store.Embedding{
					Format: store.EmbeddingFormat{Model: "m", Dimensions: 3},
					Vector: []float32{1, 0, 0}},
			},
			{
				Ref: store.RecordRef{Type: store.RecordObservation, ID: int64(observation)},
				Embedding: store.Embedding{
					Format: store.EmbeddingFormat{Model: "m", Dimensions: 3},
					Vector: []float32{1, 0, 0}},
			},
		})
	})
	if err != nil {
		t.Fatalf("PutEmbeddings() = %v", err)
	}

	// The kind of record tells the two apart.
	if got := vectors(t, s, 3, "subject_type = 'chunk' AND model = 'm'"); got != 1 {
		t.Errorf("chunks = %d, want 1", got)
	}
	if got := vectors(t, s, 3, "subject_type = 'observation' AND model = 'm'"); got != 1 {
		t.Errorf("observations = %d, want 1", got)
	}
}

func TestAChunkCarriesNoScope(t *testing.T) {
	s := open(t)
	em := &fakeEmbedder{}
	e, err := mnemonic.New(s, mnemonic.WithEmbedder(em),
		mnemonic.WithWorkFailurePolicy(quiet))
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	defer e.Close(false)
	prepare(t)

	if _, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{},
		strings.NewReader("hello")); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	waitFor(t, e, "the vector to be written", func() bool {
		return vectors(t, s, 3, "") == 1
	})
	if got := vectors(t, s, 3, "scope_value = ''"); got != 1 {
		t.Errorf("chunks with no conversation = %d, want 1", got)
	}
}

// A record holds one embedding for each format, and a write in a format the
// record holds already takes the place of the one it held.
func TestAnEmbeddingTakesThePlaceOfTheOneOfItsFormat(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	if _, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{},
		strings.NewReader("hello")); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	ref := store.RecordRef{Type: store.RecordChunk, ID: 1}
	put := func(model string, v []float32) {
		t.Helper()
		err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
			return tx.PutEmbeddings(ctx, []store.RecordEmbedding{{
				Ref: ref,
				Embedding: store.Embedding{
					Format: store.EmbeddingFormat{Model: model, Dimensions: len(v)},
					Vector: v,
				},
			}})
		})
		if err != nil {
			t.Fatalf("PutEmbeddings() = %v", err)
		}
	}
	put("m", []float32{1, 2, 3})
	put("m", []float32{4, 5, 6}) // replaces the first
	put("other", []float32{7, 8, 9})

	if got := count(t, s, `SELECT count(*) FROM embeddings`); got != 2 {
		t.Errorf("rows = %d, want one for each format", got)
	}
	var held []store.Embedding
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		got, err := tx.Embeddings(ctx, store.EmbeddingFormat{Model: "m", Dimensions: 3},
			[]store.RecordRef{ref})
		if e, ok := got[ref]; ok {
			held = append(held, e)
		}
		return err
	}); err != nil {
		t.Fatalf("Embeddings() = %v", err)
	}
	if len(held) != 1 || !slices.Equal(held[0].Vector, []float32{4, 5, 6}) {
		t.Errorf("the embedding in m is %v, want the one written last", held)
	}
}

func TestAChunkTakesItsConversationAsItsScope(t *testing.T) {
	s := open(t)
	em := &fakeEmbedder{}
	e, err := mnemonic.New(s, mnemonic.WithEmbedder(em),
		mnemonic.WithWorkFailurePolicy(quiet))
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	defer e.Close(false)
	prepare(t)

	// The working memory read scores the chunks of one conversation against
	// each other, so that is the set a chunk search is held to.
	if _, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{
		Conversation: "conv-9",
		Sequence:     3,
	}, strings.NewReader("hello")); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	waitFor(t, e, "the vector to be written", func() bool {
		return vectors(t, s, 3, "") == 1
	})
	if got := vectors(t, s, 3, "scope_value = 'conv-9'"); got != 1 {
		t.Errorf("vectors of the conversation = %d, want 1", got)
	}
}

func TestAChunkOfNoConversationTakesNoScope(t *testing.T) {
	s := open(t)
	em := &fakeEmbedder{}
	e, err := mnemonic.New(s, mnemonic.WithEmbedder(em),
		mnemonic.WithWorkFailurePolicy(quiet))
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	defer e.Close(false)
	prepare(t)

	if _, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{},
		strings.NewReader("hello")); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	waitFor(t, e, "the vector to be written", func() bool {
		return vectors(t, s, 3, "") == 1
	})
	if got := vectors(t, s, 3, "scope_value = ''"); got != 1 {
		t.Errorf("vectors with no scope = %d, want 1", got)
	}
}

func TestAChunkNamesItsDocumentAndCarriesItsTime(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	said := time.Date(2024, 3, 14, 9, 0, 0, 0, time.UTC)
	if _, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{
		Time:         said,
		Conversation: "conv-9",
		Sequence:     7,
	}, strings.NewReader("hello")); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}

	var got store.Chunk
	err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		set, err := tx.Records(ctx, []store.RecordRef{{Type: store.RecordChunk, ID: 1}})
		if err != nil {
			return err
		}
		if len(set.Chunks) != 1 {
			t.Fatalf("Records() = %d chunks, want 1", len(set.Chunks))
		}
		got = set.Chunks[0]
		return nil
	})
	if err != nil {
		t.Fatalf("Read() = %v", err)
	}
	if !got.Time.Equal(said) {
		t.Errorf("chunk time = %v, want %v", got.Time, said)
	}
	if got.Document == 0 {
		t.Error("chunk names no document")
	}

	// Everything else about the document is read from the document.
	var doc store.Document
	err = s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		doc, err = tx.Document(ctx, got.Document)
		return err
	})
	if err != nil {
		t.Fatalf("Document() = %v", err)
	}
	if doc.Conversation != "conv-9" {
		t.Errorf("document conversation = %q, want conv-9", doc.Conversation)
	}
	if doc.Sequence != 7 {
		t.Errorf("document sequence = %d, want 7", doc.Sequence)
	}
}
