// Package extract reads the chunks of a conversation into facts, and keeps the
// facts of a window in step with each other.
//
// One call reads one chunk, with the chunks before it for context, and writes
// the facts it finds. The windows of neighbouring chunks overlap, so a claim of
// one turn is put to the model in every window that holds that turn. A fact
// that names an earlier chunk may therefore be a second version of a claim that
// an earlier call wrote, and [MergeFacts] decides between the two.
package extract

import (
	"context"
	"errors"
	"fmt"

	"github.com/partite-ai/mnemonic/internal/embed"
	"github.com/partite-ai/mnemonic/provider/model"

	"github.com/partite-ai/mnemonic/store"
)

// An Engine reads chunks into facts.
//
// One engine serves every extraction of a store. Its methods hold no state of a
// call and are safe to call from several goroutines at once.
type Engine struct {
	cfg Config

	// model answers the calls of one piece of work. An engine built from a
	// config holds none: withModel returns the engine that one piece of work
	// runs on, once the scope of that work states which model it asked for.
	model model.Model
}

// withModel returns an engine that asks m and is otherwise this one. A piece of
// work reads the model id of its scope and takes the engine for that model, so
// the calls below it need no second parameter.
func (e *Engine) withModel(m model.Model) *Engine {
	out := *e
	out.model = m
	return &out
}

// modelFor returns the model that the work of one scope runs on. It returns
// [ErrNoModel] when the engine holds no provider.
func (e *Engine) modelFor(ctx context.Context, p store.Partition, id string) (model.Model, error) {
	if e.cfg.Models == nil {
		return nil, ErrNoModel
	}
	m, err := e.cfg.Models.Model(ctx, model.Selection{
		Partition: string(p), UsageType: model.UsageTypeExtraction, Model: id,
	})
	if err != nil {
		return nil, fmt.Errorf("choose the model that reads a chunk into facts: %w", err)
	}
	if m == nil {
		return nil, ErrNoModel
	}
	return m, nil
}

// New returns an engine that extracts with what a config states.
func New(cfg Config) *Engine { return &Engine{cfg: cfg} }

// WithStore returns an engine that reads and writes through s and is otherwise
// this one. The engine holds configuration and no state, so the two share
// nothing that changes.
func (e *Engine) WithStore(s store.Store) *Engine {
	cfg := e.cfg
	cfg.Store = s
	return &Engine{cfg: cfg}
}

// A Config is what extraction reads and writes with.
type Config struct {
	// Store holds the chunks that a call reads and takes the facts it writes.
	Store store.Store

	// Models chooses the model that reads a chunk into facts and the model that
	// decides between the facts of a window, from the model id that the scope
	// of the work holds. A zero Models runs neither call.
	Models model.Provider

	// Embedders states the embedders of one partition: the active one, which
	// writes the vector of a fact, and a pending one, which writes a vector
	// beside it in the format an application is building out. EmbedBatch is how
	// many texts go in one request. A zero Embedders writes facts with no
	// embedding, and so does a partition whose set holds no embedder.
	//
	// The facts of a call are all in hand when they are embedded, so they go
	// to the embedder together, in as few requests as EmbedBatch allows,
	// rather than through the batcher of an engine, which is for the work that
	// asks for one text at a time.
	Embedders  embed.Embedders
	EmbedBatch int

	// Window is the stretch of a conversation that one call reads.
	Window Window

	// Agent is the name of the agent whose memory this is. It is empty when the
	// application named none.
	Agent string
}

// A Window is the stretch of a conversation that one extraction call reads.
// Size is how many chunks it holds, counting the chunk being read, and Tokens
// is what the chunks before that one may cost.
type Window struct {
	Size   int
	Tokens int
}

// before is how many turns before the one being read a window holds.
func (w Window) before() int { return max(w.Size-1, 0) }

// ErrNoModel reports extraction on an engine that has no model to run it with:
// one whose config named no model provider, or whose provider answered a
// selection with none.
var ErrNoModel = errors.New("extract: the engine has no model")

// A Batch is the chunks that one extraction call reads, and the scopes it reads
// them for.
type Batch struct {
	Chunks []store.ChunkID
	Scopes []store.ScopeID
}

// A Boundary is the conflicts of one scope that a merge call decides between:
// facts that may be second versions of claims a call over another chunk wrote.
type Boundary struct {
	Scope     store.ScopeID
	Conflicts []store.ExtractionConflict
}

// Written is what one unit of extraction work produced.
//
// Write stores the result. It does nothing until a caller runs it, and a
// caller runs it in the transaction that finishes whatever asked for the work,
// so the result and that finish commit together. It is set whenever the error
// is nil, and it writes nothing for work that stores nothing.
//
// Run is what the work did. It is set once the work starts, whether or not the
// work succeeds, and Write adds to it as it runs, so a caller reads it after
// that transaction ends. It is nil for work that did not start.
type Written struct {
	Write func(context.Context, store.WriteTx) error
	Run   *store.ExtractionRun
}
