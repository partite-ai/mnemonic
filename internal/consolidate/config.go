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
	"github.com/partite-ai/mnemonic/internal/recall"
	"github.com/partite-ai/mnemonic/provider/embedding"
	"github.com/partite-ai/mnemonic/provider/model"
	"github.com/partite-ai/mnemonic/store"
)

// An Engine folds facts into observations.
//
// One engine serves every pass of a store. One pass runs at a time for one
// partition, and the application is what keeps to that.
type Engine struct {
	store store.Store

	// consolidator is the model that decides what a fact does to the
	// observations it matched.
	consolidator model.Model

	// embedder writes the vector of an observation, and batchSize is how many
	// texts go in one request to it. pending writes a vector beside it in the
	// format an application is building out, and it is nil for an engine that
	// builds none.
	embedder  embedding.Embedder
	pending   embedding.Embedder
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

// A Config is what consolidation reads and writes with.
type Config struct {
	// Store holds the facts that a pass reads and takes the observations it
	// writes.
	Store store.Store

	// Model answers every call a pass makes. A zero Model runs no pass.
	Model model.Model

	// Embedder writes the vector of an observation, and EmbedBatch is how many
	// texts go in one request to it. Pending writes a vector beside it in a
	// second format, and it is zero for an engine that writes one format.
	//
	// The texts of a wave are all in hand when they are embedded, so they go
	// to the embedder together, in as few requests as EmbedBatch allows,
	// rather than through the batcher of an engine, which is for the work that
	// asks for one text at a time.
	Embedder   embedding.Embedder
	Pending    embedding.Embedder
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
		consolidator:  cfg.Model,
		embedder:      cfg.Embedder,
		pending:       cfg.Pending,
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

// format is the embedding format that this engine compares facts and
// observations in. An engine with no embedder compares none, and its zero
// format reads no vector.
func (e *Engine) format() store.EmbeddingFormat {
	if e.embedder == nil {
		return store.EmbeddingFormat{}
	}
	held := e.embedder.Format()
	return store.EmbeddingFormat{Model: held.Model, Dimensions: held.Dimensions}
}
