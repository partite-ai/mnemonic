package mnemonic

import (
	"context"
	"fmt"

	"github.com/partite-ai/mnemonic/store"
)

// Default sizes for the batch that one extraction call reads.
const (
	// DefaultExtractionBatchChunks is how many chunks one call reads at most.
	DefaultExtractionBatchChunks = 100

	// DefaultExtractionBatchTokens is what the text of one call comes to at
	// most. A batch that reaches either of the two is packed.
	//
	// A call that reads more content writes fewer facts of it: what a model
	// takes from a batch does not grow with the batch, so the claims of the
	// later chunks are the ones it leaves out. This is therefore a setting
	// about what extraction finds and not only about what a call costs.
	DefaultExtractionBatchTokens = 1000
)

// An ExtractionBatch is the run of chunks that one extraction call reads.
//
// Extraction reads a batch rather than one chunk, because the chunks before a
// chunk are the background it needs and a call that reads them one at a time
// pays for that text again for every chunk. A batch pays for it one time, at
// the head of the batch alone.
type ExtractionBatch struct {
	// Chunks is how many chunks one call reads at most, and Tokens what their
	// text comes to at most. A batch is packed when it reaches either.
	Chunks int
	Tokens int
}

// DefaultExtractionBatchSize returns the batch that an engine reads when the
// application sets none.
func DefaultExtractionBatchSize() ExtractionBatch {
	return ExtractionBatch{
		Chunks: DefaultExtractionBatchChunks,
		Tokens: DefaultExtractionBatchTokens,
	}
}

// PlanExtract matches the documents of a partition that no planning run has
// read against the scopes given, packs the chunks that wait into batches, and
// writes the work that reads each one. It turns the conflicts that are ready
// into merge work as well.
//
// Pass every scope of the partition. A document is matched once and then
// marked, so a call that omits a scope shuts those documents out of it, and
// only [Engine.Backfill] can reach them afterwards.
//
// So backfill a new scope before its first run here; [Engine.Backfill] explains
// why.
//
// An engine plans nothing by itself, so the application calls this: an ingest
// leaves its chunks waiting, this packs them, and the work it writes is taken
// with [Engine.TakeWork]. `ingest.md` describes the batching.
//
// One call packs everything that waits.
func (e *Engine) PlanExtract(ctx context.Context, p Partition, scopes []Scope) error {
	return e.planExtraction(ctx, p, scopes)
}

// PlanConsolidate queues a pass over every group of a partition that holds a
// fact no pass has read, or an observation that lost a fact, among the scopes
// given.
//
// A removal marks the observations that held what it removed and queues no
// work, so this is what rewrites those observations. An engine plans nothing by
// itself, so the application calls this.
//
// It queues one pass for each group with work to do, and skips a group that
// already has a pass queued. The passes are taken with [Engine.TakeWork].
func (e *Engine) PlanConsolidate(ctx context.Context, p Partition, scopes []Scope) error {
	_, err := e.queuePasses(ctx, p, scopes)
	return err
}

// planExtraction packs the pending set into batches and the conflicts that are
// ready into merge calls.
//
// The store packs both in its own queries, and one run packs the whole of
// both sets.
func (e *Engine) planExtraction(ctx context.Context, p Partition, scopes []Scope) error {
	held, err := storeScopes(scopes)
	if err != nil {
		return err
	}
	err = e.store.Write(ctx, store.Partition(p), func(ctx context.Context, tx store.WriteTx) error {
		_, err := tx.PlanExtraction(ctx, store.ExtractionPlan{
			Chunks: e.extractBatch.Chunks,
			Tokens: e.extractBatch.Tokens,
		}, held)
		if err != nil {
			return fmt.Errorf("pack the chunks that wait for extraction: %w", err)
		}
		if _, err := tx.PlanMerges(ctx, held); err != nil {
			return fmt.Errorf("pack the conflicts that are ready to decide: %w", err)
		}
		return nil
	})
	return translate(err)
}
