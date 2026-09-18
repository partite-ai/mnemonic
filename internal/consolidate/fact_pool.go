package consolidate

import (
	"context"

	"github.com/partite-ai/mnemonic/store"
)

// consolidationPage is how many pending facts one read takes from a group. It
// is the pool that one batch chooses its facts from, and consolidation tops it
// back up as it spends it, so every batch chooses from a full pool.
//
// The pool is the oldest facts of the group, so it holds a stretch of one
// conversation rather than a sample of the whole store. A batch built from it
// therefore covers facts that are close in time as well as close in meaning,
// which is what an observation is about.
const consolidationPage = 64

// pool returns how many pending facts one read takes from a group.
//
// A wave needs a pool that holds every batch of it and the neighbours that keep
// those batches apart. A pool of one page holds a few batches whatever width
// the wave asks for, so the pool grows with the width.
func (e *Engine) poolSize() int {
	if e.waveWidth > 1 {
		return consolidationPage * e.waveWidth
	}
	return consolidationPage
}

// A factPool is the facts of one consolidation group that a pass has read and
// has not spent, with the vector of each one. It reads one page at a time, from
// the oldest fact no pass has read up to the watermark of the pass, and it is
// the one place that reads them.
type factPool struct {
	engine    *Engine
	partition store.Partition
	group     store.ConsolidationGroup
	watermark store.FactID

	// facts are the facts the pool holds and a wave has not taken, and vectors
	// hold the vector of every fact it read. after is the highest fact it read,
	// which is where the next page starts.
	facts   []store.Fact
	vectors map[store.FactID]store.Embedding
	after   store.FactID
}

// newFactPool returns an empty pool over one group of a pass.
func (e *Engine) newFactPool(p store.Partition, g store.ConsolidationGroup, watermark store.FactID) *factPool {
	return &factPool{
		engine:    e,
		partition: p,
		group:     g,
		watermark: watermark,
		vectors:   make(map[store.FactID]store.Embedding),
	}
}

// fill reads facts until the pool holds a page of them, and reports how many it
// holds. A pool that is full reads nothing, and a pool the store has nothing
// more for keeps what it had.
//
// The vector of each fact comes back with the fact, in the format the engine
// compares, so nothing reads the vectors again. A fact that holds none in that
// format, and every fact of a partition with no embedder, has an empty one.
//
// A fact the pool holds and a wave left behind is still in it, so this reads
// only what the waves consumed.
func (pool *factPool) fill(ctx context.Context) (int, error) {
	e := pool.engine
	room := e.poolSize() - len(pool.facts)
	if room <= 0 {
		return len(pool.facts), nil
	}
	format, err := e.format(ctx, pool.partition)
	if err != nil {
		return 0, err
	}
	var more []store.UnconsolidatedFact
	err = e.store.Read(ctx, pool.partition, func(ctx context.Context, tx store.ReadTx) error {
		var err error
		more, err = tx.UnconsolidatedFacts(ctx, pool.group, pool.after, pool.watermark, room, format)
		return err
	})
	if err != nil {
		return 0, err
	}
	if len(more) == 0 {
		return len(pool.facts), nil
	}
	for _, f := range more {
		pool.facts = append(pool.facts, f.Fact)
		if len(f.Embedding.Vector) > 0 {
			pool.vectors[f.ID] = f.Embedding
		}
		if f.ID > pool.after {
			pool.after = f.ID
		}
	}
	return len(pool.facts), nil
}
