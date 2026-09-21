package postgres

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/partite-ai/mnemonic"
	"github.com/partite-ai/mnemonic/provider/model"
)

// heldModel answers an extraction call with one fact once it is let go. It
// reports each call it starts, and it waits for its context too unless it is
// told to ignore it.
type heldModel struct {
	started chan struct{}
	release chan struct{}

	// deaf makes the call wait for release alone, the way a call that is
	// already on the wire finishes whatever its context says.
	deaf bool

	mu    sync.Mutex
	calls int
}

func newHeldModel(deaf bool) *heldModel {
	return &heldModel{started: make(chan struct{}, 8), release: make(chan struct{}), deaf: deaf}
}

func (m *heldModel) Ask(ctx context.Context, r *model.Request, into any) (model.Usage, error) {
	if r.AnswerSchema.Name != "facts" {
		return model.Usage{}, nil
	}
	m.mu.Lock()
	m.calls++
	m.mu.Unlock()
	m.started <- struct{}{}
	if m.deaf {
		<-m.release
	} else {
		select {
		case <-m.release:
		case <-ctx.Done():
			return model.Usage{}, ctx.Err()
		}
	}
	return answerWith(factsOut{Facts: []factOut{{
		Text: "Bob moved to Lisbon", Class: "world"}}}, into)
}

func (m *heldModel) called() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.calls
}

// wait waits for a call to start.
func (m *heldModel) wait(t *testing.T) {
	t.Helper()
	select {
	case <-m.started:
	case <-time.After(30 * time.Second):
		t.Fatal("no extraction call started")
	}
}

// failures counts the failures a policy is asked about.
type failures struct {
	mu   sync.Mutex
	seen []mnemonic.WorkFailure
}

func (f *failures) policy(_ context.Context, wf mnemonic.WorkFailure) mnemonic.WorkAction {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seen = append(f.seen, wf)
	return mnemonic.RetryAfter(time.Hour)
}

func (f *failures) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.seen)
}

// ingestOne writes one document and plans the extraction that reads it.
func ingestOne(t *testing.T, e *mnemonic.Engine, text string) {
	t.Helper()
	if _, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{}, strings.NewReader(text)); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	if err := e.PlanExtract(t.Context(), "tenant", scopesOf("tenant")); err != nil {
		t.Fatalf("PlanExtraction() = %v", err)
	}
}

// startWork takes the work that is waiting and runs it on goroutines of its
// own. An engine runs no work, so this is the test standing in for the loop an
// application runs, and it returns once every piece it took has finished.
func startWork(t *testing.T, e *mnemonic.Engine, n int) func() {
	t.Helper()
	items, err := e.TakeWork(t.Context(), n, mnemonic.WorkFilter{})
	if err != nil {
		t.Fatalf("TakeWork() = %v", err)
	}
	if len(items) == 0 {
		t.Fatal("no work was waiting")
	}
	var wg sync.WaitGroup
	for _, item := range items {
		wg.Add(1)
		go func() {
			defer wg.Done()
			item.Run(context.WithoutCancel(t.Context()), scopesOf("tenant"))
		}()
	}
	return wg.Wait
}

// A close that does not wait ends the work in flight and gives it back to the
// queue as it was: the failure policy is not asked about it, and no attempt
// counts against it.
func TestACloseThatDoesNotWaitGivesTheWorkBack(t *testing.T) {
	s := open(t)
	m := newHeldModel(false)
	var f failures
	e, err := mnemonic.New(s,
		extractsWith(m),
		mnemonic.WithWorkFailurePolicy(f.policy))
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	prepare(t)
	ingestOne(t, e, "Bob moved to Lisbon.")
	ran := startWork(t, e, 1)
	defer ran()
	m.wait(t)

	if err := e.Close(false); err != nil {
		t.Fatalf("Close(false) = %v", err)
	}
	if n := f.count(); n != 0 {
		t.Errorf("the policy was asked about %d failures, want none for work a close ended", n)
	}
	if got := count(t, s, `SELECT count(*) FROM jobs
		WHERE type = 'extract' AND claimed_by IS NULL AND attempts = 0`); got != 1 {
		t.Errorf("%d extraction jobs wait unclaimed with no attempt, want the one the close ended", got)
	}
	if got := count(t, s, `SELECT count(*) FROM facts`); got != 0 {
		t.Errorf("%d facts, want none from work a close ended", got)
	}
}

// Work that goes on after a close released its claim commits nothing, because
// its writes hold only while the claim does.
func TestWorkThatOutlivesACloseCommitsNothing(t *testing.T) {
	s := open(t)
	m := newHeldModel(true)
	var f failures
	e, err := mnemonic.New(s,
		extractsWith(m),
		mnemonic.WithWorkFailurePolicy(f.policy))
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	prepare(t)
	ingestOne(t, e, "Bob moved to Lisbon.")
	q := e
	items, err := q.TakeWork(t.Context(), 10, mnemonic.WorkFilter{
		Types: []mnemonic.WorkType{mnemonic.WorkTypeExtract},
	})
	if err != nil || len(items) != 1 {
		t.Fatalf("TakeWork() = %d items, %v, want the one batch", len(items), err)
	}
	ran := make(chan error, 1)
	go func() { ran <- items[0].Run(context.WithoutCancel(t.Context()), scopesOf("tenant")) }()
	m.wait(t)

	if err := e.Close(false); err != nil {
		t.Fatalf("Close(false) = %v", err)
	}
	close(m.release)
	if err := <-ran; err != nil {
		t.Errorf("Run() of work a close ended = %v, want nil", err)
	}
	if got := count(t, s, `SELECT count(*) FROM facts`); got != 0 {
		t.Errorf("%d facts, want none from work whose claim was released", got)
	}
	if got := count(t, s, `SELECT count(*) FROM jobs
		WHERE type = 'extract' AND claimed_by IS NULL AND attempts = 0`); got != 1 {
		t.Errorf("%d extraction jobs wait unclaimed with no attempt, want the one the close ended", got)
	}
	if n := f.count(); n != 0 {
		t.Errorf("the policy was asked about %d failures, want none", n)
	}
	if _, err := q.TakeWork(t.Context(), 10, mnemonic.WorkFilter{}); !errors.Is(err, mnemonic.ErrClosed) {
		t.Errorf("TakeWork() after a close = %v, want ErrClosed", err)
	}
}

// A graceful close takes no new work and waits for the work in flight to
// finish, and that work commits.
func TestAGracefulCloseWaitsForTheWorkInFlight(t *testing.T) {
	s := open(t)
	m := newHeldModel(false)
	var f failures
	e, err := mnemonic.New(s,
		extractsWith(m),
		mnemonic.WithWorkFailurePolicy(f.policy))
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	prepare(t)
	ingestOne(t, e, "Bob moved to Lisbon.")
	ran := startWork(t, e, 1)
	defer ran()
	m.wait(t)

	closed := make(chan error, 1)
	go func() { closed <- e.Close(true) }()
	select {
	case err := <-closed:
		t.Fatalf("Close(true) = %v before the work in flight finished", err)
	case <-time.After(300 * time.Millisecond):
	}

	// A closing engine hands out no more work, so a second batch waits.
	ingestOne(t, e, "Jane moved to Porto.")
	if _, err := e.TakeWork(t.Context(), 1, mnemonic.WorkFilter{}); !errors.Is(err, mnemonic.ErrClosed) {
		t.Errorf("TakeWork() while closing = %v, want ErrClosed", err)
	}

	close(m.release)
	select {
	case err := <-closed:
		if err != nil {
			t.Fatalf("Close(true) = %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("Close(true) did not return once the work finished")
	}

	if got := m.called(); got != 1 {
		t.Errorf("the model was called %d times, want only the work that was in flight", got)
	}
	if got := count(t, s, `SELECT count(*) FROM facts`); got != 1 {
		t.Errorf("%d facts, want the one the work in flight wrote", got)
	}
	if got := count(t, s, `SELECT count(*) FROM jobs
		WHERE type = 'extract' AND claimed_by IS NULL AND attempts = 0`); got != 1 {
		t.Errorf("%d extraction jobs wait unclaimed, want the one the close did not take", got)
	}
	if n := f.count(); n != 0 {
		t.Errorf("the policy was asked about %d failures, want none", n)
	}
}
