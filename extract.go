package mnemonic

import (
	"context"
	"log/slog"
	"time"

	"github.com/partite-ai/mnemonic/internal/extract"
	"github.com/partite-ai/mnemonic/internal/jobs"
	"github.com/partite-ai/mnemonic/provider"
	"github.com/partite-ai/mnemonic/store"
)

// extractWork reads the batch of chunks that a job names and stores the facts
// they hold.
func (e *Engine) extractWork(ctx context.Context, w WorkItem, scopes []store.Scope) error {
	// A process with no model provider steps aside before it reads the job, so
	// another process runs the work and no attempt counts against it here.
	if e.models == nil {
		return w.failed(ctx, WorkFailure{Unready: true, Err: extract.ErrNoModel})
	}
	batch, err := jobs.DecodeExtract(w.job.Payload)
	if err != nil {
		return w.failed(ctx, WorkFailure{Err: err})
	}
	fenced := w.claim.FencedStore()
	written, err := e.extraction.WithStore(fenced).Batch(ctx, w.job.Partition, scopes, extract.Batch{
		Chunks: batch.Chunks,
		Scopes: batch.Scopes,
	})
	return e.finishExtraction(ctx, w, fenced, written, err, func(ctx context.Context, tx store.WriteTx) error {
		return tx.RemovePending(ctx, batch.Chunks, batch.Scopes)
	})
}

// mergeWork reads the facts of the boundary that a job names and marks the ones
// that another fact of that boundary replaces.
func (e *Engine) mergeWork(ctx context.Context, w WorkItem, scopes []store.Scope) error {
	if e.models == nil {
		return w.failed(ctx, WorkFailure{Unready: true, Err: extract.ErrNoModel})
	}
	payload, err := jobs.DecodeMergeFacts(w.job.Payload)
	if err != nil {
		return w.failed(ctx, WorkFailure{Err: err})
	}
	conflicts := make([]store.ExtractionConflict, len(payload.Conflicts))
	for i, c := range payload.Conflicts {
		conflicts[i] = store.ExtractionConflict{Fact: c.Fact, Chunk: c.Chunk}
	}
	fenced := w.claim.FencedStore()
	written, err := e.extraction.WithStore(fenced).MergeFacts(ctx, w.job.Partition, scopes, extract.Boundary{
		Scope:     payload.Scope,
		Conflicts: conflicts,
	})
	return e.finishExtraction(ctx, w, fenced, written, err, func(ctx context.Context, tx store.WriteTx) error {
		return tx.RemoveConflicts(ctx, conflicts)
	})
}

// finishExtraction commits what one piece of extraction work produced, or
// decides what becomes of its job when the work stopped.
//
// A result commits in the transaction that takes the job out of the queue. The
// job names the rows it covers rather than reading them from the set, so a
// result written apart from that would be written again when the job ran again.
//
// A refusal stands however many times the work runs, so the rows of the work
// leave their set before the job fails, in release. Without that the planner
// would write the same work again on every sweep. The job still names those
// rows, so an application that puts it back in the queue runs the work again.
//
// Every commit here writes through the store the claimant fences, the run
// record included, so work that a newer claimant has taken over writes nothing
// behind it.
func (e *Engine) finishExtraction(ctx context.Context, w WorkItem, fenced store.Store, written extract.Written, err error, release func(context.Context, store.WriteTx) error) error {
	if err != nil {
		if provider.Refused(err) {
			if dropped := fenced.Write(ctx, w.job.Partition, release); dropped != nil {
				recordExtraction(ctx, fenced, w.job.Partition, written.Run, dropped)
				return w.failed(ctx, WorkFailure{Err: dropped})
			}
		}
		recordExtraction(ctx, fenced, w.job.Partition, written.Run, err)
		return w.failed(ctx, WorkFailure{Err: err})
	}
	err = w.claim.Done(ctx, w.job, written.Write)
	recordExtraction(ctx, fenced, w.job.Partition, written.Run, err)
	return err
}

// recordExtraction writes what one piece of extraction work did. Work that
// did not start has no run, and writes none.
//
// A record that cannot be written fails no work: the facts are written, and
// the numbers are what an application reads afterwards. The context of work
// that was cancelled is no longer good for a write, so the record of it is
// written under a context that is not.
func recordExtraction(ctx context.Context, s store.Store, p store.Partition, run *store.ExtractionRun, failed error) {
	if run == nil {
		return
	}
	run.Finished = time.Now()
	if failed != nil {
		run.Error = failed.Error()
	}
	write := ctx
	if ctx.Err() != nil {
		write = context.WithoutCancel(ctx)
	}
	if err := s.Write(write, p, func(ctx context.Context, tx store.WriteTx) error {
		return tx.RecordExtraction(ctx, *run)
	}); err != nil {
		slog.Default().WarnContext(ctx, "mnemonic could not record what extraction work did",
			slog.String("partition", string(p)), slog.Any("error", err))
	}
}
