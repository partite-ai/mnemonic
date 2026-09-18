package mnemonic

import (
	"context"

	"github.com/partite-ai/mnemonic/store"
)

// Backfill queues the extraction of the content that a partition held before a
// scope, for that scope.
//
// A scope added to a partition that already holds content has processed none
// of it. The chunks carry the tags, and this is what reads them: it puts each
// chunk that the scope selects in the pending set, and records that the scope
// is backfilled, in one commit. Mnemonic starts no backfill of its own, because
// a partition can hold a large amount of content and each chunk is a model
// call.
//
// It returns once the work is queued. The work runs on the worker pool as the
// extraction of an ingest does. An application stops it by turning the scope
// off, which keeps the work in the pending set until the scope is on again, or
// removes it with [Engine.ClearScope].
//
// What it reads is fixed when the scope is written and when a clear returns it
// to the start: the documents the partition held at that moment. A document
// that arrived after it is content the scope already covers, because ingest
// puts a chunk in the pending set for every scope that its document's tags
// select. So a backfill reads each document one time however long after the
// scope it runs.
//
// From is the document identity to start above, and zero starts at the
// beginning. An application that wants only recent content and not a long
// history names the document to start from. A scope that is backfilled is left
// alone: the call queues nothing, whatever from names. What the scope produced
// holds what its instructions said at the time, and [Engine.ReprocessScope] is
// what writes it again.
//
// It returns [ErrNotFound] when the partition holds no such scope, and
// [ErrScopeDisabled] when the extraction of the scope is not enabled, because
// nothing would read the work it queued.
func (e *Engine) Backfill(ctx context.Context, p Partition, id ScopeID, from DocumentID) error {
	err := e.store.Write(ctx, store.Partition(p), func(ctx context.Context, tx store.WriteTx) error {
		held, err := tx.Scope(ctx, store.ScopeID(id))
		if err != nil {
			return err
		}
		if !held.ExtractionEnabled {
			return ErrScopeDisabled
		}
		return tx.BackfillScope(ctx, store.ScopeID(id), store.DocumentID(from))
	})
	return translate(err)
}

// ReprocessScope clears a scope and then backfills it.
//
// It is what an application calls after it changes the instructions of a
// scope. A change does nothing on its own: the facts and the observations that
// the scope produced hold what the instructions said before it, and this is
// what writes them again from the content.
//
// The clear removes every fact and observation of the scope and returns its
// backfill to the start. The backfill then queues the partition from the
// beginning, so it costs a model call for each chunk the scope selects. It
// returns once that work is queued.
//
// It returns [ErrNotFound] when the partition holds no such scope, and
// [ErrScopeDisabled], with nothing cleared, when the extraction of the scope is
// not enabled: a backfill queues extraction, and the clear would then remove
// records that nothing writes again.
func (e *Engine) ReprocessScope(ctx context.Context, p Partition, id ScopeID) error {
	held, err := e.Scope(ctx, p, id)
	if err != nil {
		return err
	}
	if !held.ExtractionEnabled {
		return ErrScopeDisabled
	}
	if err := e.ClearScope(ctx, p, id); err != nil {
		return err
	}
	return e.Backfill(ctx, p, id, 0)
}
