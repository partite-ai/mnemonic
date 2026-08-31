package consolidate

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/partite-ai/mnemonic/provider"
	"github.com/partite-ai/mnemonic/store"
	"github.com/partite-ai/mnemonic/trace"
)

// A batchAnswer is what one call over one batch asked for, and the records it was
// read against.
//
// A batch of a wave writes nothing of its own. The batches of a wave run at one
// time and two of them can ask to change one observation, so the answers of all
// of them are reconciled before any of them is written.
type batchAnswer struct {
	batch   *batch
	actions consolidationActionSet
	failed  []store.FactID
}

// sendWaveConsolidateRequests makes the call of every batch of one wave, together, and returns
// what the answers asked for. Nothing is written here: the answers of a wave
// are reconciled when every batch of it has answered.
func (e *Engine) sendWaveConsolidateRequests(ctx context.Context, p store.Partition, g claimGroup, wave []*batch) (Result, []batchAnswer, error) {
	ctx, done := trace.Start(ctx, "wave")
	defer done()
	trace.Add(ctx, "batches", len(wave))

	at := time.Now()
	var mu sync.Mutex
	var out Result
	var answers []batchAnswer
	var failed error
	var running sync.WaitGroup

	for _, b := range wave {
		running.Add(1)
		go func(b *batch) {
			defer running.Done()
			got, read, err := e.sendBatchConsolidateRequest(ctx, p, g, b)
			mu.Lock()
			defer mu.Unlock()
			out.add(got)
			answers = append(answers, read...)
			if err != nil {
				failed = errors.Join(failed, err)
			}
		}(b)
	}
	running.Wait()
	out.WaveTime = time.Since(at)
	return out, answers, failed
}

// sendBatchConsolidateRequest sends the request of one assembled batch to the
// model and returns the consolidation actions the answer asked for.
//
// It writes nothing, except where a model or its provider refuses the content.
// The batches of one wave run at one time and two of them can ask to change one
// observation, so what a wave writes is decided when every batch of it has
// answered.
//
// A technical failure leaves every fact of the batch pending, and the next pass
// reads them again. A refusal cannot clear however many times the batch runs,
// so the facts of the batch leave the pending set with the reason recorded on
// each one, and the rest of the wave carries on. The batch is not taken apart
// to find the fact that was refused: a call reads the observations a fact
// belongs to and the facts under them, so the content a half is built from is
// not the content of the half, and a refusal of that material stands however
// the batch is divided.
//
// [Engine.RetryRefusedFacts] returns refused facts to the pending set, which is
// what an application calls once the reason for the refusal is gone.
func (e *Engine) sendBatchConsolidateRequest(ctx context.Context, p store.Partition, g claimGroup, b *batch) (Result, []batchAnswer, error) {
	ctx, done := trace.Start(ctx, "batch")
	defer done()
	trace.Add(ctx, "facts", len(b.facts))
	trace.Add(ctx, "observations", len(b.req.Observations))
	trace.Add(ctx, "tokens", b.tokens)

	out := Result{Batches: 1, Tokens: b.tokens}
	if b.oversized {
		out.Oversized = 1
	}
	if err := ctx.Err(); err != nil {
		return out, nil, err
	}

	trace.Addf(ctx, "request", func() any { return traceRequest(g, b) })
	res, err := e.askConsolidation(ctx, b.req)
	out.Calls++
	out.Input, out.Cached, out.Output = res.Usage.Input, res.Usage.Cached, res.Usage.Output
	trace.Addf(ctx, "response", func() any { return res })
	if err != nil {
		if !provider.Refused(err) {
			return out, nil, fmt.Errorf("consolidate a batch: %w", err)
		}
		var refused Result
		if err := e.refuseFacts(ctx, p, b.facts, err.Error(), &refused); err != nil {
			return out, nil, err
		}
		out.add(refused)
		return out, nil, nil
	}

	actions, failed := b.keys.readConsolidationActions(ctx, b.opening, res)
	trace.Add(ctx, "actions", len(actions))
	return out, []batchAnswer{{batch: b, actions: actions, failed: failed}}, nil
}

// refuseFacts takes facts out of the pending set with the reason a model or its
// provider refused them. A refused fact is still a fact: recall returns it and
// its links are unchanged, and the application can return it to the pending
// set.
func (e *Engine) refuseFacts(ctx context.Context, p store.Partition, facts []store.Fact, reason string, out *Result) error {
	err := e.store.Write(ctx, p, func(ctx context.Context, tx store.WriteTx) error {
		for _, f := range facts {
			if err := tx.RefuseFactConsolidation(ctx, f.ID, reason); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("record the facts that were refused: %w", err)
	}
	out.Facts += len(facts)
	out.Refused += len(facts)
	return nil
}
