package mnemonic

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/partite-ai/mnemonic/store"
)

// A planStore keeps what the planner asks the store to pack.
type planStore struct {
	fakeStore
	sys *planSystemTx
}

func (s *planStore) WriteSystem(ctx context.Context, fn func(context.Context, store.SystemWriteTx) error) error {
	return fn(ctx, s.sys)
}

// A planSystemTx reports that it wrote planned batches, or fails with err.
type planSystemTx struct {
	fakeSystemTx

	planned int
	err     error

	extraction []store.ExtractionPlan
	merges     int
}

func (f *planSystemTx) PlanExtraction(_ context.Context, p store.ExtractionPlan) (int, error) {
	f.extraction = append(f.extraction, p)
	return f.planned, f.err
}

func (f *planSystemTx) PlanMerges(_ context.Context) (int, error) {
	f.merges++
	return 0, nil
}

var errPlan = errors.New("the pending set cannot be read")

// A planning run asks the store to pack with the budget of a batch, and asks it
// to pack the conflicts that are ready in the same transaction.
func TestPlanningPacksWithTheBudgetOfABatch(t *testing.T) {
	sys := &planSystemTx{planned: 3}
	e := newEngine(t, &planStore{fakeStore: fakeStore{tx: &fakeTx{}}, sys: sys},
		WithExtractionBatch(ExtractionBatch{Chunks: 7, Tokens: 900}))

	if err := e.planExtraction(t.Context()); err != nil {
		t.Fatalf("planExtraction() = %v", err)
	}
	want := store.ExtractionPlan{Chunks: 7, Tokens: 900}
	if len(sys.extraction) != 1 || sys.extraction[0] != want {
		t.Errorf("the store was asked to pack %+v, want %+v", sys.extraction, want)
	}
	if sys.merges != 1 {
		t.Errorf("the store was asked to pack merges %d times, want one", sys.merges)
	}

	sys.err = errPlan
	if err := e.planExtraction(t.Context()); !errors.Is(err, errPlan) {
		t.Errorf("planExtraction() = %v, want the error of the store", err)
	}
}

// finishedClaim is a claimant that records how a schedule was finished.
type finishedClaim struct {
	*fakeClaimant
	next    time.Time
	failure string
}

func (c *finishedClaim) FinishSchedule(_ context.Context, _ store.Schedule, next time.Time, failure string) error {
	c.next, c.failure = next, failure
	return nil
}

// A sweep that fails goes to the failure policy as a job does: the policy is
// told what failed and how many runs failed before it, and the schedule waits
// for what the policy returns. An abandon leaves the schedule to its next tick,
// because a schedule is never given up.
func TestAFailedSweepGoesToTheFailurePolicy(t *testing.T) {
	for _, tc := range []struct {
		name   string
		action WorkAction
		// wait is the least the schedule waits, and atMost the most.
		wait, atMost time.Duration
	}{
		{"a retry later than the tick", RetryAfter(3 * time.Hour), 3 * time.Hour, 3*time.Hour + time.Minute},
		{"a retry sooner than the tick", RetryAfter(time.Second), 0, time.Minute},
		{"an abandon", AbandonWork(), 0, time.Minute},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sys := &planSystemTx{err: errPlan}
			f := newFailures(tc.action)
			e := newEngine(t, &planStore{fakeStore: fakeStore{tx: &fakeTx{}}, sys: sys},
				WithWorkFailurePolicy(f.record),
				WithExtractionSweep(Schedule{Every: time.Minute}))
			claim := &finishedClaim{fakeClaimant: newClaimant()}
			started := time.Now()

			err := e.sweep(t.Context(), WorkItem{
				Type:     WorkTypePlanExtraction,
				engine:   e,
				claim:    claim,
				schedule: store.Schedule{Name: string(WorkTypePlanExtraction), Attempts: 2},
			})
			if err != nil {
				t.Fatalf("sweep() = %v", err)
			}

			got := f.first(t)
			if got.Type != WorkTypePlanExtraction || got.Attempts != 2 || !errors.Is(got.Err, errPlan) {
				t.Errorf("the policy was told %+v, want the planning of extraction after two failed runs", got)
			}
			if claim.failure == "" {
				t.Error("the schedule recorded no failure")
			}
			if wait := claim.next.Sub(started); wait < tc.wait || wait > tc.atMost {
				t.Errorf("the schedule runs again in %v, want between %v and %v", wait, tc.wait, tc.atMost)
			}
		})
	}
}

// The next tick is a fixed point of the clock after the time given. A time on
// a tick moves to the tick after it, and a run that spans several ticks makes
// none of them up.
func TestTheNextTickComesFromTheClock(t *testing.T) {
	s := Schedule{Every: 10 * time.Minute}
	cases := []struct {
		at, want time.Time
	}{
		{time.Date(2026, 3, 9, 12, 3, 30, 0, time.UTC), time.Date(2026, 3, 9, 12, 10, 0, 0, time.UTC)},
		{time.Date(2026, 3, 9, 12, 10, 0, 0, time.UTC), time.Date(2026, 3, 9, 12, 20, 0, 0, time.UTC)},
		{time.Date(2026, 3, 9, 12, 34, 0, 0, time.UTC), time.Date(2026, 3, 9, 12, 40, 0, 0, time.UTC)},
	}
	for _, c := range cases {
		if got := s.next(c.at); !got.Equal(c.want) {
			t.Errorf("next(%v) = %v, want %v", c.at, got, c.want)
		}
	}
}
