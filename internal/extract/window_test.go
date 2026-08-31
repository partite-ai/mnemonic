package extract

import (
	"testing"
	"time"

	"github.com/partite-ai/mnemonic/internal/extract/modelmessages"
	"github.com/partite-ai/mnemonic/store"
)

func TestACallNamesEveryChunkItReads(t *testing.T) {
	at := time.Date(2023, 6, 10, 9, 2, 0, 0, time.UTC)
	// The store returns the turns before a batch newest first.
	before := []store.SourceChunk{{
		Chunk:   store.Chunk{Text: "The black and white design is lovely. Did you make it?", Time: at.Add(-1 * time.Minute)},
		Speaker: &store.Speaker{Name: "Caroline", Role: store.SpeakerExternal},
	}, {
		Chunk:   store.Chunk{Text: "Look at this bowl!", Time: at.Add(-2 * time.Minute)},
		Speaker: &store.Speaker{Name: "Melanie", Role: store.SpeakerExternal},
	}}
	batch := []store.SourceChunk{{
		Chunk:   store.Chunk{Text: "Yeah, I made it in my class.", Time: at},
		Speaker: &store.Speaker{Name: "Melanie", Role: store.SpeakerExternal},
	}, {
		Chunk:   store.Chunk{Text: "It took three weeks.", Time: at.Add(time.Minute)},
		Speaker: &store.Speaker{Name: "Melanie", Role: store.SpeakerExternal},
	}}
	background, source := batchChunks(before, batch)

	// Oldest first, and the chunks of the batch after them.
	if len(background) != 2 {
		t.Fatalf("the call holds %d chunks of background, want 2", len(background))
	}
	if background[0].ID != "c1" || background[0].Text != "Look at this bowl!" {
		t.Errorf("the first chunk is %+v, want the oldest turn as c1", background[0])
	}
	if background[1].ID != "c2" || background[1].Speaker.Name != "Caroline" {
		t.Errorf("the second chunk is %+v, want Caroline as c2", background[1])
	}
	if len(source) != 2 {
		t.Fatalf("the call reads %d chunks, want the two of the batch", len(source))
	}
	if source[0].ID != "c3" || source[0].Text != "Yeah, I made it in my class." {
		t.Errorf("the first chunk of the batch is %+v, want c3", source[0])
	}
	if source[1].ID != "c4" || !source[1].Observed.Equal(at.Add(time.Minute)) {
		t.Errorf("the second chunk of the batch is %+v, want c4 at its own time", source[1])
	}
	if !background[0].Observed.Equal(at.Add(-2 * time.Minute)) {
		t.Errorf("a background chunk carries %v, want the time of its own turn", background[0].Observed)
	}
}

func TestABatchWithNothingBeforeItIsReadOnItsOwn(t *testing.T) {
	background, source := batchChunks(nil, []store.SourceChunk{{
		Chunk:   store.Chunk{Text: "I turned off the retry loop."},
		Speaker: &store.Speaker{Name: "Ada", Role: store.SpeakerAgent},
	}})
	if len(background) != 0 {
		t.Errorf("the call holds %d chunks of background, want none", len(background))
	}
	if source[0].ID != "c1" || source[0].Speaker.Role != modelmessages.RoleAgent {
		t.Errorf("the chunk being read is %+v, want c1 produced by the agent", source[0])
	}
}

func TestAWindowHoldsTheTurnsTheBudgetAllows(t *testing.T) {
	before := []store.SourceChunk{
		{Chunk: store.Chunk{Text: "nearest", Tokens: 10}},
		{Chunk: store.Chunk{Text: "middle", Tokens: 10}},
		{Chunk: store.Chunk{Text: "oldest", Tokens: 10}},
	}
	// The nearest turns are the ones kept.
	got := Window{Size: 4, Tokens: 25}.fit(before)
	if len(got) != 2 || got[0].Text != "nearest" || got[1].Text != "middle" {
		t.Errorf("the window holds %v, want the two nearest turns", got)
	}
	if got := (Window{Size: 4}).fit(before); len(got) != 3 {
		t.Errorf("a window with no budget holds %d turns, want all 3", len(got))
	}
}

func TestAWindowOfOneTurnReadsNothingBeforeIt(t *testing.T) {
	if got := (Window{Size: 1}).before(); got != 0 {
		t.Errorf("a window of one turn reads %d turns before it, want none", got)
	}
	if got := (Window{Size: 3}).before(); got != 2 {
		t.Errorf("a window of three turns reads %d before it, want 2", got)
	}
}
