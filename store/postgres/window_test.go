package postgres

import (
	"context"
	"testing"
	"time"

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
