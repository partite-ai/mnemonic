package mnemonic

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"

	"github.com/partite-ai/mnemonic/internal/chunk"
	"github.com/partite-ai/mnemonic/internal/consolidate"
	"github.com/partite-ai/mnemonic/internal/embed"
	"github.com/partite-ai/mnemonic/internal/extract"
	"github.com/partite-ai/mnemonic/internal/recall"
	"github.com/partite-ai/mnemonic/provider/embedding"
	"github.com/partite-ai/mnemonic/provider/model"
	"github.com/partite-ai/mnemonic/store"
)

// Errors that mnemonic returns.
var (
	// ErrNotFound reports that no record has the identity asked for.
	ErrNotFound = errors.New("mnemonic: not found")

	// ErrDuplicateExternalID reports an ingest whose external identity another
	// document in the partition already holds. A document never changes, so a
	// second ingest under one key has no meaning.
	ErrDuplicateExternalID = errors.New("mnemonic: external id already in use")

	// ErrPartitionExists reports a create of a partition that the store already
	// holds. Nothing is written.
	ErrPartitionExists = errors.New("mnemonic: partition already exists")

	// ErrDuplicateScopeKey reports a scope whose tag another scope of the
	// partition already applies. Two scopes that applied one tag would leave
	// the scope of a record ambiguous. A sliced scope claims its key with no
	// value, so a partition holds one sliced scope for each key, and two
	// unsliced scopes share a key when their values differ.
	ErrDuplicateScopeKey = errors.New("mnemonic: scope key already in use")

	// ErrInvalidContent reports content that does not hold the [Format] the
	// application declared.
	ErrInvalidContent = errors.New("mnemonic: content does not hold the declared format")

	// ErrClosed reports that the engine is closing, and takes no more work. A
	// dispatcher that meets it returns.
	ErrClosed = errors.New("mnemonic: engine closed")

	// ErrJobClaimed reports a consolidation that cannot start now, because a
	// claimant has already claimed the consolidation job of one of its groups.
	// Nothing is queued. The caller runs the consolidation again later.
	ErrJobClaimed = errors.New("mnemonic: job already claimed")

	// ErrScopeDisabled reports a backfill, a reprocess or a consolidation of a
	// scope that is not enabled. Extraction and consolidation read no such
	// scope, so the call would queue work that nothing runs.
	ErrScopeDisabled = errors.New("mnemonic: scope is not enabled")
)

// An Engine is what an application calls. Its methods are safe to call from
// several goroutines at once.
//
// An engine runs the work that ingest produces: it takes work from its store,
// runs a number of pieces at a time, and keeps doing so until it closes.
// [WithWorkers] sets that number, [WithWorkDispatcher] replaces the whole
// mechanism, and [WithoutWork] turns it off, which suits a process that only
// ingests and recalls.
type Engine struct {
	store   store.Store
	budgets chunk.Budgets

	dispatch WorkDispatcher
	workers  int

	// embedders states the embedders of each partition: the active one, which
	// a query embeds with, and a pending one in the format an application is
	// building out. Every write embeds with both. [WithEmbeddingProvider] sets
	// it, and [WithEmbedder] sets a provider that answers with one embedder for
	// every partition. It is nil for an engine that embeds nothing.
	embedders embedding.Provider

	// single is what [WithEmbedder] and [WithPendingEmbedder] hold. New turns
	// it into the provider that answers for every partition.
	single embedding.Set

	// sets holds the embedders of each partition this engine has read, with a
	// batcher for each of them. A batcher gathers the texts of the embedding
	// work that runs at one time into one request. setsMu guards the map.
	sets      map[store.Partition]*embedSet
	setsMu    sync.Mutex
	batchSize int
	policy    WorkFailurePolicy

	// extractBatch is the run of chunks that one extraction call reads.
	// [WithExtractionBatch] sets it.
	extractBatch ExtractionBatch

	// extractSweep and consolidateSweep say how often this engine plans its
	// work. A schedule of no interval turns that planning off, and the
	// application calls the operation itself.
	extractSweep     Schedule
	consolidateSweep Schedule

	// models chooses the model that each piece of work runs on, from the
	// partition, the kind of work, and the model id the scope of that work
	// holds. [WithModelProvider] sets it. It is nil until an option sets one,
	// and an engine without one leaves its extraction work in the queue and
	// fails [Engine.Consolidate] with [ErrNoConsolidator].
	models model.Provider

	// batchFacts is how many facts one consolidation call reads, and
	// batchTokens is what the variable part of that call may come to. A batch
	// stops at whichever it reaches first.
	batchFacts  int
	batchTokens int

	// waveWidth is how many consolidation batches of one group run at once. A
	// width of one runs the batches of a group one after another.
	waveWidth int

	// candidates is the ceiling on the depth of a recall: the most records
	// that any arm weighs and the most that a recall returns.
	candidates int

	// creationFacts is how many facts one call of the pass that opens
	// observations reads.
	creationFacts int

	// splitBudget is what an observation may grow by before mnemonic asks
	// whether it can be split.
	splitBudget int

	// agent is the name of the agent whose memory this is. It is empty until
	// WithAgentName sets one.
	agent string

	// window is the stretch of a conversation that one extraction call reads.
	window ExtractionChunkWindow

	// similar is how near a record must be to a query, in cosine similarity,
	// to enter the scoring of a recall. setSimilar tells a threshold of zero
	// that an application chose from one it did not.
	similar    float64
	setSimilar bool

	// setExtractSweep and setConsolidateSweep tell a schedule that an
	// application turned off from one it never set. Each defaults on its own,
	// so setting one leaves the other at its default.
	setExtractSweep     bool
	setConsolidateSweep bool

	// recall searches the records of a partition, extraction reads chunks into
	// facts, and consolidation folds facts into observations. All three are
	// built when the engine opens, from what the options settled.
	recall        *recall.Engine
	extraction    *extract.Engine
	consolidation *consolidate.Engine

	// queue is the work queue of the engine, and work is the context its
	// dispatcher runs under. cancel ends that context, and done closes when the
	// dispatcher has returned.
	queue  *workQueue
	work   context.Context
	cancel context.CancelFunc
	done   chan struct{}

	// aborting ends the work in flight when a close does not wait for it, and
	// abort ends it.
	aborting context.Context
	abort    context.CancelFunc
}

// New returns an Engine over a store, and starts it working.
//
// The store is the one thing an application must supply, and New fails when it
// is nil. The options each have a default that works.
//
// New makes no call to the store. The engine runs until [Engine.Close], so an
// application closes the engine it opened. The background work runs under a
// context of the engine's own, and a [WorkDispatcher] adds to that context the
// values that the work it runs needs.
func New(s store.Store, opts ...Option) (*Engine, error) {
	if isNil(s) {
		return nil, errors.New("mnemonic: no store, want one")
	}
	e := &Engine{store: s, workers: DefaultWorkers, candidates: DefaultCandidates}
	for _, opt := range opts {
		if err := opt(e); err != nil {
			return nil, err
		}
	}
	if e.policy == nil {
		e.policy = defaultWorkFailurePolicy
	}
	if e.dispatch == nil {
		e.dispatch = dispatcher(e.workers)
	}
	if e.batchSize == 0 {
		e.batchSize = DefaultEmbedBatch
	}

	// An embedder given to the engine is checked here, where the application
	// can correct it, rather than when the first piece of work embeds. A
	// provider answers for one partition at a time, so its answers are checked
	// as they arrive.
	if e.single.Active != nil || e.single.Pending != nil {
		if e.embedders != nil {
			return nil, errors.New("mnemonic: an embedder and an embedding provider, want one of the two")
		}
		if err := embed.Check(e.single); err != nil {
			return nil, err
		}
		e.embedders = embedding.SingleEmbedder(e.single.Active, e.single.Pending)
	}
	if e.waveWidth == 0 {
		e.waveWidth = 1
	}
	if e.creationFacts == 0 {
		e.creationFacts = DefaultCreationBatch
	}
	if e.batchFacts == 0 {
		e.batchFacts = DefaultConsolidationBatch
	}
	if e.batchTokens == 0 {
		e.batchTokens = DefaultConsolidationBudget
	}
	if e.splitBudget == 0 {
		e.splitBudget = DefaultSplitBudget
	}
	if e.window == (ExtractionChunkWindow{}) {
		e.window = DefaultExtractionChunkWindow()
	}
	if e.extractBatch.Chunks == 0 {
		e.extractBatch.Chunks = DefaultExtractionBatchChunks
	}
	if e.extractBatch.Tokens == 0 {
		e.extractBatch.Tokens = DefaultExtractionBatchTokens
	}
	if !e.setExtractSweep {
		e.extractSweep = Schedule{Every: DefaultExtractionSweep}
	}
	if !e.setConsolidateSweep {
		e.consolidateSweep = Schedule{Every: DefaultConsolidationSweep}
	}
	if !e.setSimilar {
		e.similar = DefaultMinSimilarity
	}

	// The queue opens a claimant when it is first asked for work, so an engine
	// that takes none opens none. This matters for a store that allows one
	// claimant at a time: a process that only ingests would otherwise take the
	// queue from the process that runs the work.
	q := &workQueue{engine: e}

	// The work of the engine ends when the engine closes, and at no other time.
	work, cancel := context.WithCancel(context.Background())
	e.queue, e.work, e.cancel, e.done = q, work, cancel, make(chan struct{})
	e.aborting, e.abort = context.WithCancel(context.Background())

	// The engines that do the work read what the options settled, so they are
	// built once the options have run.
	e.recall = recall.New(e.store, e.similar, e.candidates)
	e.extraction = extract.New(extract.Config{
		Store:      e.store,
		Models:     e.models,
		Embedders:  e.embedderSet,
		EmbedBatch: e.batchSize,
		Window:     extract.Window{Size: e.window.Size, Tokens: e.window.Tokens},
		Agent:      e.agent,
	})
	e.consolidation = consolidate.New(consolidate.Config{
		Store:         e.store,
		Models:        e.models,
		Embedders:     e.embedderSet,
		EmbedBatch:    e.batchSize,
		Recall:        e.recall,
		BatchFacts:    e.batchFacts,
		BatchTokens:   e.batchTokens,
		WaveWidth:     e.waveWidth,
		CreationFacts: e.creationFacts,
		SplitBudget:   e.splitBudget,
	})
	go func() {
		defer close(e.done)
		e.dispatch(work, q)
	}()
	return e, nil
}

// isNil reports whether a store is nil, including a nil pointer of a store type
// held in the interface. A method call on either fails on a goroutine that the
// application cannot recover.
func isNil(s store.Store) bool {
	if s == nil {
		return true
	}
	v := reflect.ValueOf(s)
	switch v.Kind() {
	case reflect.Pointer, reflect.Map, reflect.Slice, reflect.Func, reflect.Chan, reflect.Interface:
		return v.IsNil()
	}
	return false
}

// Close stops the work of the engine and releases its claims on the queue. It
// does not close the store, and it can be called more than one time.
//
// Both kinds of close take no new work: [WorkQueue.TakeWork] returns
// [ErrClosed] from the moment a close starts.
//
// A graceful close waits for every piece of work that a dispatcher took to run
// to its end, or to be released. It then releases the claims of the engine and
// ends the context of the dispatcher.
//
// A close that is not graceful ends the work in flight. It ends the context of
// each piece of work and releases the claims of the engine before it ends the
// context of the dispatcher, so the release is written while that context
// still holds. The work goes back to the queue as it was: no attempt counts
// against it, and the failure policy is not called for it. Work that is still
// running when its claims go commits nothing, because every write of claimed
// work holds only while the claim does.
//
// Either kind returns when the dispatcher has returned. It returns the error of
// the release, and the claims that a release could not write are freed when
// the store finds this engine gone.
func (e *Engine) Close(graceful bool) error {
	if e.cancel == nil {
		return nil
	}
	e.queue.shut()
	if graceful {
		e.queue.held.Wait()
	} else {
		e.abort()
	}
	err := e.queue.close(e.work)
	e.cancel()
	<-e.done
	return err
}

// aborted reports whether a close ended the work in flight.
func (e *Engine) aborted() bool { return e.aborting.Err() != nil }

// An Option changes how an Engine behaves. [New] fails on an option that
// conflicts with another or that holds a value an engine cannot use.
type Option func(*Engine) error

// WithWorkers sets how many pieces of work an engine runs at one time. It
// defaults to [DefaultWorkers].
func WithWorkers(n int) Option {
	return func(e *Engine) error {
		if n < 1 {
			return fmt.Errorf("mnemonic: %d workers, want one at least", n)
		}
		e.workers = n
		return nil
	}
}

// WithWorkDispatcher replaces the dispatcher that an engine supplies. The
// dispatcher takes work from the queue and runs it, and it returns when its
// context ends.
//
// This is how an application decides where its background work runs. A node
// that runs the work of one partition alone, or one kind of work alone, passes
// a dispatcher that asks for that.
func WithWorkDispatcher(d WorkDispatcher) Option {
	return func(e *Engine) error {
		if d == nil {
			return errors.New("mnemonic: the work dispatcher is nil")
		}
		if e.dispatch != nil {
			return errors.New("mnemonic: the work dispatcher is set more than one time")
		}
		e.dispatch = d
		return nil
	}
}

// WithEmbedder gives an engine a model to embed text with. It is the active
// embedder: a recall embeds its query with this one, and a search over meaning
// compares against the vectors it wrote.
//
// An engine without one runs no embedding work: it leaves that work in the
// queue for a process that has an embedder. Recall then finds a record by its
// text and not by its meaning, until something embeds it.
func WithEmbedder(em embedding.Embedder) Option {
	return func(e *Engine) error {
		if em == nil {
			return errors.New("mnemonic: the embedder is nil")
		}
		if e.single.Active != nil {
			return errors.New("mnemonic: the embedder is set more than one time")
		}
		e.single.Active = em
		return nil
	}
}

// WithPendingEmbedder gives an engine a second model to embed text with, which
// is how an application moves from one embedding format to another with no
// window where a recall reads less.
//
// Every record this engine writes takes a vector from this embedder beside the
// one from the active embedder, and [Engine.Reembed], run with the same model
// once every process holds it, writes one for each record that is already
// there. A recall reads none of them: a query embeds
// with the active embedder, and a comparison runs inside one format.
//
// The application then makes this embedder the active one, and the records
// answer in the new format at once. [Engine.CleanupEmbeddings] removes what the
// old format left.
//
// An engine with a pending embedder and no active one is a fault, and so is a
// pending embedder that produces the format the active one produces.
func WithPendingEmbedder(em embedding.Embedder) Option {
	return func(e *Engine) error {
		if em == nil {
			return errors.New("mnemonic: the pending embedder is nil")
		}
		if e.single.Pending != nil {
			return errors.New("mnemonic: the pending embedder is set more than one time")
		}
		e.single.Pending = em
		return nil
	}
}

// WithEmbeddingProvider gives an engine an embedder for each partition, which
// is what an application supplies when the embedding model is part of the
// configuration of a tenant.
//
// The provider states the active embedder of a partition and the pending one,
// and [WithEmbedder] and [WithPendingEmbedder] give the same thing for every
// partition. An engine takes one of the two.
//
// The engine reads the set of a partition one time and holds it, with a batcher
// for each embedder in it. A partition whose set holds no embedder takes no
// vector, in the way that an engine without an embedder writes none.
func WithEmbeddingProvider(p embedding.Provider) Option {
	return func(e *Engine) error {
		if p == nil {
			return errors.New("mnemonic: the embedding provider is nil")
		}
		if e.embedders != nil {
			return errors.New("mnemonic: the embedding provider is set more than one time")
		}
		e.embedders = p
		return nil
	}
}

// WithEmbedBatch sets the largest number of texts that an engine sends to its
// embedder in one request. It defaults to [DefaultEmbedBatch], and a size of
// one sends every text on its own.
//
// Embedding work reads one record, such as a chunk that ingest wrote, and the
// texts of that work go through a batch. This is a ceiling and not a target: a
// batch holds the texts that were waiting when a request went out, so how many
// that is depends on the load and on [WithWorkers]. A batch waits for further
// texts only while a request is already in flight, and then only for a
// fraction of the time that request is taking, so batching an embedder that
// answers at once costs nothing.
//
// The facts of one extraction call and the observations of one consolidation
// wave are all in hand at one time, so they go in no batch. They go to the
// embedder together, in as few requests of this size as they need.
// [Engine.Recall] embeds its query on its own and sends it at once, so a
// recall waits for no batch and for no work in front of it.
func WithEmbedBatch(n int) Option {
	return func(e *Engine) error {
		if n < 1 {
			return fmt.Errorf("mnemonic: embed batch of %d texts, want one at least", n)
		}
		e.batchSize = n
		return nil
	}
}

// WithModelProvider gives an engine the provider that chooses which model each
// piece of work runs on.
//
// Mnemonic calls the provider once for each piece of work, with the partition,
// what the call is for, and the model id that the scope of that work holds. An
// application reads all three and answers with the model it wants, so it
// selects models from its own configuration rather than from a setting of the
// engine. [Scope.ExtractionModel] and [Scope.ConsolidationModel] hold the ids.
//
// An application that runs one model for every call supplies
// [model.SingleModel].
//
// An engine with no provider does no model work: extraction stays in the queue,
// and [Engine.Consolidate] fails with [ErrNoConsolidator].
func WithModelProvider(p model.Provider) Option {
	return func(e *Engine) error {
		if p == nil {
			return errors.New("mnemonic: the model provider is nil")
		}
		if e.models != nil {
			return errors.New("mnemonic: the model provider is set more than one time")
		}
		e.models = p
		return nil
	}
}

// WithSplitBudget sets what an observation may grow by, in tokens, before
// mnemonic asks whether it can be split. It defaults to [DefaultSplitBudget].
//
// Every write that makes an observation longer takes what it added out of this
// budget, counting its text and the events under it. A budget of zero asks the
// question for no observation.
func WithSplitBudget(tokens int) Option {
	return func(e *Engine) error {
		if tokens < 0 {
			return fmt.Errorf("mnemonic: a split budget of %d tokens, want zero or more", tokens)
		}
		if tokens == 0 {
			// Zero is the value that asks for no split, and the zero field is
			// what takes the default, so the two are kept apart.
			tokens = -1
		}
		e.splitBudget = tokens
		return nil
	}
}

// WithCreationBatch sets how many facts one call of the pass that opens
// observations reads. It defaults to [DefaultCreationBatch].
//
// That call reads no observation, and a fact costs a fraction of what an
// observation costs, so it holds many more facts than a consolidation batch
// does. A wave takes no more facts that matched no observation than one such
// call reads.
func WithCreationBatch(n int) Option {
	return func(e *Engine) error {
		if n < 1 {
			return fmt.Errorf("mnemonic: a creation batch of %d facts, want one at least", n)
		}
		e.creationFacts = n
		return nil
	}
}

// WithConsolidationWaves runs the batches of one group in waves of width
// batches at a time, rather than one after another.
//
// The batches of one wave do not read each other's writes, so mnemonic builds a
// wave from batches that are about different things: the first batch of a wave
// seeds on the oldest fact left, and every batch after it seeds on the fact
// furthest from what the wave already holds. A wave also holds its creates
// back, and opens observations for the facts of every batch of it together.
//
// A width of one is the serial pass, which is the default.
func WithConsolidationWaves(width int) Option {
	return func(e *Engine) error {
		if width < 1 {
			return fmt.Errorf("mnemonic: a consolidation wave of %d batches, want one at least", width)
		}
		e.waveWidth = width
		return nil
	}
}

// WithConsolidationBatch sets how many facts one consolidation call reads at
// most. It defaults to [DefaultConsolidationBatch].
//
// It is one of the two ceilings on a batch, and [WithConsolidationBudget] is
// the other. A batch stops at whichever it reaches first, so this bounds how
// many claims a model holds in mind at once and the budget bounds what the call
// costs.
//
// A larger batch costs fewer calls and gives each call more facts to see
// together. It also costs more when a model refuses one fact of a batch,
// because mnemonic splits the batch to find that fact.
func WithConsolidationBatch(n int) Option {
	return func(e *Engine) error {
		if n < 1 {
			return fmt.Errorf("mnemonic: a consolidation batch of %d facts, want one at least", n)
		}
		e.batchFacts = n
		return nil
	}
}

// WithConsolidationBudget sets what one consolidation call may come to, in
// tokens. It defaults to [DefaultConsolidationBudget].
//
// The budget covers the part of a call that changes: the facts of the batch,
// the observations they belong to, and the facts under those observations. The
// instructions are the same on every call and a service that caches a prompt
// reads them from its cache, so they are outside it.
//
// A batch takes a fact only when everything that fact matched fits in what
// remains. A call that read half of what a fact matched would write a duplicate
// of the half it did not read, so a fact whose own material comes to more than
// the budget takes a batch of its own and that batch is over the budget.
func WithConsolidationBudget(tokens int) Option {
	return func(e *Engine) error {
		if tokens < 1 {
			return fmt.Errorf("mnemonic: a consolidation budget of %d tokens, want one at least", tokens)
		}
		e.batchTokens = tokens
		return nil
	}
}

// WithAgentName gives an engine the name of the agent whose memory it holds.
//
// A claim about that agent is an experience fact, and a claim about anybody
// else is a world fact. Extraction reads the name to tell the two apart when a
// turn names the agent: "I asked Ada to book the flight" is a claim about Ada,
// and only this name says whether Ada is the agent.
//
// It is optional. An engine without one still tells a turn the agent produced
// from a turn somebody else produced, because a document carries the role of
// its speaker.
func WithAgentName(name string) Option {
	return func(e *Engine) error {
		if e.agent != "" {
			return errors.New("mnemonic: the agent name is set more than one time")
		}
		e.agent = name
		return nil
	}
}

// An ExtractionChunkWindow is the stretch of a conversation that one extraction
// call reads, in chunks.
//
// A conversation is not cut into parts. Each chunk is read with the chunks
// before it for context, so every span of chunks up to the size of the window
// is whole in exactly one call. Cutting a conversation into parts instead would
// leave a claim that runs across a cut whole in no call at all.
//
// The windows of neighbouring chunks overlap, so a claim of one turn is put to
// the model in every window that holds that turn, and each of those calls
// writes what it finds. A fact names the chunks it came from, and a fact that
// names an earlier chunk starts the work that keeps the fuller of two versions
// of one claim. [WithModelProvider] states what runs that work.
type ExtractionChunkWindow struct {
	// Size is how many chunks the window holds, counting the chunk being read.
	// A size of one reads each chunk on its own, with nothing before it. It
	// defaults to [DefaultExtractionChunkWindowSize].
	//
	// The size is the longest span of chunks that any call sees whole. A claim
	// that runs across more chunks than this is in no single window, so the
	// size is what bounds what extraction can put together.
	Size int

	// Tokens is what the chunks before the one being read may cost. The nearest
	// are the ones kept, and a window holds fewer than Size chunks when they do
	// not fit. It defaults to [DefaultExtractionChunkWindowTokens].
	Tokens int
}

// Default sizes for the stretch of a conversation that an extraction call
// reads.
const (
	DefaultExtractionChunkWindowSize   = 3
	DefaultExtractionChunkWindowTokens = 8000
)

// DefaultExtractionChunkWindow returns the window that an engine reads when the application
// sets none.
func DefaultExtractionChunkWindow() ExtractionChunkWindow {
	return ExtractionChunkWindow{
		Size:   DefaultExtractionChunkWindowSize,
		Tokens: DefaultExtractionChunkWindowTokens,
	}
}

// WithExtractionBatch sets the run of chunks that one extraction call reads.
// It defaults to [DefaultExtractionBatchSize].
func WithExtractionBatch(b ExtractionBatch) Option {
	return func(e *Engine) error {
		if b.Chunks < 1 {
			return fmt.Errorf("mnemonic: a batch of %d chunks, want one at least", b.Chunks)
		}
		if b.Tokens < 1 {
			return fmt.Errorf("mnemonic: a batch of %d tokens, want one at least", b.Tokens)
		}
		e.extractBatch = b
		return nil
	}
}

// WithExtractionSweep sets how often an engine packs the chunks that wait for
// extraction into batches, and plans the merges that are ready. It defaults to
// every [DefaultExtractionSweep].
//
// The times are fixed points of the clock. One process runs each tick, and a
// tick that arrives while a run is in flight is dropped.
//
// A schedule of no interval turns the planning off: the engine declares no
// schedule and runs none, and the application calls [Engine.PlanExtraction]
// itself. That is how an application that wants its facts the moment an ingest
// returns drives the work rather than waiting for a tick.
func WithExtractionSweep(s Schedule) Option {
	return func(e *Engine) error {
		if e.setExtractSweep {
			return errors.New("mnemonic: the extraction sweep is set more than one time")
		}
		if s.Every < 0 {
			return fmt.Errorf("mnemonic: a schedule of %s, want none or a length", s.Every)
		}
		e.extractSweep, e.setExtractSweep = s, true
		return nil
	}
}

// WithConsolidationSweep sets how often an engine queues a consolidation pass
// for the scopes that hold facts no pass has read. It defaults to every
// [DefaultConsolidationSweep].
//
// A schedule of no interval turns it off, and the application calls
// [Engine.PlanConsolidation] or [Engine.Consolidate] itself.
func WithConsolidationSweep(s Schedule) Option {
	return func(e *Engine) error {
		if e.setConsolidateSweep {
			return errors.New("mnemonic: the consolidation sweep is set more than one time")
		}
		if s.Every < 0 {
			return fmt.Errorf("mnemonic: a schedule of %s, want none or a length", s.Every)
		}
		e.consolidateSweep, e.setConsolidateSweep = s, true
		return nil
	}
}

// WithoutSweeps turns off the periodic work of an engine.
//
// The engine then plans nothing of its own: an application that takes this
// calls [Engine.PlanExtraction] and [Engine.PlanConsolidation], or
// [Engine.Consolidate] for one partition, when it wants that work done. The
// work they plan still runs on the pool.
//
// It sets both schedules, as [WithExtractionSweep] and [WithConsolidationSweep]
// of no interval do, so New fails when it is given with either of them.
func WithoutSweeps() Option {
	return func(e *Engine) error {
		if err := WithExtractionSweep(Schedule{})(e); err != nil {
			return err
		}
		return WithConsolidationSweep(Schedule{})(e)
	}
}

// WithExtractionChunkWindow sets the stretch of a conversation that one
// extraction call reads before the batch it is about. It defaults to
// [DefaultExtractionChunkWindow].
//
// The window is the overlap between one batch and the batch before it: a claim
// that runs across the head of a batch is whole in the call, because the text
// it needs is in the background. A window of one chunk reads each batch on its
// own, with nothing before it, and no claim that runs across the cut is whole.
//
// A wider window costs the text of a few more chunks for each batch and no
// more calls.
func WithExtractionChunkWindow(w ExtractionChunkWindow) Option {
	return func(e *Engine) error {
		if w.Size < 1 {
			return fmt.Errorf("mnemonic: a window of %d turns, want one at least", w.Size)
		}
		if w.Tokens < 0 {
			return fmt.Errorf("mnemonic: a window budget of %d tokens", w.Tokens)
		}
		e.window = w
		return nil
	}
}

// DefaultMinSimilarity is how near a record must be to a query to enter the
// scoring of a recall, in cosine similarity.
const DefaultMinSimilarity = 0.3

// WithMinSimilarity sets how near a record must be to what a recall searches
// for, in cosine similarity from -1 to 1, to enter the scoring. It defaults to
// [DefaultMinSimilarity].
//
// The arm that searches by meaning returns the nearest records it holds, and
// the nearest records of a store that holds nothing about a query are still the
// nearest. This is what says they are too far away to be worth scoring: without
// it a recall over a store with nothing to say returns its least unrelated
// records and spends the budget on them.
//
// It reaches that arm alone. A match on words carries no distance to compare,
// so nothing else is measured against it. A threshold of -1 leaves out
// nothing.
func WithMinSimilarity(s float64) Option {
	return func(e *Engine) error {
		if s < -1 || s > 1 {
			return fmt.Errorf("mnemonic: a similarity of %v, want one from -1 to 1", s)
		}
		e.similar, e.setSimilar = s, true
		return nil
	}
}

// WithMaxCandidates sets how many records a recall weighs. It defaults to
// [DefaultCandidates].
//
// Every search of a recall asks for this many records, whatever its budget.
// The number bounds the search and the answer together: each arm returns this
// many records at most, and the merge of the arms returns this many at most, so
// a recall over a store that holds more never returns more than this however
// large its budget is.
//
// A store above the ceiling loses no record to every query. Each query weighs
// the records that its own arms ranked highest, so a different query weighs a
// different set. What the ceiling costs is the chance for one query to weigh a
// record that its arms ranked below the ceiling, which is a record those arms
// already ranked worst. Raising it costs the search, the merge, and one row
// read for each record that is weighed.
func WithMaxCandidates(n int) Option {
	return func(e *Engine) error {
		if n < 1 {
			return fmt.Errorf("mnemonic: %d candidates, want one at least", n)
		}
		e.candidates = n
		return nil
	}
}

// WithWorkFailurePolicy decides what becomes of work that did not finish.
//
// Mnemonic calls the policy for every failure and does what it returns, so this
// is where an application sets its own backoff, gives up after so many
// attempts, or sends the failure wherever it keeps such things.
func WithWorkFailurePolicy(p WorkFailurePolicy) Option {
	return func(e *Engine) error {
		if p == nil {
			return errors.New("mnemonic: the work failure policy is nil")
		}
		if e.policy != nil {
			return errors.New("mnemonic: the work failure policy is set more than one time")
		}
		e.policy = p
		return nil
	}
}

// WithoutWork stops an engine from taking any work. It still ingests and
// recalls, and another process runs what that produces.
//
// Such an engine opens no claim on the queue, so it leaves the work to
// whatever process does take it.
func WithoutWork() Option {
	return WithWorkDispatcher(func(context.Context, WorkQueue) {})
}

// WithChunkBudget sets the number of characters that a chunk stays under. It
// defaults to 3000.
//
// The budget must also leave a model room to write the facts of the largest
// chunk it can be given.
func WithChunkBudget(chars int) Option {
	return func(e *Engine) error {
		if chars < 1 {
			return fmt.Errorf("mnemonic: chunk budget of %d characters, want one at least", chars)
		}
		e.budgets.Chunk = chars
		return nil
	}
}

// WithStructuredBudget sets the largest single JSON unit that mnemonic keeps
// whole: the whole text when it is one object, one element of an array, or one
// line of JSON lines. It defaults to 3000.
//
// Raising it above the chunk budget keeps one oversized unit intact instead of
// cutting it up, at the cost of that chunk exceeding the chunk budget. The
// overflow is limited to one unit at a time.
func WithStructuredBudget(chars int) Option {
	return func(e *Engine) error {
		if chars < 1 {
			return fmt.Errorf("mnemonic: structured budget of %d characters, want one at least", chars)
		}
		e.budgets.Structured = chars
		return nil
	}
}

// translate turns the errors of a store into the errors of this package, so
// that a caller compares against the values above and never imports the store
// package.
func translate(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, store.ErrDuplicateExternalID):
		return ErrDuplicateExternalID
	case errors.Is(err, store.ErrDuplicateScopeKey):
		return ErrDuplicateScopeKey
	case errors.Is(err, store.ErrPartitionExists):
		return ErrPartitionExists
	case errors.Is(err, store.ErrNotFound):
		return ErrNotFound
	case errors.Is(err, chunk.ErrInvalidJSON):
		return ErrInvalidContent
	case errors.Is(err, store.ErrJobClaimed):
		return ErrJobClaimed
	case errors.Is(err, store.ErrScopeDisabled):
		return ErrScopeDisabled
	default:
		return err
	}
}
