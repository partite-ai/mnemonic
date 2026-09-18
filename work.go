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

// DefaultWorkers is the number of pieces of work an engine runs at one time.
const DefaultWorkers = 4

// workPollInterval is how long the dispatcher of an engine waits before it asks
// for work again, once it has found none.
const workPollInterval = 2 * time.Second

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

	// WorkTypePlanExtraction packs the chunks that wait for extraction into
	// batches and writes the work that reads each one. It also turns the
	// conflicts that are ready into merge work.
	//
	// It is periodic work: a schedule says when it runs, and one process runs
	// it at a time. It calls no model, so every process can run it, and
	// [Engine.PlanExtraction] is the same work on demand.
	WorkTypePlanExtraction WorkType = "plan_extraction"

	// WorkTypePlanConsolidation finds the scopes that hold a fact no pass has read
	// and queues one pass for each. It is periodic work, and it calls no
	// model. [Engine.PlanConsolidation] is the same work on demand.
	WorkTypePlanConsolidation WorkType = "plan_consolidation"
)

// periodic reports whether a kind of work runs on a schedule rather than from
// the queue.
func (t WorkType) periodic() bool {
	return t == WorkTypePlanExtraction || t == WorkTypePlanConsolidation
}

// requeueable reports whether work that is abandoned for this failure goes to
// the failed list, where an application can put it back in the queue. Work
// that does not is removed from the queue, and the store brings it back.
//
// A consolidation pass never does. It holds no records: the facts and the
// observations it reads stay in the store whatever becomes of its job, so the
// next sweep queues a pass over the group again, and a pass put back by hand
// would be a second one.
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

// A WorkFilter narrows what a dispatcher takes. Its zero value takes every kind
// of work the engine can run, from every partition.
type WorkFilter struct {
	// Types are the kinds of work to take. An empty Types takes every kind the
	// engine can run, and a kind the engine cannot run is taken by no filter.
	Types []WorkType

	// Partitions are the partitions to take work from. An empty Partitions
	// takes work from every partition.
	Partitions []Partition
}

// runs reports whether a filter takes work of one kind. A filter that names no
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
	// Periodic work belongs to no partition, and its Partition is empty.
	Type      WorkType
	Partition Partition

	// Attempts is the count of times this work was returned to the queue
	// before now. For periodic work it is the count of runs before this one
	// that failed in a row.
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
// kept: its facts and its observations stay in the store, so the next sweep
// queues the pass again while its group holds work. Extraction and the merge
// that follows it are kept only when a model refused them. On any other
// failure their records return to the set they were planned from, and a
// planner writes the work again.
//
// Periodic work is never abandoned. Its schedule is what runs it, and without
// the schedule no planning would run again, so an abandon makes it wait for
// its next tick.
func AbandonWork() WorkAction { return WorkAction{abandon: true} }

// A WorkFailurePolicy decides what becomes of work that did not finish.
//
// Mnemonic calls it for every failure and does what it returns, for queued work
// and for a run of periodic work alike. [AbandonWork] gives the one exception:
// periodic work is never abandoned. An application that replaces it takes on
// both the decision and the reporting: the policy mnemonic supplies also writes
// a line to [slog.Default].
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

// A WorkQueue hands out the work that is waiting.
type WorkQueue interface {
	// TakeWork takes up to n pieces of work that match the filter. It returns
	// fewer when fewer are waiting, and none when nothing is. A call that
	// returns an error takes nothing.
	//
	// It takes only the kinds of work this engine can run: the kinds it holds
	// a provider for, and the planning whose schedule it runs. Work of any
	// other kind stays in the queue for a process that can run it, and no
	// failure policy delays it.
	//
	// Work that is taken is held by this engine until it runs or the engine
	// closes, so a dispatcher should ask for no more than it can run.
	//
	// It returns [ErrClosed] once the engine is closing. A dispatcher then
	// takes no more work, runs or releases the work it holds, and returns.
	TakeWork(ctx context.Context, n int, f WorkFilter) ([]WorkItem, error)
}

// A WorkDispatcher runs the work of an engine. It takes work from the queue,
// runs it, and returns when [WorkQueue.TakeWork] returns [ErrClosed] or when ctx
// ends.
//
// [Engine.Close] waits for it to return. A graceful close ends ctx only after
// the work the dispatcher took has run, so a dispatcher that returns on
// [ErrClosed] waits for its work first.
//
// An engine supplies one that runs a number of pieces of work at a time.
// [WithWorkDispatcher] replaces it, which is how an application decides where
// its background work runs and what it runs there.
type WorkDispatcher func(ctx context.Context, q WorkQueue)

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

	// job is the work the queue holds, and schedule is the periodic work.
	// One of the two is set.
	job      store.Job
	schedule store.Schedule

	// held counts this work among the work of the queue that a dispatcher
	// holds, and settle marks it done one time when it runs or is released.
	held   *sync.WaitGroup
	settle *sync.Once
}

// finish marks this work as no longer held by a dispatcher.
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
func (w WorkItem) Run(ctx context.Context) error {
	defer w.finish()
	if w.engine.aborted() {
		return nil
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	defer context.AfterFunc(w.engine.aborting, stop)()
	err := w.run(ctx)
	if w.engine.aborted() {
		return nil
	}
	return err
}

// run does the work of its type.
func (w WorkItem) run(ctx context.Context) error {
	switch w.Type {
	case WorkTypeEmbed:
		return w.engine.embed(ctx, w)
	case WorkTypeExtract:
		return w.engine.extractWork(ctx, w)
	case WorkTypeMergeFacts:
		return w.engine.mergeWork(ctx, w)
	case WorkTypeConsolidate:
		return w.engine.consolidateWork(ctx, w)
	case WorkTypePlanExtraction, WorkTypePlanConsolidation:
		return w.engine.sweep(ctx, w)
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
		// it back, so the failed list holds no copy of it.
		return w.claim.Done(ctx, w.job, func(context.Context, store.WriteTx) error { return nil })
	case action.abandon:
		return w.claim.Abandon(ctx, w.job, f.Err.Error())
	default:
		return w.claim.Retry(ctx, w.job, f.Err.Error(), time.Now().Add(action.after))
	}
}

// Release gives work back to the queue without running it. A dispatcher that
// stops calls it for the work it holds and has not run.
//
// Nothing ran, so nothing is recorded: a job keeps its attempts and its last
// failure, and periodic work stays due. The next claim takes either as it was.
func (w WorkItem) Release(ctx context.Context) error {
	defer w.finish()
	if w.engine.aborted() {
		// The close released the claim already.
		return nil
	}
	if w.Type.periodic() {
		return w.claim.ReleaseSchedule(ctx, w.schedule)
	}
	return w.claim.Release(ctx, w.job)
}

// runnable returns the kinds of work this engine can run: the kinds it holds a
// provider for, and the planning whose schedule it runs. One model provider
// serves every call to a model, so an engine that holds one runs every kind of
// work that calls one.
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
	// The planning of work calls no model, so a process runs it whatever
	// providers it holds, and the batches it writes are claimed by the
	// processes that can read them. A process whose schedules are off runs
	// neither, because the application drives them itself.
	if q.engine.extractSweep.Every > 0 {
		out = append(out, WorkTypePlanExtraction)
	}
	if q.engine.consolidateSweep.Every > 0 {
		out = append(out, WorkTypePlanConsolidation)
	}
	return out
}

// workQueue is the engine's own WorkQueue. It opens a claimant the first time
// it is asked for work, so an engine whose dispatcher takes none opens none.
type workQueue struct {
	engine *Engine

	// mu guards the claimant and whether the queue is closed. A claim holds
	// it, so a close waits for a claim in flight and no claim starts after it.
	mu     sync.Mutex
	claim  store.Claimant
	closed bool

	// held counts the work that a dispatcher took and has not run or released.
	held sync.WaitGroup
}

// claimant returns the claimant of the queue, and opens it the first time. The
// caller holds mu.
func (q *workQueue) claimant(ctx context.Context) (store.Claimant, error) {
	if q.claim == nil {
		// A process declares the periodic work it runs the first time it asks
		// for work, so a process that reads and writes and runs none of it
		// writes no schedule.
		//
		// The schedules are written before the claimant opens. An open
		// claimant owns the queue, so one that opened ahead of a declare that
		// failed would own it with no process to run its work.
		if err := q.engine.declareSchedules(ctx); err != nil {
			return nil, err
		}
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

func (q *workQueue) TakeWork(ctx context.Context, n int, f WorkFilter) ([]WorkItem, error) {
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
	// The periodic work comes first: it is what plans the batches and the
	// passes that the jobs are, and a tick that arrives while a run is in
	// flight finds the schedule held and passes. The claim takes both in one
	// transaction, so a claim that fails holds nothing.
	filter := f.toStore()
	for _, t := range []WorkType{WorkTypePlanExtraction, WorkTypePlanConsolidation} {
		if f.runs(t) && q.engine.sweeps(t) {
			filter.Schedules = append(filter.Schedules, string(t))
		}
	}
	schedules, jobs, err := claim.Claim(ctx, filter, n)
	if err != nil {
		return nil, translate(err)
	}
	items := make([]WorkItem, 0, len(schedules)+len(jobs))
	for _, s := range schedules {
		items = append(items, WorkItem{
			Type: WorkType(s.Name), engine: q.engine, claim: claim, schedule: s,
		})
	}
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

// dispatcher returns the dispatcher that an engine runs when the application
// supplies none. It keeps a fixed number of pieces of work in flight, and it
// asks for no more than the number of places that are free.
func dispatcher(workers int) WorkDispatcher {
	return func(ctx context.Context, q WorkQueue) {
		free := make(chan struct{}, workers)
		for range workers {
			free <- struct{}{}
		}
		var running sync.WaitGroup
		defer running.Wait()

		give := func(n int) {
			for range n {
				free <- struct{}{}
			}
		}
		for {
			// Wait for one place, then take every other place that is free.
			select {
			case <-ctx.Done():
				return
			case <-free:
			}
			places := 1
		drain:
			for places < workers {
				select {
				case <-free:
					places++
				default:
					break drain
				}
			}

			items, err := q.TakeWork(ctx, places, WorkFilter{})
			if errors.Is(err, ErrClosed) {
				// The engine is closing, and the work in flight is what is
				// left to wait for.
				return
			}
			if err != nil && ctx.Err() == nil {
				// A claim that fails takes nothing, so there is no work to
				// decide about.
				slog.Default().ErrorContext(ctx, "mnemonic could not take work",
					slog.Any("error", err))
			}
			if err != nil || len(items) == 0 {
				give(places)
				select {
				case <-ctx.Done():
					return
				case <-time.After(workPollInterval):
				}
				continue
			}
			give(places - len(items))
			for _, item := range items {
				running.Add(1)
				go func() {
					defer running.Done()
					defer give(1)
					if err := item.Run(ctx); err != nil && ctx.Err() == nil {
						slog.Default().ErrorContext(ctx, "mnemonic could not answer for work",
							slog.String("work", string(item.Type)),
							slog.Any("error", err))
					}
				}()
			}
		}
	}
}
