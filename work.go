package mnemonic

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/partite-ai/mnemonic/provider"
	"github.com/partite-ai/mnemonic/store"
)

// DefaultEmbedRequests is how many embedding requests an engine keeps in flight
// for one partition. A batcher gathers the texts that arrive together into one
// request, and this bounds how many of those requests run at a time.
//
// It is not a count of workers. An engine runs no work of its own; how much
// runs at a time is up to the application.
const DefaultEmbedRequests = 4

// A WorkType names a kind of work that an engine runs.
type WorkType string

const (
	// WorkTypeExtract reads one batch of chunks and writes the facts they hold.
	WorkTypeExtract WorkType = "extract"

	// WorkTypeEmbed writes the embedding of one record.
	WorkTypeEmbed WorkType = "embed"

	// WorkTypeMergeFacts reads the facts of one boundary between two batches and
	// marks the ones that another fact replaces. A batch records a conflict
	// when a fact it wrote came from a chunk before it, and the planning of
	// extraction turns the conflicts that are ready into this work.
	WorkTypeMergeFacts WorkType = "merge_facts"

	// WorkTypeConsolidate runs a consolidation pass over one group of a scope: the
	// records of the scope that hold one scope tag value and one class.
	// The planning below queues it, and an engine runs it only when
	// [WithModelProvider] gave it a model provider.
	WorkTypeConsolidate WorkType = "consolidate"
)

// requeueable reports whether work that is abandoned for this failure goes to
// the failed list, where an application can put it back in the queue. Work
// that does not is removed from the queue, and the store brings it back.
//
// A consolidation pass never does. It has no records: the facts and the
// observations it reads stay in the store whatever becomes of its job, so the
// next planning run queues a pass over the group again, and a pass put back by
// hand would be a second one.
//
// [WorkTypeExtract] and [WorkTypeMergeFacts] do when a model refused them, and
// at no other time. Work a model refused takes its records out of the set it
// was planned from, because a refusal stands however many times the work runs.
// No planner writes it again, and the job names the records it read, so
// putting it back in the queue is what runs them. Work that failed for any
// other reason leaves its records in the set, a planner writes that work
// again, and a job put back by hand would read the same content a second time.
//
// Every other kind does.
func (f WorkFailure) requeueable() bool {
	switch f.Type {
	case WorkTypeConsolidate:
		return false
	case WorkTypeExtract, WorkTypeMergeFacts:
		return f.Refused
	}
	return true
}

// A WorkFilter narrows what a call for work takes. Its zero value accepts every
// kind of work, from every partition.
type WorkFilter struct {
	// Types are the kinds of work to take. An empty Types takes every kind the
	// engine can run, and a kind the engine cannot run is taken by no filter.
	Types []WorkType

	// Partitions are the partitions to take work from. An empty Partitions
	// takes work from every partition.
	Partitions []Partition
}

// runs reports whether a filter takes work of one kind. A filter that has no
// kind takes every kind.
func (f WorkFilter) runs(t WorkType) bool {
	if len(f.Types) == 0 {
		return true
	}
	return slices.Contains(f.Types, t)
}

func (f WorkFilter) toStore() store.ClaimFilter {
	out := store.ClaimFilter{}
	for _, t := range f.Types {
		out.Types = append(out.Types, store.JobType(t))
	}
	for _, p := range f.Partitions {
		out.Partitions = append(out.Partitions, store.Partition(p))
	}
	return out
}

// A WorkFailure is a piece of work that did not finish, and why.
type WorkFailure struct {
	// Type is the kind of work, and Partition is the partition it belongs to.
	Type      WorkType
	Partition Partition

	// Attempts is the count of times this work was returned to the queue
	// before now.
	Attempts int

	// Refused is true when a model or its provider would not accept the
	// content. Running the work again gives the same result.
	Refused bool

	// Unready is true when this process cannot run this work at all, such as
	// embedding with no embedder. Another process may be able to.
	Unready bool

	Err error
}

// A WorkAction decides what becomes of work that failed. [RetryAfter] and
// [AbandonWork] are the two possibilities.
type WorkAction struct {
	abandon bool
	after   time.Duration
}

// RetryAfter returns the work to the queue, and holds it back for a time. A
// zero duration lets it run again at once.
func RetryAfter(d time.Duration) WorkAction { return WorkAction{after: d} }

// AbandonWork takes the work out of the queue for good, and keeps it for
// [Engine] to hand back to an operator. Work that cannot succeed however many
// times it runs belongs here.
//
// Work that the store brings back is not kept. A consolidation pass is never
// kept: its facts and its observations stay in the store, so the next planning
// run queues the pass again while its group holds work. Extraction and the
// merge that follows it are kept only when a model refused them. On any other
// failure their records return to the set they were planned from, and a
// planner writes the work again.
func AbandonWork() WorkAction { return WorkAction{abandon: true} }

// A WorkFailurePolicy decides what becomes of work that did not finish.
//
// Mnemonic calls it for every failure and does what it returns. An application
// that replaces it takes on both the decision and the reporting: the policy
// mnemonic supplies also writes a line to [slog.Default].
type WorkFailurePolicy func(ctx context.Context, f WorkFailure) WorkAction

// defaultWorkFailurePolicy sets aside what a model refused, waits a minute for
// work this process cannot run, and backs off from everything else.
func defaultWorkFailurePolicy(ctx context.Context, f WorkFailure) WorkAction {
	slog.Default().ErrorContext(ctx, "mnemonic could not finish work",
		slog.String("work", string(f.Type)),
		slog.String("partition", string(f.Partition)),
		slog.Int("attempts", f.Attempts),
		slog.Any("error", f.Err))

	switch {
	case f.Refused:
		return AbandonWork()
	case f.Unready:
		return RetryAfter(retryUnready)
	default:
		return RetryAfter(backoff(f.Attempts))
	}
}

// backoff grows the wait with the attempts, up to a ceiling. Work is never
// abandoned for failing too often, because a long-running fault may still
// pass. The count of attempts records how long it has lasted.
func backoff(attempts int) time.Duration {
	wait := retryFailed << min(attempts, 8)
	return min(wait, maxRetryWait)
}

// How long work waits before a claimant takes it again.
const (
	// retryUnready is for work that this process cannot run at all, such as
	// embedding without an embedder. Another process may be able to.
	retryUnready = time.Minute

	// retryFailed is the first wait after a fault that may pass, and it
	// doubles with each attempt.
	retryFailed = 30 * time.Second

	// maxRetryWait is as far as that doubling goes.
	maxRetryWait = 10 * time.Minute
)

// A WorkItem is one piece of work that an engine holds.
type WorkItem struct {
	Type      WorkType
	Partition Partition

	engine *Engine
	claim  store.Claimant

	// job is the work the queue holds.
	job store.Job

	// held counts this work among what the engine has handed out. settle marks
	// it done once, when it runs or is released.
	held   *sync.WaitGroup
	settle *sync.Once
}

// finish marks this work as no longer held by the engine.
func (w WorkItem) finish() {
	if w.settle != nil {
		w.settle.Do(w.held.Done)
	}
}

// Run does the work and takes it out of the queue.
//
// Work that commits before it finishes writes through the store its claimant
// fences, so work that a newer claimant has taken over writes nothing behind
// it. Embedding and counting write only the commit that takes their job out
// of the queue, which the claim already guards.
//
// Work that fails is not reported as an error here. The failure policy of the
// engine decides what becomes of it, and Run returns an error only when it
// cannot carry that decision out.
//
// A close that does not wait for the work ends it, and Run then returns nil:
// the close released the claim, and the work waits in the queue for the next
// claim.
//
// Call this outside a transaction of your own. Extraction and consolidation
// read on several goroutines at once, and a store transaction is safe for one
// goroutine, so a store that joins the transaction of its application would be
// written on from several goroutines at once here.
func (w WorkItem) Run(ctx context.Context, scopes []Scope) error {
	defer w.finish()
	if w.engine.aborted() {
		return nil
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	defer context.AfterFunc(w.engine.aborting, stop)()
	held, err := storeScopes(scopes)
	if err != nil {
		return err
	}
	err = w.run(ctx, held)
	if w.engine.aborted() {
		return nil
	}
	return err
}

// run does the work of its type.
func (w WorkItem) run(ctx context.Context, scopes []store.Scope) error {
	switch w.Type {
	case WorkTypeEmbed:
		return w.engine.embed(ctx, w)
	case WorkTypeExtract:
		return w.engine.extractWork(ctx, w, scopes)
	case WorkTypeMergeFacts:
		return w.engine.mergeWork(ctx, w, scopes)
	case WorkTypeConsolidate:
		return w.engine.consolidateWork(ctx, w, scopes)
	default:
		return w.failed(ctx, WorkFailure{
			Unready: true,
			Err:     errors.New("no handler for this work"),
		})
	}
}

// failed asks the policy of the engine what becomes of this work, and does it.
//
// Work that a close ended did not fail. The close releases its claim, so the
// policy is not asked and the work is left as it was.
func (w WorkItem) failed(ctx context.Context, f WorkFailure) error {
	if w.engine.aborted() {
		return nil
	}
	f.Type, f.Partition, f.Attempts = w.Type, w.Partition, w.job.Attempts
	if f.Err == nil {
		f.Err = errors.New("work failed for a reason that was not given")
	}
	f.Refused = f.Refused || provider.Refused(f.Err)

	switch action := w.engine.policy(ctx, f); {
	case action.abandon && !f.requeueable():
		// Nothing would put this work back in the queue, and the store brings
		// it back, so the failed list has no copy of it.
		return w.claim.Done(ctx, w.job, func(context.Context, store.WriteTx) error { return nil })
	case action.abandon:
		return w.claim.Abandon(ctx, w.job, f.Err.Error())
	default:
		return w.claim.Retry(ctx, w.job, f.Err.Error(), time.Now().Add(action.after))
	}
}

// Fail reports that this work could not run, and lets the failure policy of the
// engine decide what becomes of it: a wait before it is claimed again, or the
// failed list.
//
// Use it when the application could not get what the work needed, such as the
// configuration of its partition. [WorkItem.Run] already does this for work
// that failed while it ran.
func (w WorkItem) Fail(ctx context.Context, err error) error {
	defer w.finish()
	return w.failed(ctx, WorkFailure{Err: err})
}

// Release gives work back to the queue without running it. A loop that stops
// calls it for the work it holds and has not run.
//
// Nothing ran, so nothing is recorded: the job keeps its attempts and its last
// failure, and the next claim takes it as it was.
func (w WorkItem) Release(ctx context.Context) error {
	defer w.finish()
	if w.engine.aborted() {
		// The close released the claim already.
		return nil
	}
	return w.claim.Release(ctx, w.job)
}

// runnable returns the kinds of work this engine can run: the kinds it holds a
// provider for. One model provider serves every call to a model, so an engine
// that holds one runs every kind of work that calls one.
func (q *workQueue) runnable() []WorkType {
	var out []WorkType
	if q.engine.models != nil {
		out = append(out, WorkTypeExtract)
		out = append(out, WorkTypeMergeFacts)
	}
	if q.engine.embedders != nil {
		out = append(out, WorkTypeEmbed)
	}
	if q.engine.models != nil {
		out = append(out, WorkTypeConsolidate)
	}
	return out
}

// workQueue holds the claim of an engine. It opens a claimant the first time it
// is asked for work, so an engine that is never asked opens none.
type workQueue struct {
	engine *Engine

	// mu guards the claimant and whether the queue is closed. A claim holds
	// it, so a close waits for a claim in flight and no claim starts after it.
	mu     sync.Mutex
	claim  store.Claimant
	closed bool

	// held counts the work that a caller took and has not run or released.
	held sync.WaitGroup
}

// claimant returns the claimant of the queue, and opens it the first time. The
// caller holds mu.
func (q *workQueue) claimant(ctx context.Context) (store.Claimant, error) {
	if q.claim == nil {
		c, err := q.engine.store.Claimant(ctx)
		if err != nil {
			return nil, fmt.Errorf("open claimant: %w", err)
		}
		q.claim = c
	}
	return q.claim, nil
}

// shut closes the queue to new work. A claim in flight ends first.
func (q *workQueue) shut() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.closed = true
}

// close releases the claims of the queue. It does nothing if no claimant was
// ever opened.
func (q *workQueue) close(ctx context.Context) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.claim == nil {
		return nil
	}
	claim := q.claim
	q.claim = nil
	return claim.Close(ctx)
}

// TakeWork takes up to n pieces of work that match the filter. It returns fewer
// when fewer are waiting, and none when nothing is. A call that returns an
// error takes nothing.
//
// It takes only the kinds of work this engine can run, which are the kinds it
// holds a provider for. Work of any other kind stays in the queue for a process
// that can run it.
//
// Work that is taken is held by this engine until it runs or the engine closes,
// so a caller should ask for no more than it can run. It returns [ErrClosed]
// once the engine is closing.
//
// An engine runs no work of its own. This is how an application drives it: take
// work, run each piece, and ask again.
//
// Call this outside a transaction of your own. The first call opens the
// claimant of this engine, and a claim has to commit on its own before another
// process can see it.
func (e *Engine) TakeWork(ctx context.Context, n int, f WorkFilter) ([]WorkItem, error) {
	return e.queue.takeWork(ctx, n, f)
}

// A WaitingPartition is a partition that has work ready to be taken.
type WaitingPartition struct {
	Partition Partition

	// Position orders the partitions. A partition has one position for as
	// long as it exists.
	Position int64
}

// WaitingPartitions returns up to limit partitions that have work of the kinds
// in types ready to be taken, in the order of their position, after the
// position given. An empty types means every kind this engine can run. Work of
// a kind it cannot run is never returned.
//
// An application uses it to choose which partitions to take work from, by
// passing them in [WorkFilter.Partitions], for example to share its workers
// fairly between groups of partitions. A loop that passes back the last
// position it read, and starts again from zero when a list comes back short,
// goes round every partition in turn.
//
// Another process can take the work before the caller does, so a partition in
// the list may have none left.
func (e *Engine) WaitingPartitions(ctx context.Context, types []WorkType, after int64, limit int) ([]WaitingPartition, error) {
	var kinds []store.JobType
	for _, t := range e.queue.runnable() {
		if len(types) == 0 || slices.Contains(types, t) {
			kinds = append(kinds, store.JobType(t))
		}
	}
	if len(kinds) == 0 {
		return nil, nil
	}
	var out []WaitingPartition
	err := e.store.ReadSystem(ctx, func(ctx context.Context, tx store.SystemReadTx) error {
		waiting, err := tx.WaitingPartitions(ctx, kinds, time.Now(), after, limit)
		if err != nil {
			return err
		}
		out = make([]WaitingPartition, len(waiting))
		for i, w := range waiting {
			out[i] = WaitingPartition{Partition: Partition(w.Partition), Position: w.Position}
		}
		return nil
	})
	return out, translate(err)
}

func (q *workQueue) takeWork(ctx context.Context, n int, f WorkFilter) ([]WorkItem, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return nil, ErrClosed
	}

	// A kind the engine cannot run would come back as a failure, and a policy
	// that delays it would hold it away from a process that can.
	var types []WorkType
	for _, t := range q.runnable() {
		if f.runs(t) {
			types = append(types, t)
		}
	}
	if len(types) == 0 {
		return nil, nil
	}
	f.Types = types

	claim, err := q.claimant(ctx)
	if err != nil {
		return nil, err
	}
	jobs, err := claim.Claim(ctx, f.toStore(), n)
	if errors.Is(err, store.ErrClaimLost) {
		// The store forgot this claimant, as a PostgreSQL store does when the
		// connection that held its lock closes. Open another and claim again.
		// Work the old claimant handed out is back in the queue, and its writes
		// fail with ErrClaimLost.
		q.claim = nil
		claim.Close(ctx)
		if claim, err = q.claimant(ctx); err != nil {
			return nil, err
		}
		jobs, err = claim.Claim(ctx, f.toStore(), n)
	}
	if err != nil {
		return nil, translate(err)
	}
	items := make([]WorkItem, 0, len(jobs))
	for _, j := range jobs {
		items = append(items, WorkItem{
			Type:      WorkType(j.Type),
			Partition: Partition(j.Partition),
			engine:    q.engine,
			claim:     claim,
			job:       j,
		})
	}
	// A graceful close waits for each of these to run or to be released.
	q.held.Add(len(items))
	for i := range items {
		items[i].held, items[i].settle = &q.held, new(sync.Once)
	}
	return items, nil
}
