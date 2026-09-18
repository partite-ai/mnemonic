package mnemonic

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/partite-ai/mnemonic/internal/jobs"
	"github.com/partite-ai/mnemonic/page"
	"github.com/partite-ai/mnemonic/store"
	"github.com/partite-ai/optional"
)

// DefaultConsolidationBatch is how many facts one consolidation call reads.
//
// A batch of this size is large enough that a call can see that two facts are
// about one thing, and small enough that a refusal costs few splits to find the
// fact that caused it.
const DefaultConsolidationBatch = 8

// DefaultConsolidationBudget is what the variable part of one consolidation
// call may come to, in tokens: the facts of the batch, the observations they
// belong to, and the facts under those observations.
//
// It bounds the call rather than the count of facts, because what a batch costs
// is decided by the observations its facts matched and not by the facts
// themselves. [WithConsolidationBudget] sets another number.
const DefaultConsolidationBudget = 8000

// DefaultCreationBatch is how many facts one call of the pass that opens
// observations reads.
//
// That call reads no observation, so a fact of it costs its own tokens and
// nothing more, where a fact of a consolidation batch brings the observations
// it matched. The number is therefore much larger than a consolidation batch,
// and it is bounded by how many facts one call can group well rather than by
// what the call costs. [WithCreationBatch] sets another number.
const DefaultCreationBatch = 32

// DefaultSplitBudget is what an observation may come to, in tokens, before
// mnemonic asks whether it can be split.
//
// An observation that covers one thing stays short, and one that has come to
// this much has usually taken on more than its topic names.
//
// An observation is asked when it grows past a multiple of this, so one that a
// call writes long is asked at once rather than after it has grown by a whole
// budget more, and one that a call keeps whole is asked again when it grows
// past the next multiple. Nothing about the question is stored.
// [WithSplitBudget] sets another number.
const DefaultSplitBudget = 400

// A ConsolidationResult is what one consolidation pass did.
type ConsolidationResult struct {
	// Facts is how many facts left the pending set, and Refused is how many of
	// those a model or its provider would not take. The reason is recorded on
	// each refused fact, and an application can return them to the set.
	Facts   int
	Refused int

	// Unassigned is how many facts the pass could not consolidate. A fact that no
	// observation takes goes back to the model in a later batch of the same
	// pass, so this counts the facts that were still pending when a whole page
	// of them consolidated nothing, and not every fact a call passed over.
	//
	// Those facts stay pending for the next pass. A model that assigns every
	// fact it is given leaves none.
	Unassigned int

	// Duplicates is how many facts an answer put under an observation that
	// already said what they say. The observation holds them, and its text did
	// not change.
	//
	// Restored is how many facts went back to the pending set because the
	// observation that held them was merged away, split, or written again, and
	// no text written in its place states them. A later batch of the same pass
	// reads them again.
	Duplicates int
	Restored   int

	// Failed is how many facts an answer named actions for that could not be
	// made: an edit whose anchor the text does not hold, or an action on an
	// observation that another fact opened and then lost. Nothing of theirs
	// was written and they are still pending, so a later batch of the same
	// pass reads them again.
	Failed int

	// Split is how many observations a split call took apart. An observation
	// reaches that call by growing past the budget it was given, and a call
	// that decides the observation is one thing fills the budget again.
	Split int

	// Created, Updated and Deleted count the observations that the pass wrote,
	// and Merged counts the near duplicates that a second call folded into an
	// observation that was already there.
	Created int
	Updated int
	Deleted int
	Merged  int

	// Batches is how many batches ran, and Calls how many calls the pass made
	// to the model. Calls is higher than Batches when a batch was split or a
	// near duplicate went to a second call.
	Batches int
	Calls   int

	// Waves is how many waves the pass ran, counting a wave of one batch.
	// OpenBatches is how many of Batches belong to the pass that opens
	// observations, and OpenFacts is how many facts those batches read, so
	// Batches less OpenBatches is what ran inside a wave. A wave of one batch
	// opens its observations in its own call, so a pass whose waves hold one
	// batch each leaves both at zero.
	//
	// WaveTime is how long the batches of the waves took, and OpenTime how long
	// the batches that open observations took. The batches of one wave run
	// together, so WaveTime is what the waves took and not what their batches
	// come to added up. The batches that open observations run one after
	// another, so OpenTime is the serial part of a wave.
	//
	// Two groups run together as well, and their times are added here, so a
	// total over more than one group is more than the clock.
	Waves       int
	OpenBatches int
	OpenFacts   int
	WaveTime    time.Duration
	OpenTime    time.Duration

	// ContendTime is how long the calls that decide a conflictGroup set took,
	// SplitTime how long the calls that ask whether an observation can be
	// split took, and EmbedTime how long the embeddings of a wave took. The
	// calls of each of those run together, so each is the time of that part of
	// a wave and not the time of its calls added up.
	ContendTime time.Duration
	SplitTime   time.Duration
	EmbedTime   time.Duration

	// Input is how many tokens the prompts of the pass came to and Cached how
	// many of those the service read from a cache. Output is how many tokens
	// the answers came to. A provider that reports none of this leaves them
	// zero.
	Input  int
	Cached int
	Output int

	// Tokens is what the batches came to, counting the new facts, the
	// observations and the facts under them of each. A batch that was split
	// counts its halves as well as itself.
	//
	// Oversized is how many of those batches went over the budget because the
	// first fact of the batch brought more than the budget allows on its own.
	// A batch is never cut short of the observations a fact matched, so this is
	// what a budget that is too low for the observations of one fact reads as.
	Tokens    int
	Oversized int

	// Rebuilt is how many observations the pass wrote again because they lost
	// a fact, and Archived how many of those it took away because no fact
	// remained under them.
	//
	// Stale is how many it could not write again. Those keep their mark, and
	// the next pass reads them.
	Rebuilt  int
	Archived int
	Stale    int

	// Scopes is how many scopes the passes of this read. A scope holds one
	// group for each scope tag value and class of its records, and a pass
	// reads one group.
	Scopes int
}

// A ConsolidationRun is what one pass over one consolidation group did, as the
// store recorded it.
//
// A pass writes one when it ends, whether it finished or stopped. An
// application reads them to see what its memory costs in calls, in tokens and
// in time, and how that moves as its content grows.
type ConsolidationRun struct {
	ID RunID

	// Scope, Tag and Class name the group the pass read.
	Scope ScopeID
	Tag   Tag
	Class Class

	Started  time.Time
	Finished time.Time

	// Error is what stopped the pass, and it is empty for a pass that
	// finished.
	Error string

	ConsolidationResult
}

// An ExtractionRun is what one unit of extraction work did, as the store
// recorded it: one batch of chunks, or one merge over the conflicts of a
// boundary between two batches.
type ExtractionRun struct {
	ID   RunID
	Kind RunKind

	// Started and Finished are when the work began and ended, and Error is
	// what stopped it. Error is empty for work that finished.
	Started  time.Time
	Finished time.Time
	Error    string

	ExtractionCounts
}

// A RunKind says which unit of extraction work a run is about.
type RunKind string

const (
	// RunBatch is one call over a run of chunks, with the chunks before it as
	// background.
	RunBatch RunKind = "batch"

	// RunMerge is one call over the conflicts of a boundary between two
	// batches.
	RunMerge RunKind = "merge"
)

// ExtractionCounts are the numbers of one unit of extraction work.
type ExtractionCounts struct {
	// Scopes is how many scopes the work wrote for, Chunks how many chunks a
	// batch read, and Background how many chunks before them it read with
	// those.
	Scopes     int
	Chunks     int
	Background int

	// Facts is how many facts the work found and Rows how many fact rows it
	// wrote, which is one for each pass of each fact. Conflicts is how many
	// claims it recorded as possible second versions, and Merged how many
	// facts a merge marked.
	Facts     int
	Rows      int
	Conflicts int
	Merged    int

	// Calls is how many calls the work made, and Input, Cached and Output are
	// the tokens those calls cost.
	Calls  int
	Input  int
	Cached int
	Output int
}

// A RunSort is what a list of runs is ordered by.
type RunSort int

// RunByTime orders runs by when each one started. Ascending, the zero order of
// a list, reads the oldest first, and Descending reads the newest first.
const RunByTime RunSort = iota

// A RunSearch is what a list of runs takes: where the page starts, how many
// runs it holds, what they are ordered by, and what narrows them.
//
// The search of the parameters matches nothing. A run holds numbers, and what
// an application reads them by is the scope, the kind and the stretch of time.
type RunSearch struct {
	page.Parameters[RunSort]

	// Scope narrows a list of consolidation runs to the passes of one scope,
	// and Kind narrows a list of extraction runs to one unit of work. Window
	// narrows either to the runs that started inside it.
	Scope  optional.Optional[ScopeID]
	Kind   optional.Optional[RunKind]
	Window TimeWindow
}

// ErrNoConsolidator reports a consolidation pass on an engine that has no model
// to run it with: one that was given no model provider, or whose provider
// answered with none. [WithModelProvider] supplies the provider.
var ErrNoConsolidator = errors.New("mnemonic: the engine has no consolidator")

// ErrPassFailed reports a consolidation pass that stopped before it read
// everything that was pending. [Engine.Consolidate] and
// [Engine.ConsolidateScope] return it wrapped, with the reason each pass
// recorded, and the result beside it holds what every pass committed before it
// stopped.
//
// A pass commits one batch at a time, so what a stopped pass wrote stays. The
// facts it did not read stay pending and its job stays in the queue, so the
// answer is usually to run again rather than to act on the error.
// [Engine.ConsolidationRuns] returns the record of each pass.
var ErrPassFailed = errors.New("mnemonic: a consolidation pass stopped")

// Consolidate builds observations from the facts that are pending in a
// partition, and returns what its passes did together.
//
// It queues a pass for every group of the partition that holds a fact no pass
// has read or an observation that lost one, waits for those passes to run, and
// adds up the record each of them wrote. A group is the records of one scope
// that hold one scope tag value and one class, and an observation belongs to
// one group. [Engine.ConsolidationRuns] returns those records one by one, for a
// caller that wants them by group. The passes run on the worker pool, so the
// groups of a partition consolidate beside each other and an engine that runs
// no work waits for the process that does.
//
// A scope that is not enabled gets no pass, and its pending facts and the
// observations it has to write again wait until it is enabled.
//
// A pass drains the pending set of its group: it reads the facts that
// consolidation has not read, puts each of them in front of the model beside
// the observations it matched, and writes what the model decides. A fact that
// no observation takes goes back to the model in a later batch of the same
// pass. The pass ends when no observation takes a fact of a whole page;
// [ConsolidationResult.Unassigned] counts what was left, and the next pass
// tries those facts again.
//
// The queue holds one consolidation job for a group. A group whose pass is
// already queued or already running takes no second one, and this waits for the
// pass that holds it. That pass reads the facts that were pending when it
// started, so a fact written since waits for the pass after it.
//
// A pass records what it did when it ends, whether it finished or stopped, and
// that record is what the wait waits for. A pass that stopped therefore comes
// back with the reason, and its job stays in the queue for the retry that the
// failure policy allows. This returns [ErrPassFailed] where any pass stopped,
// wrapping the reason each one recorded, and the result beside it holds what
// every pass committed.
//
// The call is cancellable. Cancelling it stops the wait and not the passes,
// which run to their end on the pool, and each of them commits its work one
// batch at a time.
//
// It returns [ErrNoConsolidator] when this engine has no model to run a pass
// with. [Engine.PlanConsolidation] queues the passes without waiting, which is
// what a process that leaves the work to another one calls.
func (e *Engine) Consolidate(ctx context.Context, p Partition) (*ConsolidationResult, error) {
	return e.consolidate(ctx, p, optional.Nil[store.ScopeID]())
}

// ConsolidateScope runs the passes over one scope of a partition and returns
// what they did together.
//
// It queues a pass for each group of the scope that holds work, waits for
// them, and reads what they recorded, in the way that [Engine.Consolidate]
// does for every scope of a partition. A scope that holds no pending fact and
// no observation that lost one is no error: nothing is queued, and the result
// holds nothing. A scope that is not enabled returns [ErrScopeDisabled].
//
// It returns [ErrPassFailed] where a pass stopped before it read everything
// that was pending.
func (e *Engine) ConsolidateScope(ctx context.Context, p Partition, id ScopeID) (*ConsolidationResult, error) {
	return e.consolidate(ctx, p, optional.Of(store.ScopeID(id)))
}

// consolidate queues the passes, waits for them, and adds up what they did.
func (e *Engine) consolidate(ctx context.Context, p Partition, only optional.Optional[store.ScopeID]) (*ConsolidationResult, error) {
	var out ConsolidationResult
	if e.models == nil {
		return &out, ErrNoConsolidator
	}
	started := time.Now()
	groups, err := e.queuePasses(ctx, p, only)
	if err != nil {
		return &out, err
	}
	runs, err := e.awaitPasses(ctx, p, started, groups)
	var stopped []error
	scopes := make(map[ScopeID]bool)
	for _, r := range runs {
		out.add(r.ConsolidationResult)
		scopes[r.Scope] = true
		if r.Error != "" {
			stopped = append(stopped, fmt.Errorf("scope %d, %s=%s, %s: %s",
				r.Scope, r.Tag.Key, r.Tag.Value, r.Class, r.Error))
		}
	}
	out.Scopes = len(scopes)
	if err != nil {
		return &out, err
	}
	// A pass records the reason it stopped rather than failing the wait, so
	// the reasons are read from the records and returned together. Without
	// this a call whose passes all stopped reads as a call that did nothing.
	if len(stopped) > 0 {
		return &out, fmt.Errorf("%w: %d of %d: %w", ErrPassFailed,
			len(stopped), len(runs), errors.Join(stopped...))
	}
	return &out, nil
}

// queuePasses writes the pass of every group of a partition that has something
// to read, and returns the groups it named. The store finds the groups and
// writes the jobs in its own statements.
//
// A scope that is not enabled has no pass written, and a call for that one
// scope returns [ErrScopeDisabled]. The queue holds one consolidation job for a
// group, so a group whose pass is already queued or already running takes no
// second one and comes back with the rest, and the wait below covers it.
func (e *Engine) queuePasses(ctx context.Context, p Partition, only optional.Optional[store.ScopeID]) ([]store.ConsolidationGroup, error) {
	var scope store.ScopeID
	if only.HasValue() {
		scope = only.Value()
	}
	var out []store.ConsolidationGroup
	err := e.store.Write(ctx, store.Partition(p), func(ctx context.Context, tx store.WriteTx) error {
		var err error
		out, err = tx.QueueConsolidation(ctx, scope)
		return err
	})
	return out, translate(err)
}

// awaitPasses waits for the passes of these groups and returns what each of
// them recorded.
//
// A pass records what it did when it ends, whether it finished or stopped, so
// the record is what says a pass is over. The wait ends when every group has
// one, and it ends early when the queue holds none of the work of their scopes
// any more: a pass whose job was abandoned, or whose scope was removed, records
// nothing and nothing else will.
func (e *Engine) awaitPasses(ctx context.Context, p Partition, started time.Time, groups []store.ConsolidationGroup) ([]ConsolidationRun, error) {
	if len(groups) == 0 {
		return nil, nil
	}
	want := make(map[store.ConsolidationGroup]bool, len(groups))
	var subjects []store.RecordRef
	named := make(map[store.ScopeID]bool)
	for _, g := range groups {
		want[g] = true
		if !named[g.Scope] {
			named[g.Scope] = true
			subjects = append(subjects, store.RecordRef{Type: store.RecordScope, ID: int64(g.Scope)})
		}
	}
	set := store.JobSet{Type: store.JobConsolidate, Subjects: subjects}

	for {
		runs, err := e.passesSince(ctx, p, started, want)
		if err != nil {
			return nil, err
		}
		if len(runs) == len(want) {
			return runs, nil
		}
		var left int
		err = e.store.Read(ctx, store.Partition(p), func(ctx context.Context, tx store.ReadTx) error {
			var err error
			left, err = tx.CountJobs(ctx, set)
			return err
		})
		if err != nil {
			return runs, fmt.Errorf("mnemonic: read the passes that are waiting: %w", err)
		}
		if left == 0 {
			return runs, nil
		}
		select {
		case <-ctx.Done():
			return runs, ctx.Err()
		case <-time.After(passPoll):
		}
	}
}

// passesSince returns the runs that these groups recorded at or after a time,
// the first of each group.
func (e *Engine) passesSince(ctx context.Context, p Partition, started time.Time, want map[store.ConsolidationGroup]bool) ([]ConsolidationRun, error) {
	var out []ConsolidationRun
	err := e.store.Read(ctx, store.Partition(p), func(ctx context.Context, tx store.ReadTx) error {
		cursor := ""
		seen := make(map[store.ConsolidationGroup]bool, len(want))
		for {
			var s store.RunSearch
			s.Cursor, s.Limit = cursor, runPage
			s.Window = store.TimeWindow{From: started}
			held, err := tx.ConsolidationRuns(ctx, s)
			if err != nil {
				return err
			}
			for _, r := range held.Records {
				g := store.ConsolidationGroup{Scope: r.Scope, Tag: r.Tag, Class: r.Class}
				if want[g] && !seen[g] {
					seen[g] = true
					out = append(out, consolidationRunOf(r))
				}
			}
			if held.Last || held.Cursor == "" {
				return nil
			}
			cursor = held.Cursor
		}
	})
	return out, translate(err)
}

// passPoll is how long a wait for a pass holds between two looks, and runPage
// how many records one read of them takes.
const (
	passPoll = 250 * time.Millisecond
	runPage  = 200
)

// consolidateWork runs the pass of one consolidation group that the queue
// holds.
//
// The job is the pass: the queue holds one for a group and one claimant holds
// that one, so this is where the rule that one pass of a group runs at a time
// is kept. A pass that ends with facts still pending leaves them for the next
// pass, which the planning queues when it next reads the set.
//
// The pass records what it did before the job leaves the queue, so a caller
// that waited for this job reads that record.
func (e *Engine) consolidateWork(ctx context.Context, w WorkItem) error {
	job := w.job
	if job.Subject.Type != store.RecordScope {
		return w.failed(ctx, WorkFailure{
			Err: fmt.Errorf("a pass reads a scope, and this job is for a %s", job.Subject.Type),
		})
	}
	if e.models == nil {
		return w.failed(ctx, WorkFailure{Unready: true, Err: ErrNoConsolidator})
	}
	group, err := jobs.DecodeConsolidate(job.Payload)
	if err != nil {
		return w.failed(ctx, WorkFailure{Err: err})
	}
	// A pass commits one batch at a time, long before Done takes its job out of
	// the queue, so every one of those commits writes through the store the
	// claimant fences.
	pass := e.consolidation.WithStore(w.claim.FencedStore())
	if _, err := pass.RunGroup(ctx, job.Partition, store.ConsolidationGroup{
		Scope: store.ScopeID(job.Subject.ID),
		Tag:   group.Tag,
		Class: group.Class,
	}); err != nil {
		return w.failed(ctx, WorkFailure{Err: err})
	}
	return w.claim.Done(ctx, job, func(context.Context, store.WriteTx) error { return nil })
}

// consolidationRunOf turns a record the store holds into what a caller reads.
func consolidationRunOf(r store.ConsolidationRun) ConsolidationRun {
	return ConsolidationRun{
		ID:       RunID(r.ID),
		Scope:    ScopeID(r.Scope),
		Tag:      tagOf(r.Tag),
		Class:    Class(r.Class),
		Started:  r.Started,
		Finished: r.Finished,
		Error:    r.Error,
		ConsolidationResult: ConsolidationResult{
			Facts:      r.Facts,
			Refused:    r.Refused,
			Unassigned: r.Unassigned,
			Duplicates: r.Duplicates,
			Restored:   r.Restored,
			Failed:     r.Failed,

			Rebuilt:  r.Rebuilt,
			Archived: r.Archived,
			Stale:    r.Stale,

			Created: r.Created,
			Updated: r.Updated,
			Deleted: r.Deleted,
			Merged:  r.Merged,
			Split:   r.Split,

			Batches:     r.Batches,
			Calls:       r.Calls,
			Waves:       r.Waves,
			OpenBatches: r.OpenBatches,
			OpenFacts:   r.OpenFacts,
			Oversized:   r.Oversized,

			WaveTime:    r.WaveTime,
			OpenTime:    r.OpenTime,
			ContendTime: r.ContendTime,
			SplitTime:   r.SplitTime,
			EmbedTime:   r.EmbedTime,

			Input:  r.Input,
			Cached: r.Cached,
			Output: r.Output,
			Tokens: r.Tokens,
		},
	}
}

// ConsolidationRuns returns one page of what the passes of a partition did.
//
// A pass writes one record for the group it reads, and a store keeps the
// newest of them for each group. An application reads them to see what its
// memory costs in calls, in tokens and in time.
func (e *Engine) ConsolidationRuns(ctx context.Context, p Partition, s RunSearch) (page.Set[ConsolidationRun], error) {
	var out page.Set[ConsolidationRun]
	err := e.store.Read(ctx, store.Partition(p), func(ctx context.Context, tx store.ReadTx) error {
		held, err := tx.ConsolidationRuns(ctx, s.toStore())
		out = setOf(held, consolidationRunOf)
		return err
	})
	return out, translate(err)
}

// CountConsolidationRuns returns how many passes of a partition the search
// matches, over every page.
func (e *Engine) CountConsolidationRuns(ctx context.Context, p Partition, s RunSearch) (int, error) {
	var out int
	err := e.store.Read(ctx, store.Partition(p), func(ctx context.Context, tx store.ReadTx) error {
		var err error
		out, err = tx.CountConsolidationRuns(ctx, s.toStore())
		return err
	})
	return out, translate(err)
}

// ExtractionRuns returns one page of what the extraction work of a partition
// did: one record for each batch of chunks, and one for each merge over the
// conflicts of a boundary.
func (e *Engine) ExtractionRuns(ctx context.Context, p Partition, s RunSearch) (page.Set[ExtractionRun], error) {
	var out page.Set[ExtractionRun]
	err := e.store.Read(ctx, store.Partition(p), func(ctx context.Context, tx store.ReadTx) error {
		held, err := tx.ExtractionRuns(ctx, s.toStore())
		out = setOf(held, extractionRunOf)
		return err
	})
	return out, translate(err)
}

// CountExtractionRuns returns how many units of extraction work the search
// matches, over every page.
func (e *Engine) CountExtractionRuns(ctx context.Context, p Partition, s RunSearch) (int, error) {
	var out int
	err := e.store.Read(ctx, store.Partition(p), func(ctx context.Context, tx store.ReadTx) error {
		var err error
		out, err = tx.CountExtractionRuns(ctx, s.toStore())
		return err
	})
	return out, translate(err)
}

// add gathers what one pass did into the total of a call.
func (c *ConsolidationResult) add(o ConsolidationResult) {
	c.Facts += o.Facts
	c.Refused += o.Refused
	c.Unassigned += o.Unassigned
	c.Duplicates += o.Duplicates
	c.Restored += o.Restored
	c.Failed += o.Failed
	c.Rebuilt += o.Rebuilt
	c.Archived += o.Archived
	c.Stale += o.Stale
	c.Created += o.Created
	c.Updated += o.Updated
	c.Deleted += o.Deleted
	c.Merged += o.Merged
	c.Split += o.Split
	c.Batches += o.Batches
	c.Calls += o.Calls
	c.Waves += o.Waves
	c.OpenBatches += o.OpenBatches
	c.OpenFacts += o.OpenFacts
	c.Oversized += o.Oversized
	c.WaveTime += o.WaveTime
	c.OpenTime += o.OpenTime
	c.ContendTime += o.ContendTime
	c.SplitTime += o.SplitTime
	c.EmbedTime += o.EmbedTime
	c.Input += o.Input
	c.Cached += o.Cached
	c.Output += o.Output
	c.Tokens += o.Tokens
}

// extractionRunOf turns a run the store recorded into what a caller reads.
func extractionRunOf(r store.ExtractionRun) ExtractionRun {
	return ExtractionRun{
		ID:               RunID(r.ID),
		Kind:             RunKind(r.Kind),
		Started:          r.Started,
		Finished:         r.Finished,
		Error:            r.Error,
		ExtractionCounts: ExtractionCounts(r.ExtractionCounts),
	}
}

// toStore turns a search into what the store reads.
func (s RunSearch) toStore() store.RunSearch {
	return store.RunSearch{
		Parameters: parametersOf[store.RunSort](s.Parameters),
		Scope:      optionalOf(s.Scope, func(id ScopeID) store.ScopeID { return store.ScopeID(id) }),
		Kind:       optionalOf(s.Kind, func(k RunKind) store.RunKind { return store.RunKind(k) }),
		Window:     storeWindow(s.Window),
	}
}
