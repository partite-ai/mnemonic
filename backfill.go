package mnemonic

import (
	"context"
	"time"

	"github.com/partite-ai/mnemonic/store"
)

// Backfill queues the extraction of the content that a partition held before a
// scope was declared.
//
// A planning run reads each document once and marks it, so a scope declared
// after a document arrived never sees it. This picks those up: every chunk of
// every document the scope selects, among those a planning run has already
// read. Documents said before from are skipped, and a zero from takes them
// all.
//
// An application calls it when it declares a scope, and after it clears one. It
// queues the work and returns; [Engine.TakeWork] hands that work out.
//
// Call it before passing the scope to [Engine.PlanExtract]. A backfill does not
// record how far it got, so it covers every document a planning run has already
// read. If a planning run saw the scope first it would have covered some of
// those documents, and the backfill would read them again and write their facts
// twice. Backfilling first keeps the two sets apart: the backfill takes what
// came before the scope, and later planning runs take the rest.
//
// Rows that are already queued are left alone, so calling it twice queues
// nothing extra while the first is still waiting. A backfill of an empty
// partition queues nothing.
func (e *Engine) Backfill(ctx context.Context, p Partition, s Scope, from time.Time) error {
	held := s.toStore()
	if err := held.Check(); err != nil {
		return err
	}
	return translate(e.store.Write(ctx, store.Partition(p), func(ctx context.Context, tx store.WriteTx) error {
		return tx.BackfillScope(ctx, held, from)
	}))
}
