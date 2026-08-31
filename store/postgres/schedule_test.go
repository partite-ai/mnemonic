package postgres

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/partite-ai/mnemonic"
	"github.com/partite-ai/mnemonic/store"
)

// due writes a schedule and brings its time forward, so a claim takes it.
func due(t *testing.T, s *Store, name string, at time.Time) {
	t.Helper()
	if err := s.WriteSystem(t.Context(), func(ctx context.Context, tx store.SystemWriteTx) error {
		return tx.EnsureSchedule(ctx, name, at)
	}); err != nil {
		t.Fatalf("EnsureSchedule() = %v", err)
	}
}

// claimSchedule claims the periodic work of one name, and reports whether the
// claim took it.
func claimSchedule(t *testing.T, c store.Claimant, name string) (store.Schedule, bool) {
	t.Helper()
	schedules, _, err := c.Claim(t.Context(), store.ClaimFilter{Schedules: []string{name}}, 1)
	if err != nil {
		t.Fatalf("Claim() = %v", err)
	}
	if len(schedules) == 0 {
		return store.Schedule{}, false
	}
	return schedules[0], true
}

func TestOneClaimantTakesATickOfPeriodicWork(t *testing.T) {
	s := open(t)
	due(t, s, "plan_extraction", time.Now().Add(-time.Minute))

	c, err := s.Claimant(t.Context())
	if err != nil {
		t.Fatalf("Claimant() = %v", err)
	}
	defer c.Close(t.Context())

	held, took := claimSchedule(t, c, "plan_extraction")
	if !took {
		t.Fatal("the claim did not take the tick that is due")
	}
	if held.Name != "plan_extraction" {
		t.Errorf("the claim took %q", held.Name)
	}

	// A tick that arrives while the run is in flight finds the row claimed and
	// passes, which is how one tick makes one run.
	if _, again := claimSchedule(t, c, "plan_extraction"); again {
		t.Errorf("a second claim took the work that is running")
	}

	// The next run is the tick after this one finished, so the ticks that went
	// by while it ran are dropped.
	next := time.Now().Add(10 * time.Minute)
	if err := c.FinishSchedule(t.Context(), held, next, ""); err != nil {
		t.Fatalf("FinishSchedule() = %v", err)
	}
	if _, early := claimSchedule(t, c, "plan_extraction"); early {
		t.Errorf("a claim took work whose next tick has not come")
	}

	var found []store.Schedule
	if err := s.ReadSystem(t.Context(), func(ctx context.Context, tx store.SystemReadTx) error {
		var err error
		found, err = tx.Schedules(ctx)
		return err
	}); err != nil {
		t.Fatalf("Schedules() = %v", err)
	}
	if len(found) != 1 || found[0].LastRunAt.IsZero() || found[0].LastError != "" {
		t.Errorf("the schedule reads %+v, want the run that finished", found)
	}
}

func TestAFailedRunCountsAnAttemptAndKeepsTheSchedule(t *testing.T) {
	s := open(t)
	due(t, s, "plan_consolidation", time.Now().Add(-time.Minute))
	c, _ := s.Claimant(t.Context())
	defer c.Close(t.Context())

	held, took := claimSchedule(t, c, "plan_consolidation")
	if !took {
		t.Fatal("the claim did not take the tick that is due")
	}
	if err := c.FinishSchedule(t.Context(), held, time.Now().Add(-time.Second), "the store was busy"); err != nil {
		t.Fatalf("FinishSchedule() = %v", err)
	}

	again, took := claimSchedule(t, c, "plan_consolidation")
	if !took {
		t.Fatal("the schedule did not come back")
	}
	if again.Attempts != 1 || again.LastError == "" {
		t.Errorf("the schedule reads %+v, want the attempt and the reason it failed", again)
	}
}

// A claim counts the periodic work it takes against its limit, and takes the
// periodic work first.
func TestAClaimTakesThePeriodicWorkFirst(t *testing.T) {
	s := open(t)
	queued(t, s)
	due(t, s, "plan_extraction", time.Now().Add(-time.Minute))
	c, err := s.Claimant(t.Context())
	if err != nil {
		t.Fatalf("Claimant() = %v", err)
	}
	defer c.Close(t.Context())

	schedules, jobs, err := c.Claim(t.Context(), store.ClaimFilter{Schedules: []string{"plan_extraction"}}, 1)
	if err != nil {
		t.Fatalf("Claim() = %v", err)
	}
	if len(schedules) != 1 || len(jobs) != 0 {
		t.Errorf("Claim() took %d schedules and %d jobs, want only the schedule", len(schedules), len(jobs))
	}
}

// A claim takes the periodic work and the jobs in one transaction. A claim
// that fails to take the jobs leaves the schedule free, so the next claim
// takes it.
func TestAClaimThatFailsLeavesThePeriodicWorkFree(t *testing.T) {
	s := open(t)
	queued(t, s)
	due(t, s, "plan_extraction", time.Now().Add(-time.Minute))
	c, err := s.Claimant(t.Context())
	if err != nil {
		t.Fatalf("Claimant() = %v", err)
	}
	defer c.Close(t.Context())

	// The store fails to claim a job. A claim that is freed does not fail, so
	// the failure comes after the claim on the schedule.
	exec(t, s, `CREATE FUNCTION fail_job_claim() RETURNS trigger AS $fail$
		BEGIN RAISE EXCEPTION 'the store failed'; END;
		$fail$ LANGUAGE plpgsql`)
	exec(t, s, `CREATE TRIGGER fail_job_claim BEFORE UPDATE OF claimed_by ON jobs
		FOR EACH ROW WHEN (NEW.claimed_by IS NOT NULL)
		EXECUTE FUNCTION fail_job_claim()`)
	f := store.ClaimFilter{Schedules: []string{"plan_extraction"}}
	if _, _, err := c.Claim(t.Context(), f, 10); err == nil {
		t.Fatal("Claim() returned no error from a store that failed")
	}
	if got := count(t, s, `SELECT count(*) FROM schedules WHERE claimed_by IS NOT NULL`); got != 0 {
		t.Errorf("%d schedules are held after a claim that failed, want none", got)
	}

	exec(t, s, `DROP TRIGGER fail_job_claim ON jobs`)
	exec(t, s, `DROP FUNCTION fail_job_claim`)
	schedules, jobs, err := c.Claim(t.Context(), f, 10)
	if err != nil {
		t.Fatalf("Claim() = %v", err)
	}
	if len(schedules) != 1 || len(jobs) == 0 {
		t.Errorf("Claim() took %d schedules and %d jobs, want the schedule and the jobs that wait", len(schedules), len(jobs))
	}
}

// exec runs one statement against the store.
func exec(t *testing.T, s *Store, query string) {
	t.Helper()
	if err := s.write(t.Context(), func(ctx context.Context, c *conn) error {
		_, err := c.Exec(ctx, query)
		return err
	}); err != nil {
		t.Fatalf("exec %q: %v", query, err)
	}
}

// A schedule that is released did not run: it keeps its next run, its attempts
// and its last run, and the next claim takes it.
func TestAReleasedScheduleRecordsNoRun(t *testing.T) {
	s := open(t)
	due(t, s, "plan_extraction", time.Now().Add(-time.Minute))
	c, err := s.Claimant(t.Context())
	if err != nil {
		t.Fatalf("Claimant() = %v", err)
	}
	defer c.Close(t.Context())

	// One run fails, so the schedule holds an attempt and a last run.
	held, took := claimSchedule(t, c, "plan_extraction")
	if !took {
		t.Fatal("the claim did not take the tick that is due")
	}
	if err := c.FinishSchedule(t.Context(), held, time.Now().Add(-time.Second), "the store was busy"); err != nil {
		t.Fatalf("FinishSchedule() = %v", err)
	}
	before, took := claimSchedule(t, c, "plan_extraction")
	if !took {
		t.Fatal("the claim did not take the tick that is due")
	}

	if err := c.ReleaseSchedule(t.Context(), before); err != nil {
		t.Fatalf("ReleaseSchedule() = %v", err)
	}
	var found []store.Schedule
	if err := s.ReadSystem(t.Context(), func(ctx context.Context, tx store.SystemReadTx) error {
		var err error
		found, err = tx.Schedules(ctx)
		return err
	}); err != nil {
		t.Fatalf("Schedules() = %v", err)
	}
	if len(found) != 1 {
		t.Fatalf("%d schedules, want one", len(found))
	}
	got := found[0]
	if !got.RunAfter.Equal(before.RunAfter) || got.Attempts != before.Attempts ||
		!got.LastRunAt.Equal(before.LastRunAt) || got.LastError != before.LastError {
		t.Errorf("the schedule reads %+v after the release, want it as it was claimed: %+v", got, before)
	}
	if _, again := claimSchedule(t, c, "plan_extraction"); !again {
		t.Error("the next claim did not take the schedule that was released")
	}

	// A claimant that holds no claim on the schedule releases nothing.
	if err := c.ReleaseSchedule(t.Context(), store.Schedule{Name: "plan_consolidation"}); !errors.Is(err, store.ErrClaimLost) {
		t.Errorf("ReleaseSchedule() of a schedule this claimant does not hold = %v, want ErrClaimLost", err)
	}
}

// A dispatcher that releases periodic work gives it back to the queue, and the
// next call takes it.
func TestAReleasedPlanningIsTakenAgain(t *testing.T) {
	s := open(t)
	queue := make(chan mnemonic.WorkQueue, 1)
	e, err := mnemonic.New(s,
		mnemonic.WithExtractionSweep(mnemonic.Schedule{Every: time.Hour}),
		mnemonic.WithWorkDispatcher(func(_ context.Context, q mnemonic.WorkQueue) { queue <- q }))
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	t.Cleanup(func() { e.Close(false) })
	q := <-queue
	planning := mnemonic.WorkFilter{Types: []mnemonic.WorkType{mnemonic.WorkTypePlanExtraction}}

	items, err := q.TakeWork(t.Context(), 1, planning)
	if err != nil || len(items) != 1 {
		t.Fatalf("TakeWork() = %v, %v, want the planning that is due", items, err)
	}
	if err := items[0].Release(t.Context()); err != nil {
		t.Fatalf("Release() = %v", err)
	}
	again, err := q.TakeWork(t.Context(), 1, planning)
	if err != nil || len(again) != 1 {
		t.Errorf("TakeWork() after the release = %v, %v, want the planning again", again, err)
	}
}

// A run that finishes after its claimant lost the schedule records nothing, and
// reports that the claim is lost.
func TestAFinishAfterTheClaimIsLostRecordsNothing(t *testing.T) {
	s := open(t)
	due(t, s, "plan_extraction", time.Now().Add(-time.Minute))
	first, err := s.Claimant(t.Context())
	if err != nil {
		t.Fatalf("Claimant() = %v", err)
	}
	held, took := claimSchedule(t, first, "plan_extraction")
	if !took {
		t.Fatal("the first claimant did not take the tick that is due")
	}

	// The process of the first claimant stops, so a sweep frees the schedule,
	// and another claimant takes it while the first run is still in flight.
	stopped(t, first)
	second, err := s.Claimant(t.Context())
	if err != nil {
		t.Fatalf("Claimant() = %v", err)
	}
	defer second.Close(t.Context())
	claim(t, second, 10)
	if _, took := claimSchedule(t, second, "plan_extraction"); !took {
		t.Fatal("the second claimant did not take the schedule")
	}

	err = first.FinishSchedule(t.Context(), held, time.Now().Add(time.Hour), "the store was busy")
	if !errors.Is(err, store.ErrClaimLost) {
		t.Errorf("FinishSchedule() = %v, want ErrClaimLost", err)
	}
	var found []store.Schedule
	if err := s.ReadSystem(t.Context(), func(ctx context.Context, tx store.SystemReadTx) error {
		var err error
		found, err = tx.Schedules(ctx)
		return err
	}); err != nil {
		t.Fatalf("Schedules() = %v", err)
	}
	if len(found) != 1 || found[0].Attempts != 0 || found[0].LastError != "" || !found[0].LastRunAt.IsZero() {
		t.Errorf("the schedule reads %+v, want no run recorded", found)
	}
	if got := count(t, s, `SELECT count(*) FROM schedules WHERE claimed_by IS NOT NULL`); got != 1 {
		t.Errorf("%d schedules are held, want the one the newer claimant holds", got)
	}
}

func TestAScheduleThatIsThereKeepsItsTime(t *testing.T) {
	s := open(t)
	first := time.Now().Add(time.Hour).Truncate(time.Second)
	due(t, s, "plan_extraction", first)
	due(t, s, "plan_extraction", time.Now().Add(-time.Hour))

	var found []store.Schedule
	if err := s.ReadSystem(t.Context(), func(ctx context.Context, tx store.SystemReadTx) error {
		var err error
		found, err = tx.Schedules(ctx)
		return err
	}); err != nil {
		t.Fatalf("Schedules() = %v", err)
	}
	if len(found) != 1 {
		t.Fatalf("%d schedules, want the one row of that work", len(found))
	}
	if !found[0].RunAfter.Equal(first) {
		t.Errorf("the schedule runs at %v, want the time the first process set: %v",
			found[0].RunAfter, first)
	}
}

func TestTheEngineRunsItsPlanningOnATick(t *testing.T) {
	s := open(t)
	x := extracting(factOut{Text: "Bob moved to Lisbon", Class: "world"})
	queue := make(chan mnemonic.WorkQueue, 1)
	e, err := mnemonic.New(s,
		mnemonic.WithExtractionModel(x),
		mnemonic.WithExtractionSweep(mnemonic.Schedule{Every: time.Second}),
		mnemonic.WithWorkFailurePolicy(quiet),
		mnemonic.WithWorkDispatcher(func(_ context.Context, q mnemonic.WorkQueue) { queue <- q }))
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	t.Cleanup(func() { e.Close(false) })

	if _, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{},
		strings.NewReader("Bob moved to Lisbon.")); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	q := <-queue

	// The engine declares the schedules it runs when it first asks for work,
	// and the planning is work like any other.
	waitFor(t, "the planning to pack the chunk that is waiting", func() bool {
		items, err := q.TakeWork(t.Context(), 4, mnemonic.WorkFilter{})
		if err != nil {
			t.Fatalf("TakeWork() = %v", err)
		}
		for _, item := range items {
			if err := item.Run(t.Context()); err != nil {
				t.Fatalf("Run() = %v", err)
			}
		}
		return count(t, s, `SELECT count(*) FROM facts`) == 1
	})
	if got := count(t, s, `SELECT count(*) FROM schedules`); got != 2 {
		t.Errorf("%d schedules, want one for each kind of periodic work", got)
	}
}

func TestAnEngineWithNoSweepsDeclaresNoSchedule(t *testing.T) {
	s := open(t)
	queue := make(chan mnemonic.WorkQueue, 1)
	e, err := mnemonic.New(s,
		mnemonic.WithoutSweeps(),
		mnemonic.WithWorkDispatcher(func(_ context.Context, q mnemonic.WorkQueue) { queue <- q }))
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	t.Cleanup(func() { e.Close(false) })

	if _, err := (<-queue).TakeWork(t.Context(), 4, mnemonic.WorkFilter{}); err != nil {
		t.Fatalf("TakeWork() = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM schedules`); got != 0 {
		t.Errorf("%d schedules, want none: this engine plans its work itself", got)
	}
}

// One scope holds a group for each class its facts carry, and the queue holds
// one pass for each group. A key that named the scope alone would queue one
// pass for the two and leave the facts of the other class unread.
func TestThePlanningOfConsolidationQueuesAPassForEachGroupOfAScope(t *testing.T) {
	s := withFacts(t, []factOut{
		{Text: "Bob moved to Lisbon", Class: "world"},
		{Text: "the user asked about Lisbon", Class: "experience"},
	})
	e := newEngine(t, s, mnemonic.WithConsolidationModel(&fakeModel{answer: createEach}),
		mnemonic.WithoutSweeps())

	if err := e.PlanConsolidation(t.Context()); err != nil {
		t.Fatalf("PlanConsolidation() = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM jobs WHERE type = 'consolidate'`); got != 2 {
		t.Errorf("%d consolidation jobs, want one for each class the scope holds", got)
	}
	if got := count(t, s, `SELECT count(DISTINCT unique_key) FROM jobs WHERE type = 'consolidate'`); got != 2 {
		t.Errorf("%d keys among the consolidation jobs, want one for each group", got)
	}
}

func TestThePlanningOfConsolidationQueuesAPassForEachScope(t *testing.T) {
	s := withFacts(t, []factOut{
		{Text: "Bob moved to Lisbon", Class: "world"},
	})
	c := &fakeModel{answer: createEach}
	// The planning queues the passes and runs none of them, so this engine
	// takes no work: the claim below is what runs the one it queued.
	e := newEngine(t, s, mnemonic.WithConsolidationModel(c), mnemonic.WithoutSweeps())

	if err := e.PlanConsolidation(t.Context()); err != nil {
		t.Fatalf("PlanConsolidation() = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM jobs WHERE type = 'consolidate'`); got != 1 {
		t.Fatalf("%d consolidation jobs, want one for the scope that holds a fact", got)
	}
	// A scope that has a pass in the queue takes no second one.
	if err := e.PlanConsolidation(t.Context()); err != nil {
		t.Fatalf("PlanConsolidation() = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM jobs WHERE type = 'consolidate'`); got != 1 {
		t.Errorf("%d consolidation jobs after a second run, want the one that is queued", got)
	}

	// The job runs the pass of its scope.
	queue := make(chan mnemonic.WorkQueue, 1)
	worker, err := mnemonic.New(s,
		mnemonic.WithConsolidationModel(c),
		mnemonic.WithoutSweeps(),
		mnemonic.WithWorkFailurePolicy(quiet),
		mnemonic.WithWorkDispatcher(func(_ context.Context, q mnemonic.WorkQueue) { queue <- q }))
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	t.Cleanup(func() { worker.Close(false) })
	items, err := (<-queue).TakeWork(t.Context(), 10, mnemonic.WorkFilter{
		Types: []mnemonic.WorkType{mnemonic.WorkTypeConsolidate},
	})
	if err != nil {
		t.Fatalf("TakeWork() = %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("took %d passes, want the one that was queued", len(items))
	}
	if err := items[0].Run(t.Context()); err != nil {
		t.Fatalf("Run() = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM observations`); got == 0 {
		t.Error("the pass wrote no observation")
	}
	if got := count(t, s, `SELECT count(*) FROM jobs WHERE type = 'consolidate'`); got != 0 {
		t.Errorf("%d consolidation jobs left, want none once the pass is done", got)
	}
	// Nothing is pending, so the planning queues nothing.
	if err := e.PlanConsolidation(t.Context()); err != nil {
		t.Fatalf("PlanConsolidation() = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM jobs WHERE type = 'consolidate'`); got != 0 {
		t.Errorf("%d consolidation jobs, want none for a scope that holds no pending fact", got)
	}
}

func TestTheQueueHoldsOnePassForAScope(t *testing.T) {
	s := withFacts(t, []factOut{
		{Text: "Bob moved to Lisbon", Class: "world"},
	})
	c := &fakeModel{answer: createEach}
	e := newEngine(t, s, mnemonic.WithConsolidationModel(c), mnemonic.WithoutSweeps())

	// Two rounds of planning write one pass for the scope that has facts: the
	// queue holds one for a scope, and that is what keeps one pass running.
	for range 2 {
		if err := e.PlanConsolidation(t.Context()); err != nil {
			t.Fatalf("PlanConsolidation() = %v", err)
		}
	}
	if got := count(t, s, `SELECT count(*) FROM jobs WHERE type = 'consolidate'`); got != 1 {
		t.Errorf("%d passes are queued, want the one the scope holds", got)
	}
}
