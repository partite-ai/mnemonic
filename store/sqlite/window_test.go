package sqlite

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/partite-ai/mnemonic"
	"github.com/partite-ai/mnemonic/store"
)

// turnChunks writes a conversation of turns and returns their chunks, in the
// order they were said.
func turnChunks(t *testing.T, s *Store, speakers []string, texts []string) []store.Chunk {
	t.Helper()
	var documents []store.DocumentID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		for i, text := range texts {
			id, err := tx.PutDocument(ctx, store.DocumentInput{
				Conversation: "chat",
				Sequence:     int64(i + 1),
				Time:         time.Date(2025, 3, 1+i, 0, 0, 0, 0, time.UTC),
				Speaker:      &store.Speaker{Name: speakers[i], Role: store.SpeakerExternal},
			})
			if err != nil {
				return err
			}
			documents = append(documents, id)
			if err := tx.PutChunks(ctx, id, nil, func(yield func(store.ChunkInput) bool) {
				yield(store.ChunkInput{Text: text, Tokens: 10})
			}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("write the conversation: %v", err)
	}
	// The turns were written in the order they were said, so the chunks of
	// each document in turn are the conversation in order.
	var out []store.Chunk
	for _, id := range documents {
		out = append(out, chunksOfDocument(t, s, id)...)
	}
	return out
}

// chunksOfDocument returns the chunks of one document.
func chunksOfDocument(t *testing.T, s *Store, id store.DocumentID) []store.Chunk {
	t.Helper()
	var out []store.Chunk
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		held, err := tx.Chunks(ctx, id, store.ChunkSearch{})
		out = held.Records
		return err
	}); err != nil {
		t.Fatalf("read the chunks of a document: %v", err)
	}
	return out
}

func TestSourceChunksBeforeWalksBackThroughTheConversation(t *testing.T) {
	s := open(t)
	chunks := turnChunks(t, s,
		[]string{"Caroline", "Melanie", "Caroline", "Melanie"},
		[]string{"first", "second", "third", "fourth"})
	if len(chunks) != 4 {
		t.Fatalf("wrote %d chunks, want 4", len(chunks))
	}

	var got []store.SourceChunk
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		got, err = tx.SourceChunksBefore(ctx, chunks[3].ID, 10)
		return err
	}); err != nil {
		t.Fatalf("SourceChunksBefore() = %v", err)
	}

	// Newest first, and the chunk itself is not one of them.
	want := []string{"third", "second", "first"}
	if len(got) != len(want) {
		t.Fatalf("got %d chunks, want %d", len(got), len(want))
	}
	for i, text := range want {
		if got[i].Text != text {
			t.Errorf("chunk %d is %q, want %q", i, got[i].Text, text)
		}
	}
	if got[0].Speaker == nil || got[0].Speaker.Name != "Caroline" {
		t.Errorf("speaker of the nearest chunk = %v, want Caroline", got[0].Speaker)
	}
}

func TestSourceChunksBeforeStopsAtTheLimit(t *testing.T) {
	s := open(t)
	chunks := turnChunks(t, s,
		[]string{"a", "b", "c", "d"},
		[]string{"first", "second", "third", "fourth"})

	var got []store.SourceChunk
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		got, err = tx.SourceChunksBefore(ctx, chunks[3].ID, 2)
		return err
	}); err != nil {
		t.Fatalf("SourceChunksBefore() = %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d chunks, want 2", len(got))
	}
	// The limit takes the nearest, not the oldest.
	if got[0].Text != "third" || got[1].Text != "second" {
		t.Errorf("got %q and %q, want the two nearest", got[0].Text, got[1].Text)
	}
}

func TestSourceChunksBeforeHoldsNothingOfAnotherConversation(t *testing.T) {
	s := open(t)
	chunks := turnChunks(t, s, []string{"a", "b"}, []string{"first", "second"})

	// A document of its own, in no conversation.
	var alone store.ChunkID
	var lone store.DocumentID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		id, err := tx.PutDocument(ctx, store.DocumentInput{Time: time.Now()})
		if err != nil {
			return err
		}
		lone = id
		return tx.PutChunks(ctx, id, nil, func(yield func(store.ChunkInput) bool) {
			yield(store.ChunkInput{Text: "on its own", Tokens: 3})
		})
	}); err != nil {
		t.Fatalf("write the lone document: %v", err)
	}
	if held := chunksOfDocument(t, s, lone); len(held) > 0 {
		alone = held[0].ID
	}

	var got []store.SourceChunk
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		got, err = tx.SourceChunksBefore(ctx, alone, 10)
		return err
	}); err != nil {
		t.Fatalf("SourceChunksBefore() = %v", err)
	}
	if len(got) != 0 {
		t.Errorf("a document in no conversation was preceded by %d chunks, want none", len(got))
	}
	_ = chunks
}

// A document that has no speaker holds null in both speaker columns. Reading
// one back must leave the speaker unset rather than fail the whole window: a
// document of several turns has no one speaker, and every extraction of such
// a conversation reads the chunks before it.
func TestSourceChunksBeforeReadADocumentThatNamesNoSpeaker(t *testing.T) {
	s := open(t)
	var documents []store.DocumentID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		for i, text := range []string{"the first session", "the second session"} {
			id, err := tx.PutDocument(ctx, store.DocumentInput{
				Conversation: "chat",
				Sequence:     int64(i + 1),
				Time:         time.Date(2025, 3, 1+i, 0, 0, 0, 0, time.UTC),
				// No speaker: the document holds a whole session.
			})
			if err != nil {
				return err
			}
			documents = append(documents, id)
			if err := tx.PutChunks(ctx, id, nil, func(yield func(store.ChunkInput) bool) {
				yield(store.ChunkInput{Text: text, Tokens: 10})
			}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("write the sessions: %v", err)
	}

	var chunks []store.Chunk
	for _, id := range documents {
		chunks = append(chunks, chunksOfDocument(t, s, id)...)
	}

	var got []store.SourceChunk
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		got, err = tx.SourceChunksBefore(ctx, chunks[1].ID, 3)
		return err
	}); err != nil {
		t.Fatalf("read the chunks before a chunk: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("%d chunks before the second session, want 1", len(got))
	}
	if got[0].Text != "the first session" {
		t.Errorf("text = %q, want the first session", got[0].Text)
	}
	if got[0].Speaker != nil {
		t.Errorf("speaker = %v, want none", got[0].Speaker)
	}
}

// An application reads what was said around a chunk it holds: the chunks before
// it and the chunks after it, nearest first, across the turns of one
// conversation.
func TestTheChunksAroundAChunkReadBothWays(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)

	for i, text := range []string{
		"where is my order",
		"it shipped on Tuesday",
		"which carrier",
		"the local post",
		"thank you",
	} {
		if _, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{
			Conversation: "one",
			Sequence:     int64(i + 1),
		}, strings.NewReader(text)); err != nil {
			t.Fatalf("Ingest() = %v", err)
		}
	}

	// The middle turn, found by reading the conversation back.
	held, err := e.Recall(t.Context(), "tenant", mnemonic.RecallQuery{Conversation: "one", Budget: 1000})
	if err != nil {
		t.Fatalf("Recall() = %v", err)
	}
	var middle mnemonic.ChunkID
	for _, record := range held.Records {
		if record.Record.Text == "which carrier" {
			middle = mnemonic.ChunkID(record.Record.Ref.ID)
		}
	}
	if middle == 0 {
		t.Fatal("the conversation does not hold the turn to read around")
	}

	before, err := e.ChunksBefore(t.Context(), "tenant", middle, 2)
	if err != nil {
		t.Fatalf("ChunksBefore() = %v", err)
	}
	if got := chunkTexts(before); !slices.Equal(got, []string{"it shipped on Tuesday", "where is my order"}) {
		t.Errorf("the chunks before are %v, want the two before it, nearest first", got)
	}

	after, err := e.ChunksAfter(t.Context(), "tenant", middle, 2)
	if err != nil {
		t.Fatalf("ChunksAfter() = %v", err)
	}
	if got := chunkTexts(after); !slices.Equal(got, []string{"the local post", "thank you"}) {
		t.Errorf("the chunks after are %v, want the two after it, nearest first", got)
	}

	// A limit past the end of the conversation returns what there is.
	if got, err := e.ChunksAfter(t.Context(), "tenant", middle, 10); err != nil || len(got) != 2 {
		t.Errorf("ChunksAfter() past the end = %v, %v, want the two that follow", chunkTexts(got), err)
	}

	// The chunk itself is read by its identity.
	one, err := e.Chunks(t.Context(), "tenant", []mnemonic.ChunkID{middle})
	if err != nil {
		t.Fatalf("Chunks() = %v", err)
	}
	if len(one) != 1 || one[0].Text != "which carrier" {
		t.Errorf("Chunks() = %v, want the chunk named", chunkTexts(one))
	}
}

// chunkTexts returns the text of each chunk.
func chunkTexts(held []mnemonic.Chunk) []string {
	out := make([]string, 0, len(held))
	for _, one := range held {
		out = append(out, one.Text)
	}
	return out
}

// A chunk read names chunks by identity, and the identities are unique across
// every partition. A read in one partition must leave out the chunks of
// another, whether or not that partition exists.
func TestSourceChunksLeaveOutAnotherPartition(t *testing.T) {
	s := open(t)
	chunks := turnChunks(t, s, []string{"a", "b", "c"}, []string{"first", "second", "third"})
	if err := s.Write(t.Context(), "other", func(ctx context.Context, tx store.WriteTx) error {
		id, err := tx.PutDocument(ctx, store.DocumentInput{Conversation: "chat", Sequence: 1, Time: time.Now()})
		if err != nil {
			return err
		}
		return tx.PutChunks(ctx, id, nil, func(yield func(store.ChunkInput) bool) {
			yield(store.ChunkInput{Text: "of the other partition", Tokens: 4})
		})
	}); err != nil {
		t.Fatalf("write the other partition: %v", err)
	}

	for _, p := range []store.Partition{"other", "missing"} {
		if err := s.Read(t.Context(), p, func(ctx context.Context, tx store.ReadTx) error {
			named, err := tx.SourceChunks(ctx, []store.ChunkID{chunks[0].ID, chunks[1].ID})
			if err != nil {
				return err
			}
			if len(named) != 0 {
				t.Errorf("SourceChunks() in %q returned %d chunks of tenant, want none", p, len(named))
			}
			before, err := tx.SourceChunksBefore(ctx, chunks[2].ID, 10)
			if err != nil {
				return err
			}
			if len(before) != 0 {
				t.Errorf("SourceChunksBefore() in %q returned %d chunks of tenant, want none", p, len(before))
			}
			after, err := tx.SourceChunksAfter(ctx, chunks[0].ID, 10)
			if err != nil {
				return err
			}
			if len(after) != 0 {
				t.Errorf("SourceChunksAfter() in %q returned %d chunks of tenant, want none", p, len(after))
			}
			return nil
		}); err != nil {
			t.Fatalf("read in %q: %v", p, err)
		}
	}
}
