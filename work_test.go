package mnemonic

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/partite-ai/mnemonic/provider"
	"github.com/partite-ai/mnemonic/provider/model"
	"github.com/partite-ai/mnemonic/store"
)

// fakeClaimant hands out a fixed set of jobs and records what was asked of it.
type fakeClaimant struct {
	store *fakeStore

	mu        sync.Mutex
	waiting   []store.Job
	asks      []int
	retried   []store.JobID
	released  []store.JobID
	done      []store.JobID
	abandoned []store.JobID
	reasons   []string
	closed    bool

	retryErr  error
	notBefore time.Time

	// lost makes every claim fail as the claim of a claimant the store forgot.
	lost bool

	// total is how many jobs the claimant hands out, and drained closes once
	// each of them has been answered.
	total   int
	drained chan struct{}
	once    sync.Once
}

func newClaimant(jobs ...store.Job) *fakeClaimant {
	return &fakeClaimant{waiting: jobs, total: len(jobs), drained: make(chan struct{})}
}

// settle closes drained once every job has been answered. The caller holds the
// lock.
func (c *fakeClaimant) settle() {
	if len(c.retried)+len(c.released)+len(c.done)+len(c.abandoned) >= c.total {
		c.once.Do(func() { close(c.drained) })
	}
}

// Claim hands out the work these tests put in the queue, oldest first.
func (c *fakeClaimant) Claim(_ context.Context, _ store.ClaimFilter, n int) ([]store.Job, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.asks = append(c.asks, n)
	if c.lost {
		return nil, store.ErrClaimLost
	}
	if len(c.waiting) == 0 {
		return nil, nil
	}
	out := c.waiting
	if len(out) > n {
		out = out[:n]
	}
	c.waiting = c.waiting[len(out):]
	return out, nil
}

func (c *fakeClaimant) Retry(_ context.Context, j store.Job, reason string, notBefore time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.retried = append(c.retried, j.ID)
	c.reasons = append(c.reasons, reason)
	c.notBefore = notBefore
	c.settle()
	return c.retryErr
}

func (c *fakeClaimant) Release(_ context.Context, j store.Job) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.released = append(c.released, j.ID)
	c.settle()
	return nil
}

func (c *fakeClaimant) lastNotBefore() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.notBefore
}

func (c *fakeClaimant) Done(ctx context.Context, j store.Job, write func(context.Context, store.WriteTx) error) error {
	if c.store != nil {
		if err := write(ctx, c.store.tx); err != nil {
			return err
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.done = append(c.done, j.ID)
	c.settle()
	return nil
}

func (c *fakeClaimant) Abandon(_ context.Context, j store.Job, reason string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.abandoned = append(c.abandoned, j.ID)
	c.reasons = append(c.reasons, reason)
	c.settle()
	return nil
}

// FencedStore returns the store the claimant was built on. The fake never loses
// its claims, so every write it guards commits.
func (c *fakeClaimant) FencedStore() store.Store { return c.store }

func (c *fakeClaimant) Close(context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	return nil
}

func (c *fakeClaimant) state() (asks []int, retried []store.JobID, closed bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]int(nil), c.asks...), append([]store.JobID(nil), c.retried...), c.closed
}

func waiting(n int) []store.Job {
	out := make([]store.Job, n)
	for i := range out {
		out[i] = store.Job{ID: store.JobID(i + 1), Type: store.JobExtract, Partition: "tenant"}
	}
	return out
}

func TestAnEngineTakesTheWorkThatIsWaiting(t *testing.T) {
	c := newClaimant(waiting(3)...)
	s := &fakeStore{tx: &fakeTx{}, claim: c}

	e, err := New(s, WithModelProvider(model.SingleModel(silentModel{})))
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	runEvery(t, e)
	select {
	case <-c.drained:
	case <-time.After(5 * time.Second):
		t.Fatal("the engine did not hand out the work that was waiting")
	}
	if err := e.Close(false); err != nil {
		t.Fatalf("Close() = %v", err)
	}

	asks, retried, closed := c.state()
	if len(retried) != 3 {
		t.Errorf("ran %d pieces of work, want 3", len(retried))
	}
	for _, n := range asks {
		if n < 1 {
			t.Errorf("asked for %d pieces of work, want the number the caller asked for", n)
		}
	}
	if !closed {
		t.Error("Close() left the claimant open")
	}
}

// An engine that is never asked for work opens no claimant.
func TestAnEngineThatTakesNoWorkOpensNoClaimant(t *testing.T) {
	s := &fakeStore{tx: &fakeTx{}, claimErr: errors.New("a claimant was opened")}

	e, err := New(s)
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	defer e.Close(false)
	if s.opened != 0 {
		t.Errorf("opened %d claimants, want none", s.opened)
	}
}

func TestTakeWorkReportsAClaimantItCannotOpen(t *testing.T) {
	want := errors.New("store is down")
	s := &fakeStore{tx: &fakeTx{}, claimErr: want}

	e, err := New(s, WithModelProvider(model.SingleModel(silentModel{})))
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	defer e.Close(false)

	if _, err := e.TakeWork(t.Context(), 1, WorkFilter{}); !errors.Is(err, want) {
		t.Errorf("TakeWork() = %v, want %v", err, want)
	}
}

// claimantsStore opens the claimants it holds, one after another.
type claimantsStore struct {
	*fakeStore
	claimants []*fakeClaimant
}

func (s *claimantsStore) Claimant(context.Context) (store.Claimant, error) {
	c := s.claimants[0]
	s.claimants = s.claimants[1:]
	return c, nil
}

// A claimant the store forgot is closed, and the engine opens another and
// takes the work through it.
func TestTakeWorkOpensAnotherClaimantWhenTheClaimIsLost(t *testing.T) {
	gone := &fakeClaimant{lost: true}
	next := newClaimant(waiting(2)...)
	s := &claimantsStore{fakeStore: &fakeStore{tx: &fakeTx{}}, claimants: []*fakeClaimant{gone, next}}

	e, err := New(s, WithModelProvider(model.SingleModel(silentModel{})))
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	defer e.Close(false)

	items, err := e.TakeWork(t.Context(), 10, WorkFilter{})
	if err != nil {
		t.Fatalf("TakeWork() = %v", err)
	}
	if len(items) != 2 {
		t.Errorf("took %d pieces of work, want 2", len(items))
	}
	if _, _, closed := gone.state(); !closed {
		t.Error("the claimant the store forgot was left open")
	}
	for _, item := range items {
		item.Release(t.Context())
	}
}

// silentModel is a model that is never asked anything: the work these tests
// run fails before it reaches a call.
type silentModel struct{}

func (silentModel) Ask(context.Context, *model.Request, any) (model.Usage, error) {
	return model.Usage{}, errors.New("no call is made")
}

func TestAnApplicationTakesTheWorkItAsksFor(t *testing.T) {
	c := newClaimant(waiting(4)...)
	s := &fakeStore{tx: &fakeTx{}, claim: c}
	took := make(chan int, 4)

	// An engine takes only work it can run, so this one holds a model provider
	// for the extraction it asks for.
	e, err := New(s, WithModelProvider(model.SingleModel(silentModel{})))
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	defer e.Close(false)
	func() {
		ctx := t.Context()
		for ctx.Err() == nil {
			items, err := e.TakeWork(ctx, 2, WorkFilter{Types: []WorkType{WorkTypeExtract}})
			if err != nil || len(items) == 0 {
				return
			}
			took <- len(items)
			for _, item := range items {
				if item.Type != WorkTypeExtract {
					t.Errorf("work type = %q, want %q", item.Type, WorkTypeExtract)
				}
				if item.Partition != "tenant" {
					t.Errorf("work partition = %q, want tenant", item.Partition)
				}
				item.Run(ctx, nil)
			}
		}
	}()

	select {
	case <-c.drained:
	case <-time.After(5 * time.Second):
		t.Fatal("the work was not taken")
	}
	e.Close(false)

	if _, retried, _ := c.state(); len(retried) != 4 {
		t.Errorf("ran %d pieces of work, want 4", len(retried))
	}
}

func TestCloseRunsTwiceWithoutHarm(t *testing.T) {
	s := &fakeStore{tx: &fakeTx{}, claim: newClaimant()}
	e, err := New(s)
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	if err := e.Close(false); err != nil {
		t.Fatalf("Close() = %v", err)
	}
	if err := e.Close(false); err != nil {
		t.Errorf("second Close() = %v", err)
	}
}

func TestValuesAnEngineCannotUseFailNew(t *testing.T) {
	s := &fakeStore{tx: &fakeTx{}}
	cases := map[string]Option{
		"no chunk budget":      WithChunkBudget(0),
		"no structured budget": WithStructuredBudget(-10),
	}
	for name, opt := range cases {
		t.Run(name, func(t *testing.T) {
			e, err := New(s, opt)
			if err == nil {
				e.Close(false)
				t.Fatal("New() = nil, want an error")
			}
		})
	}
}

// failures collects what a policy was asked about.
type failures struct {
	mu   sync.Mutex
	seen []WorkFailure
	act  WorkAction
	got  chan struct{}
	once sync.Once
}

func newFailures(act WorkAction) *failures {
	return &failures{act: act, got: make(chan struct{})}
}

func (f *failures) policy(context.Context, WorkFailure) WorkAction {
	return f.act
}

func (f *failures) record(_ context.Context, wf WorkFailure) WorkAction {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seen = append(f.seen, wf)
	f.once.Do(func() { close(f.got) })
	return f.act
}

func (f *failures) first(t *testing.T) WorkFailure {
	t.Helper()
	select {
	case <-f.got:
	case <-time.After(5 * time.Second):
		t.Fatal("the policy was never asked about a failure")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.seen[0]
}

func TestThePolicyIsAskedAboutWorkThatFailed(t *testing.T) {
	// A kind of work this engine has no handler for. An engine takes only the
	// kinds it can run, so a job of another kind reaches it from the store
	// alone, and that is what the policy is told about.
	c := newClaimant(store.Job{ID: 1, Type: "something-else", Partition: "tenant"})
	s := &fakeStore{tx: &fakeTx{}, claim: c}
	f := newFailures(RetryAfter(time.Hour))

	e, err := New(s, WithWorkFailurePolicy(f.record),
		WithModelProvider(model.SingleModel(silentModel{})))
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	defer e.Close(false)
	runEvery(t, e)

	got := f.first(t)
	if got.Type != "something-else" {
		t.Errorf("failure names work %q, want %q", got.Type, "something-else")
	}
	if got.Partition != "tenant" {
		t.Errorf("failure names partition %q, want tenant", got.Partition)
	}
	if !got.Unready {
		t.Error("failure is not marked as work this process cannot run")
	}
	if got.Err == nil {
		t.Error("failure carries no error")
	}
}

// Work the application could not run is answered for through the policy, so the
// queue holds it back rather than handing it straight out again.
func TestWorkTheApplicationCouldNotRunGoesToThePolicy(t *testing.T) {
	c := newClaimant(waiting(1)...)
	s := &fakeStore{tx: &fakeTx{}, claim: c}
	f := newFailures(RetryAfter(time.Hour))

	e, err := New(s, WithWorkFailurePolicy(f.record),
		WithModelProvider(model.SingleModel(silentModel{})))
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	defer e.Close(false)

	ctx := t.Context()
	items, err := e.TakeWork(ctx, 1, WorkFilter{Types: []WorkType{WorkTypeExtract}})
	if err != nil {
		t.Fatalf("TakeWork() = %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("took %d pieces of work, want 1", len(items))
	}
	if err := items[0].Fail(ctx, errors.New("the configuration could not be read")); err != nil {
		t.Fatalf("Fail() = %v", err)
	}

	got := f.first(t)
	if got.Err == nil || got.Err.Error() != "the configuration could not be read" {
		t.Errorf("the failure carries %v, want what the application gave", got.Err)
	}
	if got.Unready {
		t.Error("the failure is marked as work this process cannot run")
	}
	if _, retried, _ := c.state(); len(retried) != 1 {
		t.Errorf("retried = %v, want the work returned to the queue", retried)
	}
	if at := c.lastNotBefore(); time.Until(at) < 30*time.Minute {
		t.Errorf("the work runs again at %v, want the hour the policy asked for", at)
	}
}

func TestThePolicyDecidesWhenWorkRunsAgain(t *testing.T) {
	c := newClaimant(waiting(1)...)
	s := &fakeStore{tx: &fakeTx{}, claim: c}
	f := newFailures(RetryAfter(time.Hour))

	e, err := New(s, WithWorkFailurePolicy(f.record),
		WithModelProvider(model.SingleModel(silentModel{})))
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	defer e.Close(false)
	runEvery(t, e)
	f.first(t)

	select {
	case <-c.drained:
	case <-time.After(5 * time.Second):
		t.Fatal("the work was never answered for")
	}
	_, retried, _ := c.state()
	if len(retried) != 1 {
		t.Errorf("retried = %v, want the work returned to the queue", retried)
	}
	if got := c.lastNotBefore(); time.Until(got) < 30*time.Minute {
		t.Errorf("work runs again at %v, want the hour the policy asked for", got)
	}
}

func TestThePolicyCanGiveUpOnWork(t *testing.T) {
	// Embedding work with no embedder, which goes to the failed list when it is
	// given up: nothing else writes it again.
	c := newClaimant(store.Job{ID: 1, Type: store.JobEmbed, Partition: "tenant"})
	s := &fakeStore{tx: &fakeTx{}, claim: c}
	f := newFailures(AbandonWork())

	e, err := New(s, WithWorkFailurePolicy(f.record),
		WithModelProvider(model.SingleModel(silentModel{})))
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	defer e.Close(false)
	runEvery(t, e)

	select {
	case <-c.drained:
	case <-time.After(5 * time.Second):
		t.Fatal("the work was never answered for")
	}
	if _, _, _ = c.state(); len(c.abandoned) != 1 {
		t.Errorf("abandoned = %v, want the work set aside", c.abandoned)
	}
}

// Work that the store brings back is removed when it is given up, and only work
// that nothing else writes again is kept for an application to put back.
func TestGivingUpKeepsOnlyWorkThatNothingWritesAgain(t *testing.T) {
	for _, tc := range []struct {
		name    string
		failure WorkFailure
		kept    bool
	}{
		{"embedding", WorkFailure{Type: WorkTypeEmbed}, true},
		{"refused extraction", WorkFailure{Type: WorkTypeExtract, Refused: true}, true},
		{"refused merge", WorkFailure{Type: WorkTypeMergeFacts, Refused: true}, true},
		{"extraction that failed", WorkFailure{Type: WorkTypeExtract}, false},
		{"merge that failed", WorkFailure{Type: WorkTypeMergeFacts}, false},
		{"refused consolidation", WorkFailure{Type: WorkTypeConsolidate, Refused: true}, false},
		{"consolidation that failed", WorkFailure{Type: WorkTypeConsolidate}, false},
	} {
		if got := tc.failure.requeueable(); got != tc.kept {
			t.Errorf("%s: requeueable() = %v, want %v", tc.name, got, tc.kept)
		}
	}
}

func TestAWorkFailurePolicyCanBeSetOnlyOnce(t *testing.T) {
	s := &fakeStore{tx: &fakeTx{}}
	f := newFailures(AbandonWork())
	if _, err := New(s, WithWorkFailurePolicy(f.policy), WithWorkFailurePolicy(f.policy)); err == nil {
		t.Error("New() = nil, want an error for two policies")
	}
	if _, err := New(s, WithWorkFailurePolicy(nil)); err == nil {
		t.Error("New() = nil, want an error for a policy that is nil")
	}
}

func TestTheDefaultPolicyBacksOff(t *testing.T) {
	// The wait grows with the attempts, and stops growing at the ceiling.
	first := defaultWorkFailurePolicy(t.Context(), WorkFailure{Attempts: 0, Err: errors.New("x")})
	later := defaultWorkFailurePolicy(t.Context(), WorkFailure{Attempts: 3, Err: errors.New("x")})
	far := defaultWorkFailurePolicy(t.Context(), WorkFailure{Attempts: 100, Err: errors.New("x")})

	if !(first.after < later.after) {
		t.Errorf("wait of %v after no attempts, %v after three, want it to grow", first.after, later.after)
	}
	if far.after != maxRetryWait {
		t.Errorf("wait of %v after a hundred attempts, want the ceiling of %v", far.after, maxRetryWait)
	}
	if far.abandon {
		t.Error("the default policy gave up on work that may still succeed")
	}
}

func TestTheDefaultPolicySetsAsideWhatWasRefused(t *testing.T) {
	got := defaultWorkFailurePolicy(t.Context(), WorkFailure{
		Refused: true,
		Err:     &provider.Refusal{Reason: "input is too long"},
	})
	if !got.abandon {
		t.Error("the default policy returned refused work to the queue, where it fails again")
	}
}

// runEvery takes the work that is waiting and runs it, until none is left. An
// engine runs no work of its own, so this stands in for the loop that an
// application runs.
func runEvery(t *testing.T, e *Engine) {
	t.Helper()
	for {
		items, err := e.TakeWork(t.Context(), 8, WorkFilter{})
		if err != nil || len(items) == 0 {
			return
		}
		for _, item := range items {
			item.Run(t.Context(), nil)
		}
	}
}
