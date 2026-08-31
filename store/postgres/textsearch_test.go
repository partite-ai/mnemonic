package postgres

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/partite-ai/mnemonic/store"
)

// indexedChunk writes a document of one chunk that asked to be indexed, and
// returns the chunk and its document.
func indexedChunk(t *testing.T, s *Store, text string, at time.Time, vector []float32, tags ...store.Tag) (store.ChunkID, store.DocumentID) {
	t.Helper()
	var document store.DocumentID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		if err := tx.EnsurePartition(ctx); err != nil {
			return err
		}
		var err error
		document, err = tx.PutDocument(ctx, store.DocumentInput{Time: at, Tags: tags})
		if err != nil {
			return err
		}
		return tx.PutChunks(ctx, document, nil, func(yield func(store.ChunkInput) bool) {
			yield(store.ChunkInput{Text: text, Tokens: 8, Indexed: true})
		})
	}); err != nil {
		t.Fatalf("write the chunk: %v", err)
	}
	held := chunksOfDocument(t, s, document)
	if len(held) != 1 {
		t.Fatalf("the document holds %d chunks, want 1", len(held))
	}
	if vector != nil {
		if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
			return tx.PutEmbeddings(ctx, []store.RecordEmbedding{{
				Ref:       store.RecordRef{Type: store.RecordChunk, ID: int64(held[0].ID)},
				Embedding: store.Embedding{Format: searchFormat, Vector: vector},
			}})
		}); err != nil {
			t.Fatalf("PutEmbeddings() = %v", err)
		}
	}
	return held[0].ID, document
}

// Every kind competes in one order over words. A chunk that holds the word
// many times in a short text ranks above facts that hold it once among many
// other words, where an order that put chunks behind the claims would put it
// last.
func TestTheSearchOverWordsRanksAChunkAmongTheFacts(t *testing.T) {
	s := open(t)
	chunk, pass := factPartition(t, s)
	factsWith(t, s, chunk, pass.Scope,
		fact("Bob mentioned Kyoto once while he talked about work, the weather, trains and dinner", near),
		fact("Dana said Kyoto in passing between her notes on budgets, hiring, travel and lunch", near))
	strong, _ := indexedChunk(t, s, "Kyoto Kyoto Kyoto", time.Now(), nil)

	got := search(t, s, func(ctx context.Context, tx store.ReadTx) ([]store.RecordRef, error) {
		return tx.SearchText(ctx, store.RecallFilter{
			Types: []store.RecordType{store.RecordChunk, store.RecordFact},
		}, "Kyoto", nil, 10)
	})
	if len(got) != 3 {
		t.Fatalf("the search found %v, want the chunk and both facts", got)
	}
	if want := (store.RecordRef{Type: store.RecordChunk, ID: int64(strong)}); got[0] != want {
		t.Errorf("the search put %v first, want the chunk that holds the word most %v", got[0], want)
	}
}

// A short fact that holds a word ranks above a long chunk that holds it once,
// because the chunk says more beside it.
func TestTheSearchOverWordsRanksAShortFactAboveALongChunk(t *testing.T) {
	s := open(t)
	chunk, pass := factPartition(t, s)
	indexedChunk(t, s, "Kyoto came up once in a long turn about the office move, the new hires, "+
		"the budget for next year, the trip to the conference and the plans for the holidays", time.Now(), nil)
	ids := factsWith(t, s, chunk, pass.Scope, fact("Bob moved to Kyoto", near))

	got := search(t, s, func(ctx context.Context, tx store.ReadTx) ([]store.RecordRef, error) {
		return tx.SearchText(ctx, store.RecallFilter{
			Types: []store.RecordType{store.RecordChunk, store.RecordFact},
		}, "Kyoto", nil, 10)
	})
	if len(got) != 2 || got[0] != (store.RecordRef{Type: store.RecordFact, ID: int64(ids[0])}) {
		t.Errorf("the search found %v, want the short fact first", got)
	}
}

// Every kind competes in one order by distance. A chunk nearer the query than
// the facts ranks above them.
func TestTheSearchByMeaningRanksAChunkAmongTheFacts(t *testing.T) {
	s := open(t)
	chunk, pass := factPartition(t, s)
	factsWith(t, s, chunk, pass.Scope, fact("a fact", far), fact("another fact", far))
	nearest, _ := indexedChunk(t, s, "a chunk", time.Now(), near)

	got := search(t, s, func(ctx context.Context, tx store.ReadTx) ([]store.RecordRef, error) {
		return nearestRefs(ctx, tx, store.RecallFilter{
			Types: []store.RecordType{store.RecordChunk, store.RecordFact},
		}, store.Embedding{Format: searchFormat, Vector: near}, 10)
	})
	if len(got) != 3 || got[0] != (store.RecordRef{Type: store.RecordChunk, ID: int64(nearest)}) {
		t.Errorf("the search found %v, want the nearest chunk first", got)
	}
}

// The tags and the time window of a chunk are read from its document inside the
// search, so the chunk they allow comes back however many chunks that hold the
// word better they leave out.
func TestTheSearchOverWordsNarrowsChunksBeforeItsLimit(t *testing.T) {
	s := open(t)
	old := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	for range 5 {
		indexedChunk(t, s, "Kyoto Kyoto", old, nil)
	}
	tagged, _ := indexedChunk(t, s, "a turn that says Kyoto once among other words",
		time.Date(2024, 6, 1, 0, 0, 0, 0, time.UTC), nil, store.Tag{Key: "project", Value: "x"})
	chunks := []store.RecordType{store.RecordChunk}
	want := []store.RecordRef{{Type: store.RecordChunk, ID: int64(tagged)}}

	for name, f := range map[string]store.RecallFilter{
		"tags":        {Types: chunks, Tags: []store.Tag{{Key: "project", Value: "x"}}},
		"time window": {Types: chunks, TimeWindow: store.TimeWindow{From: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)}},
	} {
		got := search(t, s, func(ctx context.Context, tx store.ReadTx) ([]store.RecordRef, error) {
			return tx.SearchText(ctx, f, "Kyoto", nil, 2)
		})
		if !slices.Equal(got, want) {
			t.Errorf("%s: the search found %v, want %v", name, got, want)
		}
	}
}

// A conversation narrows the chunks of a search over words and no other kind,
// so a recall of one conversation still reads the facts.
func TestAConversationNarrowsTheChunksOfASearchOverWords(t *testing.T) {
	s := open(t)
	chunk, pass := factPartition(t, s)
	ids := factsWith(t, s, chunk, pass.Scope, fact("Bob moved to Kyoto", near))
	var inside store.ChunkID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		for _, c := range []store.ConversationID{"chat", "other"} {
			document, err := tx.PutDocument(ctx, store.DocumentInput{Time: time.Now(), Conversation: c})
			if err != nil {
				return err
			}
			if err := tx.PutChunks(ctx, document, nil, func(yield func(store.ChunkInput) bool) {
				yield(store.ChunkInput{Text: "Kyoto again", Tokens: 3, Indexed: true})
			}); err != nil {
				return err
			}
			if c == "chat" {
				held, err := tx.Chunks(ctx, document, store.ChunkSearch{})
				if err != nil {
					return err
				}
				inside = held.Records[0].ID
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("write the chunks: %v", err)
	}

	got := search(t, s, func(ctx context.Context, tx store.ReadTx) ([]store.RecordRef, error) {
		return tx.SearchText(ctx, store.RecallFilter{
			Types:        []store.RecordType{store.RecordChunk, store.RecordFact},
			Conversation: "chat",
		}, "Kyoto", nil, 10)
	})
	want := []store.RecordRef{
		{Type: store.RecordFact, ID: int64(ids[0])},
		{Type: store.RecordChunk, ID: int64(inside)},
	}
	slices.SortFunc(got, func(a, b store.RecordRef) int { return strings.Compare(string(a.Type), string(b.Type)) })
	slices.SortFunc(want, func(a, b store.RecordRef) int { return strings.Compare(string(a.Type), string(b.Type)) })
	if !slices.Equal(got, want) {
		t.Errorf("the search of one conversation found %v, want the fact and the chunk of that conversation %v", got, want)
	}
}

// The index holds tokens and no text, so an observation written again is
// found by its new words and not by the ones it held, and a document removed
// takes the entries of its chunks with it.
func TestTheIndexFollowsTheRecordsItHolds(t *testing.T) {
	s := open(t)
	facts, pass := consolidated(t, s, "Bob moved to Lisbon", "Bob rents a flat")
	var id store.ObservationID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		var err error
		id, err = tx.CreateObservation(ctx, store.ObservationCreate{
			Scope: pass.Scope, ScopeTag: globalTag, Class: store.ClassWorld,
			Topic: "Bob", Text: "Bob lives in Lisbon.", Facts: facts, Tokens: 8,
		})
		if err != nil {
			return err
		}
		return tx.UpdateObservation(ctx, store.ObservationUpdate{
			ID: id, Text: "Bob lives in Porto.", Tokens: 8,
		})
	}); err != nil {
		t.Fatalf("write the observation: %v", err)
	}
	observations := store.RecallFilter{Types: []store.RecordType{store.RecordObservation}}
	for word, want := range map[string]int{"Porto": 1, "Lisbon": 0} {
		got := search(t, s, func(ctx context.Context, tx store.ReadTx) ([]store.RecordRef, error) {
			return tx.SearchText(ctx, observations, word, nil, 10)
		})
		if len(got) != want {
			t.Errorf("a search for %s found %v, want %d observations", word, got, want)
		}
	}

	_, document := indexedChunk(t, s, "Kyoto", time.Now(), nil)
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		return tx.DeleteDocument(ctx, document)
	}); err != nil {
		t.Fatalf("DeleteDocument() = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM memory_search
		WHERE (setweight(to_tsvector('mnemonic', body), 'A') || setweight(to_tsvector('mnemonic', links), 'B')) @@ to_tsquery('simple', '''kyoto'':A')`); got != 0 {
		t.Errorf("the index holds %d entries of a removed chunk, want none", got)
	}
}

// The count of the records the index holds follows every write and removal: a
// chunk, a fact and an observation written, an observation written again, a
// fact removed, a document removed, and a partition removed.
func TestTheCountOfIndexRecordsFollowsTheRecords(t *testing.T) {
	s := open(t)
	check := func(step string) {
		t.Helper()
		held := count(t, s, `SELECT count(*) FROM memory_search`)
		if rows := count(t, s, `SELECT count(*) FROM memory_search`); held != rows {
			t.Errorf("%s: the count holds %d records, want the %d rows the index holds", step, held, rows)
		}
	}

	_, document := indexedChunk(t, s, "Kyoto", time.Now(), nil)
	facts, pass := consolidated(t, s, "Bob moved to Lisbon", "Bob rents a flat")
	var id store.ObservationID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		var err error
		id, err = tx.CreateObservation(ctx, store.ObservationCreate{
			Scope: pass.Scope, ScopeTag: globalTag, Class: store.ClassWorld,
			Topic: "Bob", Text: "Bob lives in Lisbon.", Facts: facts, Tokens: 8,
		})
		return err
	}); err != nil {
		t.Fatalf("CreateObservation() = %v", err)
	}
	check("written")
	if got := count(t, s, `SELECT count(*) FROM memory_search`); got < 4 {
		t.Fatalf("the count holds %d records, want the chunk, the facts and the observation", got)
	}

	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		return tx.UpdateObservation(ctx, store.ObservationUpdate{ID: id, Text: "Bob lives in Porto.", Tokens: 8})
	}); err != nil {
		t.Fatalf("UpdateObservation() = %v", err)
	}
	check("an observation written again")

	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		return tx.DeleteFacts(ctx, facts[:1])
	}); err != nil {
		t.Fatalf("DeleteFacts() = %v", err)
	}
	check("a fact removed")

	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		return tx.DeleteDocument(ctx, document)
	}); err != nil {
		t.Fatalf("DeleteDocument() = %v", err)
	}
	check("a document removed")

	if err := s.WriteSystem(t.Context(), func(ctx context.Context, tx store.SystemWriteTx) error {
		return tx.DeletePartition(ctx, "tenant")
	}); err != nil {
		t.Fatalf("DeletePartition() = %v", err)
	}
	check("a partition removed")
	if got := count(t, s, `SELECT count(*) FROM memory_search`); got != 0 {
		t.Errorf("the count holds %d records once the partition is gone, want none", got)
	}
}
