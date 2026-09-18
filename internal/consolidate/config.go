// Package consolidate folds the facts of a partition into observations.
//
// An observation says what is known about one topic. A pass reads the facts
// that no observation holds, puts each of them in front of a model beside the
// observations it matched, and writes what the model decides: text added to an
// observation, an observation opened for a topic that had none, two
// observations joined into one.
//
// The batches of one pass run in waves. Nothing a wave decides reaches the
// store until every batch of it has answered, so two batches that ask to change
// one observation are decided again together, and the facts that would each
// have opened an observation go to one call that opens them between them.
package consolidate

import (
	"context"
	"fmt"

	"github.com/partite-ai/mnemonic/internal/embed"
	"github.com/partite-ai/mnemonic/internal/recall"
	"github.com/partite-ai/mnemonic/provider/model"
	"github.com/partite-ai/mnemonic/store"
)

// An Engine folds facts into observations.
//
// One engine serves every pass of a store. One pass runs at a time for one
// partition, and the application is what keeps to that.
type Engine struct {
	store store.Store

	// models chooses the model that a pass runs on, from the model id that the
	// scope of the pass holds. consolidator is that model, which withModel puts
	// on the engine one pass runs with, so the calls of a pass need no second
	// parameter. An engine built from a config holds no consolidator.
	models       model.Provider
	consolidator model.Model

	// embedders states the embedders of one partition: the active one, which
	// writes the vector of an observation, and a pending one, which writes a
	// vector beside it in the format an application is building out. batchSize
	// is how many texts go in one request.
	embedders embed.Embedders
	batchSize int

	// recall finds the observations that a fact matches. It is where the rules
	// of what a fact matches are stated.
	recall *recall.Engine

	// batchFacts is how many facts one call reads, and batchTokens is what the
	// variable part of that call may come to. A batch stops at whichever it
	// reaches first.
	batchFacts  int
	batchTokens int

	// waveWidth is how many batches of one group run at once. A width of one
	// runs the batches of a group one after another.
	waveWidth int

	// creationFacts is how many facts one call that opens observations reads.
	creationFacts int

	// splitBudget is what an observation may grow by before it is asked
	// whether it can be split.
	splitBudget int
}

// WithStore returns an engine that reads and writes through s and is otherwise
// this one. The engine holds configuration and no state, so the two share
// nothing that changes.
func (e *Engine) WithStore(s store.Store) *Engine {
	held := *e
	held.store = s
	return &held
}

// withModel returns an engine whose calls ask m and is otherwise this one.
func (e *Engine) withModel(m model.Model) *Engine {
	held := *e
	held.consolidator = m
	return &held
}

// modelFor returns the model that a pass over one scope runs on. It returns
// [ErrNoModel] when the engine holds no provider.
func (e *Engine) modelFor(ctx context.Context, p store.Partition, id string) (model.Model, error) {
	if e.models == nil {
		return nil, ErrNoModel
	}
	m, err := e.models.Model(ctx, model.Selection{
		Partition: string(p), UsageType: model.UsageTypeConsolidation, Model: id,
	})
	if err != nil {
		return nil, fmt.Errorf("choose the model that a consolidation pass runs on: %w", err)
	}
	if m == nil {
		return nil, ErrNoModel
	}
	return m, nil
}

// A Config is what consolidation reads and writes with.
type Config struct {
	// Store holds the facts that a pass reads and takes the observations it
	// writes.
	Store store.Store

	// Models chooses the model that a pass runs on, from the model id that the
	// scope of the pass holds. A zero Models runs no pass.
	Models model.Provider

	// Embedders states the embedders of one partition: the active one, which
	// writes the vector of an observation, and a pending one, which writes a
	// vector beside it in a second format. EmbedBatch is how many texts go in
	// one request. A zero Embedders writes observations with no embedding, and
	// so does a partition whose set holds no embedder.
	//
	// The texts of a wave are all in hand when they are embedded, so they go
	// to the embedder together, in as few requests as EmbedBatch allows,
	// rather than through the batcher of an engine, which is for the work that
	// asks for one text at a time.
	Embedders  embed.Embedders
	EmbedBatch int

	// Recall finds the observations that a fact matches. A zero Recall runs no
	// pass, because every batch is built from what a fact matched.
	Recall *recall.Engine

	// BatchFacts, BatchTokens, WaveWidth, CreationFacts and SplitBudget are the
	// settings of a pass. Each of them is what the engine above settled, so
	// this package reads no default.
	BatchFacts    int
	BatchTokens   int
	WaveWidth     int
	CreationFacts int
	SplitBudget   int
}

// New returns an engine that consolidates with what a config states.
func New(cfg Config) *Engine {
	return &Engine{
		store:         cfg.Store,
		models:        cfg.Models,
		embedders:     cfg.Embedders,
		batchSize:     cfg.EmbedBatch,
		recall:        cfg.Recall,
		batchFacts:    cfg.BatchFacts,
		batchTokens:   cfg.BatchTokens,
		waveWidth:     cfg.WaveWidth,
		creationFacts: cfg.CreationFacts,
		splitBudget:   cfg.SplitBudget,
	}
}

// creationBatch returns how many facts one call that opens observations reads.
func (e *Engine) creationBatch() int { return e.creationFacts }

// callWidth is how many calls of one kind a pass makes at a time: the
// observations it writes again, and the observations of a wave it asks to
// split. It is the width of a wave, which is how many calls of one pass an
// application allows at a time.
func (e *Engine) callWidth() int {
	return max(e.waveWidth, 1)
}

// format is the embedding format that this engine compares the facts and the
// observations of one partition in. A partition with no embedder compares none,
// and its zero format reads no vector.
func (e *Engine) format(ctx context.Context, p store.Partition) (store.EmbeddingFormat, error) {
	set, err := e.embedderSet(ctx, p)
	if err != nil {
		return store.EmbeddingFormat{}, err
	}
	return set.Format(), nil
}

// embedderSet returns the embedders of one partition, and a zero set for an
// engine that embeds nothing.
func (e *Engine) embedderSet(ctx context.Context, p store.Partition) (embed.Set, error) {
	if e.embedders == nil {
		return embed.Set{}, nil
	}
	return e.embedders(ctx, p)
}
