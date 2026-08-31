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

	"github.com/partite-ai/mnemonic/provider/embedding"
	"github.com/partite-ai/mnemonic/provider/model"

	"github.com/partite-ai/mnemonic/store"
)

// An Engine reads chunks into facts.
//
// One engine serves every extraction of a store. Its methods hold no state of a
// call and are safe to call from several goroutines at once.
type Engine struct {
	cfg Config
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

	// Model answers the call that reads a chunk into facts and the call that
	// decides between the facts of a window. A zero Model runs neither.
	Model model.Model

	// Embedder writes the vector of a fact, and EmbedBatch is how many texts
	// go in one request to it. Pending writes a vector beside it in the format
	// an application is building out, and it is nil for an engine that builds
	// none. A zero Embedder writes facts with no embedding.
	//
	// The facts of a call are all in hand when they are embedded, so they go
	// to the embedder together, in as few requests as EmbedBatch allows,
	// rather than through the batcher of an engine, which is for the work that
	// asks for one text at a time.
	Embedder   embedding.Embedder
	Pending    embedding.Embedder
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

// ErrNoModel reports extraction on an engine that has no model to run it with.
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
