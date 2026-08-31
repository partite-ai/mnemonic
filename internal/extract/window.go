package extract

import (
	"context"
	"fmt"
	"strconv"

	"github.com/partite-ai/mnemonic/internal/tokens"
	"github.com/partite-ai/mnemonic/store"
)

// read returns the chunks that come before a batch, newest first.
//
// It returns nothing for a window of one chunk, and for a batch with nothing
// before it. Either way the batch is read on its own.
//
// The window is the overlap between one batch and the batch before it. A claim
// that runs across the head of a batch is whole in this call, because the text
// it needs is here, and the call over the batch before this one read the same
// text as its own source.
func (w Window) read(ctx context.Context, e *Engine, p store.Partition, first store.ChunkID) ([]store.SourceChunk, error) {
	if w.before() < 1 {
		return nil, nil
	}
	var before []store.SourceChunk
	err := e.cfg.Store.Read(ctx, p, func(ctx context.Context, tx store.ReadTx) error {
		var err error
		before, err = tx.SourceChunksBefore(ctx, first, w.before())
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("read the chunks before a chunk: %w", err)
	}
	return w.fit(before), nil
}

// fit returns the chunks that the budget holds, newest first as they arrived.
//
// A chunk that does not fit stops the walk: taking a later, shorter one would
// put a gap in the middle of a conversation and read as though nothing was said
// there.
func (w Window) fit(before []store.SourceChunk) []store.SourceChunk {
	if w.Tokens <= 0 {
		return before
	}
	spent := 0
	for i, chunk := range before {
		cost := chunk.Tokens
		if cost == 0 {
			cost = tokens.Estimate(chunk.Text)
		}
		if spent+cost > w.Tokens {
			return before[:i]
		}
		spent += cost
	}
	return before
}

// chunkKey names one chunk of a call.
func chunkKey(at int) string { return "c" + strconv.Itoa(at+1) }
