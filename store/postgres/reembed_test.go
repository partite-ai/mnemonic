package postgres

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/partite-ai/mnemonic"
	"github.com/partite-ai/mnemonic/provider"
	"github.com/partite-ai/mnemonic/provider/embedding"
	"github.com/partite-ai/mnemonic/store"
)

// a namedEmbedder answers with one vector for each text, in a format of its
// own. Two of them stand for the old model and the new one.
type namedEmbedder struct {
	model string
	size  int
}

func (n namedEmbedder) Format() embedding.Format {
	return embedding.Format{Model: n.model, Dimensions: n.size}
}

func (n namedEmbedder) Embed(_ context.Context, texts []string) (embedding.Result, error) {
	vectors := make([][]float32, len(texts))
	for i := range vectors {
		v := make([]float32, n.size)
		for j := range v {
			v[j] = float32(j + 1)
		}
		vectors[i] = v
	}
	return embedding.Result{Format: n.Format(), Vectors: vectors}, nil
}

// engineWith opens an engine over a store, with the embedders given.
func engineWith(t *testing.T, s *Store, active, pending embedding.Embedder) *mnemonic.Engine {
	t.Helper()
	opts := []mnemonic.Option{
		mnemonic.WithEmbedder(active),
		mnemonic.WithWorkers(2),
		mnemonic.WithWorkFailurePolicy(quiet),
	}
	if pending != nil {
		opts = append(opts, mnemonic.WithPendingEmbedder(pending))
	}
	e, err := mnemonic.New(s, opts...)
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	t.Cleanup(func() { e.Close(false) })
	prepare(t, e)
	return e
}

// ingested writes one document and waits for its embedding work to leave the
// queue.
func ingested(t *testing.T, s *Store, e *mnemonic.Engine, text string, into ...mnemonic.Partition) {
	t.Helper()
	p := mnemonic.Partition("tenant")
	if len(into) > 0 {
		p = into[0]
	}
	prepareIn(t, e, p)
	if _, err := e.Ingest(t.Context(), p, mnemonic.DocumentInput{},
		strings.NewReader(text)); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	waitFor(t, "the embedding work to leave the queue", func() bool {
		return count(t, s, `SELECT count(*) FROM jobs WHERE type = 'embed'`) == 0
	})
}

func TestAPendingEmbedderWritesASecondFormatAsItGoes(t *testing.T) {
	s := open(t)
	e := engineWith(t, s, namedEmbedder{"old", 3}, namedEmbedder{"new", 4})
	ingested(t, s, e, "Bob moved to San Francisco in March.")

	if got := count(t, s, `SELECT count(*) FROM embeddings WHERE model = 'old'`); got != 1 {
		t.Errorf("%d vectors in the active format, want the one the chunk holds", got)
	}
	if got := count(t, s, `SELECT count(*) FROM embeddings WHERE model = 'new'`); got != 1 {
		t.Errorf("%d vectors in the pending format, want the one the chunk holds", got)
	}
	if got := vectors(t, s, 4, "model = 'new'"); got != 1 {
		t.Errorf("%d vectors of four dimensions, want the one the pending embedder wrote", got)
	}
}

// refusingEmbedder is a namedEmbedder that refuses every request holding one
// text.
type refusingEmbedder struct {
	namedEmbedder
	refuse string
}

func (r refusingEmbedder) Embed(ctx context.Context, texts []string) (embedding.Result, error) {
	if slices.Contains(texts, r.refuse) {
		return embedding.Result{}, &provider.Refusal{Reason: "input is too long"}
	}
	return r.namedEmbedder.Embed(ctx, texts)
}

// Reembed writes the new format for every record that holds the old one, in
// every partition, a batch at a time, and queues no work to do it.
func TestReembedWritesTheNewFormatForEveryRecordThatLacksIt(t *testing.T) {
	s := open(t)

	// One engine writes the old format into two partitions.
	first := engineWith(t, s, namedEmbedder{"old", 3}, nil)
	ingested(t, s, first, "Bob moved to San Francisco in March.")
	ingested(t, s, first, "Jane moved to Porto in May.", "other")
	if err := first.WriteFact(t.Context(), "tenant", mnemonic.WrittenFact{
		Text: "Bob prefers tea", Class: mnemonic.ClassWorld,
	}); err != nil {
		t.Fatalf("WriteFact() = %v", err)
	}
	first.Close(false)
	records := count(t, s, `SELECT count(*) FROM embeddings WHERE model = 'old'`)
	if records < 3 {
		t.Fatalf("%d records hold the old format, want the chunks and the fact", records)
	}

	// The utility holds no embedder of its own, and a batch of one makes it
	// read the store one record at a time.
	e, err := mnemonic.New(s, mnemonic.WithoutWork(), mnemonic.WithEmbedBatch(1))
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	t.Cleanup(func() { e.Close(false) })
	prepare(t, e)
	got, err := e.Reembed(t.Context(), namedEmbedder{"new", 4})
	if err != nil {
		t.Fatalf("Reembed() = %v", err)
	}
	if got.Embedded != int(records) || got.Refused != 0 {
		t.Errorf("Reembed() = %+v, want the %d records that held the old format", got, records)
	}
	if n := vectors(t, s, 4, "model = 'new'"); n != records {
		t.Errorf("%d vectors of the new format, want %d", n, records)
	}
	if n := count(t, s, `SELECT count(*) FROM embeddings WHERE model = 'old'`); n != records {
		t.Error("the old vectors went, and a recall reads them until the swap")
	}
	if n := count(t, s, `SELECT count(*) FROM jobs WHERE type = 'embed'`); n != 0 {
		t.Errorf("%d embedding jobs, want none: a re-embed runs in the call", n)
	}

	// Every record holds the format, so a second call writes nothing.
	again, err := e.Reembed(t.Context(), namedEmbedder{"new", 4})
	if err != nil || again.Embedded != 0 {
		t.Errorf("a second Reembed() = %+v, %v, want nothing written", again, err)
	}
}

// A record that the embedder refuses is left without the format and counted,
// and the call goes on to the rest and ends.
func TestReembedLeavesARefusedRecordAndGoesOn(t *testing.T) {
	s := open(t)
	first := engineWith(t, s, namedEmbedder{"old", 3}, nil)
	for _, text := range []string{"one.", "too long.", "three."} {
		ingested(t, s, first, text)
	}
	first.Close(false)

	e, err := mnemonic.New(s, mnemonic.WithoutWork())
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	t.Cleanup(func() { e.Close(false) })
	prepare(t, e)
	got, err := e.Reembed(t.Context(), refusingEmbedder{namedEmbedder{"new", 4}, "too long."})
	if err != nil {
		t.Fatalf("Reembed() = %v", err)
	}
	if got.Embedded != 2 || got.Refused != 1 {
		t.Errorf("Reembed() = %+v, want two records written and the one refused", got)
	}
	if n := count(t, s, `SELECT count(*) FROM embeddings e JOIN chunks c ON c.id = e.subject_id
		WHERE e.subject_type = 'chunk' AND e.model = 'new' AND c.text = 'too long.'`); n != 0 {
		t.Error("the refused record holds the new format")
	}
}

func TestReembedPassesOverARecordThatHoldsNoEmbedding(t *testing.T) {
	s := open(t)
	e := engineWith(t, s, namedEmbedder{"old", 3}, nil)

	// A document that asked for no embedding holds none, and must stay that
	// way.
	if _, err := e.Ingest(t.Context(), "tenant",
		mnemonic.DocumentInput{Indexing: mnemonic.IndexNone},
		strings.NewReader("Bob moved to San Francisco in March.")); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	got, err := e.Reembed(t.Context(), namedEmbedder{"new", 4})
	if err != nil {
		t.Fatalf("Reembed() = %v", err)
	}
	if got.Embedded != 0 {
		t.Errorf("Reembed() = %+v, want nothing written for a document that asked for no embedding", got)
	}
	if n := count(t, s, `SELECT count(*) FROM embeddings`); n != 0 {
		t.Errorf("%d vectors, want none", n)
	}
}

// A chunk whose embedding work never ran holds no vector at all, and so does a
// fact written while the engine had no embedder. A re-embed reads both: a chunk
// because the document it came from asks for an embedding, and a fact because
// every fact takes one. The work that was lost is made good rather than left
// out for ever.
func TestReembedWritesTheFormatForARecordThatHoldsNoVector(t *testing.T) {
	s := open(t)

	// An engine with no embedder writes a document and a fact. The embedding
	// work of the chunks stays in the queue, so nothing holds a vector.
	first, err := mnemonic.New(s, mnemonic.WithoutWork())
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	prepare(t, first)
	if _, err := first.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{},
		strings.NewReader("Bob moved to San Francisco in March.")); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	if err := first.WriteFact(t.Context(), "tenant", mnemonic.WrittenFact{
		Text: "Bob prefers tea", Class: mnemonic.ClassWorld,
	}); err != nil {
		t.Fatalf("WriteFact() = %v", err)
	}
	first.Close(false)
	if n := count(t, s, `SELECT count(*) FROM embeddings`); n != 0 {
		t.Fatalf("%d vectors after an ingest with no embedder, want none", n)
	}
	want := count(t, s, `SELECT count(*) FROM chunks`) + count(t, s, `SELECT count(*) FROM facts`)

	e, err := mnemonic.New(s, mnemonic.WithoutWork())
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	t.Cleanup(func() { e.Close(false) })
	prepare(t, e)
	got, err := e.Reembed(t.Context(), namedEmbedder{"new", 4})
	if err != nil {
		t.Fatalf("Reembed() = %v", err)
	}
	if int64(got.Embedded) != want {
		t.Errorf("Reembed() wrote %d vectors, want %d for the chunks and the fact", got.Embedded, want)
	}
	if n := vectors(t, s, 4, "model = 'new'"); n != want {
		t.Errorf("%d vectors of the new format, want %d", n, want)
	}
}

func TestReembedWithNoEmbedderIsAnError(t *testing.T) {
	s := open(t)
	e := engineWith(t, s, namedEmbedder{"old", 3}, nil)
	if _, err := e.Reembed(t.Context(), nil); err == nil {
		t.Error("Reembed() = nil, want an error when nothing states the new format")
	}
}

func TestCleanupEmbeddingsRemovesTheFormatsNoEmbedderProduces(t *testing.T) {
	s := open(t)

	// The build-out writes both formats.
	building := engineWith(t, s, namedEmbedder{"old", 3}, namedEmbedder{"new", 4})
	ingested(t, s, building, "Bob moved to San Francisco in March.")
	keepBoth := []embedding.Format{{Model: "old", Dimensions: 3}, {Model: "new", Dimensions: 4}}
	if err := building.CleanupEmbeddings(t.Context(), keepBoth); err != nil {
		t.Fatalf("CleanupEmbeddings() = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM embeddings`); got != 2 {
		t.Errorf("%d vectors, want both: an engine that holds a pending format keeps it", got)
	}
	building.Close(false)

	// The swap makes the new format the active one, and nothing produces the
	// old one.
	e := engineWith(t, s, namedEmbedder{"new", 4}, nil)
	if err := e.CleanupEmbeddings(t.Context(), []embedding.Format{{Model: "new", Dimensions: 4}}); err != nil {
		t.Fatalf("CleanupEmbeddings() = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM embeddings WHERE model = 'old'`); got != 0 {
		t.Errorf("%d vectors of the old format, want none", got)
	}
	if got := count(t, s, `SELECT count(*) FROM embeddings WHERE model = 'new'`); got != 1 {
		t.Errorf("%d vectors of the new format, want the one that answers", got)
	}
	if got := vectors(t, s, 3, "model = 'old'"); got != 0 {
		t.Errorf("%d vectors of the old model remain", got)
	}
}

func TestAPendingEmbedderOfTheFormatTheActiveOneProducesIsAFault(t *testing.T) {
	s := open(t)
	_, err := mnemonic.New(s, mnemonic.WithoutWork(),
		mnemonic.WithEmbedder(namedEmbedder{"old", 3}),
		mnemonic.WithPendingEmbedder(namedEmbedder{"old", 3}))
	if err == nil {
		t.Error("New() = nil, want an error for two embedders of one format")
	}
	_, err = mnemonic.New(s, mnemonic.WithoutWork(),
		mnemonic.WithPendingEmbedder(namedEmbedder{"new", 4}))
	if err == nil {
		t.Error("New() = nil, want an error for a pending embedder and no embedder")
	}
}

func TestAFactTakesEveryFormatTheEngineWrites(t *testing.T) {
	s := open(t)
	e := engineWith(t, s, namedEmbedder{"old", 3}, namedEmbedder{"new", 4})
	if err := e.WriteFact(t.Context(), "tenant", mnemonic.WrittenFact{
		Text:       "Bob prefers meetings in the morning",
		Class:      mnemonic.ClassExperience,
		ObservedAt: time.Now(),
	}); err != nil {
		t.Fatalf("WriteFact() = %v", err)
	}
	waitFor(t, "the embedding work to leave the queue", func() bool {
		return count(t, s, `SELECT count(*) FROM jobs WHERE type = 'embed'`) == 0
	})
	if got := count(t, s,
		`SELECT count(*) FROM embeddings WHERE subject_type = 'fact'`); got != 2 {
		t.Errorf("%d vectors on the fact, want one for each format the engine writes", got)
	}
}

func TestExtractionWritesEveryFormatAsItWritesTheFact(t *testing.T) {
	s := open(t)
	runExtraction(t, s, extracting(
		factOut{Text: "Bob moved to Lisbon", Class: "world"},
	), mnemonic.DocumentInput{Indexing: mnemonic.IndexNone}, "Bob moved to Lisbon.",
		mnemonic.WithEmbedder(namedEmbedder{"old", 3}),
		mnemonic.WithPendingEmbedder(namedEmbedder{"new", 4}))

	// Extraction embeds the fact inside the call that writes it, so the two
	// vectors are there with no work left in the queue.
	if got := count(t, s,
		`SELECT count(*) FROM embeddings WHERE subject_type = 'fact'`); got != 2 {
		t.Errorf("%d vectors on the fact, want one for each format the engine writes", got)
	}
	if got := count(t, s, `SELECT count(*) FROM jobs WHERE type = 'embed'`); got != 0 {
		t.Errorf("%d embedding jobs, want none: the fact was embedded as it was written", got)
	}
}

// a racingEmbedder is a namedEmbedder that runs a write of another process the
// first time it is asked for vectors, while the re-embed holds no transaction.
type racingEmbedder struct {
	namedEmbedder
	once *sync.Once
	race func()
}

func (r racingEmbedder) Embed(ctx context.Context, texts []string) (embedding.Result, error) {
	r.once.Do(r.race)
	return r.namedEmbedder.Embed(ctx, texts)
}

// A record that changes while its vector is computed is not written with a
// vector of the text it held before. An observation that another process wrote
// again in the old format alone keeps no vector of the new format. One that
// another process wrote again with the new format, or gave the new format with
// no change of text, keeps the vector that process wrote.
func TestReembedWritesNoVectorOfTextARecordNoLongerHolds(t *testing.T) {
	old := store.EmbeddingFormat{Model: "old", Dimensions: 3}
	fresh := store.EmbeddingFormat{Model: "new", Dimensions: 4}
	for _, c := range []struct {
		name string
		// rewrite is what another process writes over the observation, and
		// embed is a vector that another process writes to it with no change
		// of its text.
		rewrite *store.ObservationUpdate
		embed   *store.Embedding
		// want is the vector of the new format the observation holds after.
		want []float32
	}{
		{
			name: "written again by a process without the new model",
			rewrite: &store.ObservationUpdate{
				Text: "Bob lives in Porto.", Tokens: 5,
				Embeddings: []store.Embedding{{Format: old, Vector: []float32{9, 9, 9}}},
			},
			want: nil,
		},
		{
			name: "written again by a process with the new model",
			rewrite: &store.ObservationUpdate{
				Text: "Bob lives in Porto.", Tokens: 5,
				Embeddings: []store.Embedding{
					{Format: old, Vector: []float32{9, 9, 9}},
					{Format: fresh, Vector: []float32{7, 7, 7, 7}},
				},
			},
			want: []float32{7, 7, 7, 7},
		},
		{
			name:  "given the new format by another process with the same text",
			embed: &store.Embedding{Format: fresh, Vector: []float32{5, 5, 5, 5}},
			want:  []float32{5, 5, 5, 5},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := open(t)
			facts, pass := consolidated(t, s, "Bob moved to Lisbon")
			var id store.ObservationID
			if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
				var err error
				id, err = tx.CreateObservation(ctx, store.ObservationCreate{
					Scope: pass.Scope, ScopeTag: allTag, Class: store.ClassWorld,
					Topic: "Bob", Text: "Bob lives in Lisbon.", Facts: facts, Tokens: 5,
					Embeddings: []store.Embedding{{Format: old, Vector: []float32{1, 2, 3}}},
				})
				return err
			}); err != nil {
				t.Fatalf("CreateObservation() = %v", err)
			}

			// Every fact and chunk of the fixture takes an embedding as well,
			// so they are given the new format first and the count below is
			// the observation alone.
			fillFormat(t, s, fresh)

			ref := store.RecordRef{Type: store.RecordObservation, ID: int64(id)}
			em := racingEmbedder{
				namedEmbedder: namedEmbedder{"new", 4},
				once:          new(sync.Once),
				race: func() {
					if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
						if c.rewrite != nil {
							rewrite := *c.rewrite
							rewrite.ID = id
							return tx.UpdateObservation(ctx, rewrite)
						}
						return tx.PutEmbeddings(ctx, []store.RecordEmbedding{{Ref: ref, Embedding: *c.embed}})
					}); err != nil {
						t.Errorf("the write of another process = %v", err)
					}
				},
			}
			e, err := mnemonic.New(s, mnemonic.WithoutWork())
			if err != nil {
				t.Fatalf("New() = %v", err)
			}
			t.Cleanup(func() { e.Close(false) })
			prepare(t, e)
			got, err := e.Reembed(t.Context(), em)
			if err != nil {
				t.Fatalf("Reembed() = %v", err)
			}
			if got.Embedded != 0 {
				t.Errorf("Reembed() wrote %d vectors, want none over text the observation no longer holds", got.Embedded)
			}

			var held map[store.RecordRef]store.Embedding
			if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
				var err error
				held, err = tx.Embeddings(ctx, fresh, []store.RecordRef{ref})
				return err
			}); err != nil {
				t.Fatalf("Embeddings() = %v", err)
			}
			if vector := held[ref].Vector; !slices.Equal(vector, c.want) {
				t.Errorf("the observation holds %v in the new format, want %v", vector, c.want)
			}
		})
	}
}

// fillFormat writes a vector in one format for every chunk and fact of the
// store, so that a re-embed of that format reads neither.
func fillFormat(t *testing.T, s *Store, f store.EmbeddingFormat) {
	t.Helper()
	vector := make([]float32, f.Dimensions)
	var write []store.RecordEmbedding
	for _, kind := range []struct {
		of    store.RecordType
		query string
	}{
		{store.RecordChunk, "SELECT id FROM chunks"},
		{store.RecordFact, "SELECT id FROM facts"},
	} {
		for _, id := range numbers(t, s, kind.query) {
			write = append(write, store.RecordEmbedding{
				Ref:       store.RecordRef{Type: kind.of, ID: id},
				Embedding: store.Embedding{Format: f, Vector: vector},
			})
		}
	}
	if len(write) == 0 {
		return
	}
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		return tx.PutEmbeddings(ctx, write)
	}); err != nil {
		t.Fatalf("PutEmbeddings() = %v", err)
	}
}
