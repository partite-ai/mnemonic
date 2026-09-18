package postgres

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/partite-ai/mnemonic"
	"github.com/partite-ai/optional"

	"github.com/partite-ai/mnemonic/page"
	"github.com/partite-ai/mnemonic/store"
)

// queued writes the work of one ingest, and the extraction work that a planner
// would write from the chunk that ingest left waiting. These tests are about
// the claim, so the work is put in the queue directly.
func queued(t *testing.T, s *Store) {
	t.Helper()
	e := newEngine(t, s)
	if _, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{},
		strings.NewReader("Bob moved to San Francisco in March.")); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	ids := numbers(t, s, `SELECT id FROM chunks ORDER BY id`)
	if len(ids) == 0 {
		t.Fatal("the ingest wrote no chunk")
	}
	enqueue(t, s, store.JobSpec{
		Type:    store.JobExtract,
		Subject: store.RecordRef{Type: store.RecordChunk, ID: ids[0]},
	})
}

func claim(t *testing.T, c store.Claimant, n int) []store.Job {
	t.Helper()
	_, jobs, err := c.Claim(t.Context(), store.ClaimFilter{}, n)
	if err != nil {
		t.Fatalf("Claim() = %v", err)
	}
	return jobs
}

func TestAClaimTakesTheWorkThatIsWaiting(t *testing.T) {
	s := open(t)
	queued(t, s)

	c, err := s.Claimant(t.Context())
	if err != nil {
		t.Fatalf("Claimant() = %v", err)
	}
	defer c.Close(t.Context())

	jobs := claim(t, c, 10)
	if len(jobs) != 2 {
		t.Fatalf("Claim() = %d jobs, want the extraction and the embedding", len(jobs))
	}
	for _, j := range jobs {
		if j.Partition != "tenant" {
			t.Errorf("job partition = %q, want tenant", j.Partition)
		}
		if j.Subject.Type != store.RecordChunk || j.Subject.ID == 0 {
			t.Errorf("job subject = %v, want the chunk it is about", j.Subject)
		}
	}
	// A claim takes what it takes, and leaves nothing for the next one.
	if got := claim(t, c, 10); len(got) != 0 {
		t.Errorf("second Claim() = %d jobs, want none", len(got))
	}
	if got := count(t, s, `SELECT count(*) FROM jobs WHERE claimed_by IS NOT NULL`); got != 2 {
		t.Errorf("%d jobs are claimed, want 2", got)
	}
}

func TestAClaimTakesOnlyTheTypesItAsksFor(t *testing.T) {
	s := open(t)
	queued(t, s)

	c, _ := s.Claimant(t.Context())
	defer c.Close(t.Context())

	_, jobs, err := c.Claim(t.Context(), store.ClaimFilter{Types: []store.JobType{store.JobEmbed}}, 10)
	if err != nil {
		t.Fatalf("Claim() = %v", err)
	}
	if len(jobs) != 1 || jobs[0].Type != store.JobEmbed {
		t.Fatalf("Claim() = %v, want the embedding job alone", jobs)
	}
}

func TestAClaimTakesOnlyThePartitionsItAsksFor(t *testing.T) {
	s := open(t)
	queued(t, s)

	c, _ := s.Claimant(t.Context())
	defer c.Close(t.Context())

	_, jobs, err := c.Claim(t.Context(), store.ClaimFilter{Partitions: []store.Partition{"other"}}, 10)
	if err != nil {
		t.Fatalf("Claim() = %v", err)
	}
	if len(jobs) != 0 {
		t.Errorf("Claim() = %v, want none from a partition that holds no work", jobs)
	}
}

// The store holds as many claimants as an application opens, and each one takes
// the work it claimed and no other. A claim passes over the work another
// claimant holds, so two of them take disjoint sets and neither waits.
func TestTwoClaimantsTakeDisjointWork(t *testing.T) {
	s := open(t)
	queued(t, s)

	first, _ := s.Claimant(t.Context())
	defer first.Close(t.Context())
	held := claim(t, first, 1)
	if len(held) != 1 {
		t.Fatalf("the first claimant took %d jobs, want one", len(held))
	}

	second, err := s.Claimant(t.Context())
	if err != nil {
		t.Fatalf("Claimant() = %v", err)
	}
	defer second.Close(t.Context())

	// The first claimant keeps what it took, and the second takes the rest.
	rest := claim(t, second, 10)
	if len(rest) == 0 {
		t.Fatal("the second claimant took nothing, want the work the first left")
	}
	for _, j := range rest {
		if j.ID == held[0].ID {
			t.Errorf("both claimants took job %d", j.ID)
		}
	}
	if got := claim(t, first, 10); len(got) != 0 {
		t.Errorf("the first claimant took %d jobs again, want none left", len(got))
	}
}

// A claimant that closes frees every claim it held, and the work returns to the
// queue for another claimant to take.
func TestClosingAClaimantFreesItsWork(t *testing.T) {
	s := open(t)
	queued(t, s)

	first, _ := s.Claimant(t.Context())
	held := claim(t, first, 10)
	if len(held) == 0 {
		t.Fatal("the first claimant took nothing")
	}
	if err := first.Close(t.Context()); err != nil {
		t.Fatalf("Close() = %v", err)
	}

	second, err := s.Claimant(t.Context())
	if err != nil {
		t.Fatalf("Claimant() = %v", err)
	}
	defer second.Close(t.Context())
	if got := claim(t, second, 10); len(got) != len(held) {
		t.Errorf("the new claimant took %d jobs, want the %d the closed one held", len(got), len(held))
	}
}

// A process that stopped frees nothing itself. Its connection closes, so the
// lock on its identity is free, and the next claim that comes back short sweeps
// for it and frees the work it held. A claimant that is alive holds its lock, so
// the sweep leaves it alone.
func TestASweepFreesTheClaimsOfAClaimantThatIsGone(t *testing.T) {
	s := open(t)
	queued(t, s)

	gone, _ := s.Claimant(t.Context())
	held := claim(t, gone, 10)
	if len(held) == 0 {
		t.Fatal("the claimant took nothing")
	}

	live, err := s.Claimant(t.Context())
	if err != nil {
		t.Fatalf("Claimant() = %v", err)
	}
	defer live.Close(t.Context())
	if got := claim(t, live, 10); len(got) != 0 {
		t.Fatalf("a claim took %d jobs that another claimant holds, want none", len(got))
	}

	// The process of the first claimant stops, which gives up its connection
	// and the lock with it. Its row and its claims stay behind.
	stopped(t, gone)
	if got := count(t, s, `SELECT count(*) FROM claimants`); got != 2 {
		t.Fatalf("%d claimants, want the row of the one that stopped to stay", got)
	}

	// The next claim comes back short, so it sweeps, and the claim after it
	// takes the work that the sweep freed.
	if got := claim(t, live, 10); len(got) != 0 {
		t.Errorf("the claim that sweeps took %d jobs, want none", len(got))
	}
	if got := count(t, s, `SELECT count(*) FROM claimants`); got != 1 {
		t.Errorf("%d claimants, want the live one alone", got)
	}
	if got := claim(t, live, 10); len(got) != len(held) {
		t.Errorf("a claim after the sweep took %d jobs, want the %d that were freed", len(got), len(held))
	}
}

// stopped makes a claimant look like one whose process died: it gives up the
// connection that held its lock, and leaves its row and its claims behind.
func stopped(t *testing.T, c store.Claimant) {
	t.Helper()
	held, ok := c.(*claimant)
	if !ok {
		t.Fatalf("the claimant is a %T, want one of this store", c)
	}
	held.release(t.Context())
}

func TestWorkOfAClaimantThatIsGoneIsNotKept(t *testing.T) {
	s := open(t)
	queued(t, s)

	first, _ := s.Claimant(t.Context())
	held := claim(t, first, 1)
	// The process of the claimant stops, so a sweep frees the work it held and
	// another claimant takes it.
	stopped(t, first)
	second, _ := s.Claimant(t.Context())
	defer second.Close(t.Context())
	claim(t, second, 10)
	claim(t, second, 10)

	err := first.Done(t.Context(), held[0], func(context.Context, store.WriteTx) error { return nil })
	if !errors.Is(err, store.ErrClaimLost) {
		t.Errorf("Done() = %v, want ErrClaimLost", err)
	}
	if got := count(t, s, `SELECT count(*) FROM jobs WHERE id = $1`, int64(held[0].ID)); got != 1 {
		t.Error("Done() took work that this claimant no longer held")
	}
}

func TestDoneWritesTheResultAndTakesTheWorkOut(t *testing.T) {
	s := open(t)
	queued(t, s)
	c, _ := s.Claimant(t.Context())
	defer c.Close(t.Context())
	job := claim(t, c, 1)[0]

	err := c.Done(t.Context(), job, func(ctx context.Context, tx store.WriteTx) error {
		return tx.PutEmbeddings(ctx, []store.RecordEmbedding{{
			Ref: job.Subject,
			Embedding: store.Embedding{
				Format: store.EmbeddingFormat{Model: "m", Dimensions: 3},
				Vector: []float32{1, 2, 3},
			},
		}})
	})
	if err != nil {
		t.Fatalf("Done() = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM jobs WHERE id = $1`, int64(job.ID)); got != 0 {
		t.Error("Done() left the work in the queue")
	}
	if got := vectors(t, s, 3, ""); got != 1 {
		t.Errorf("embeddings = %d, want the one that was written", got)
	}
}

func TestAResultThatFailsLeavesTheWorkAlone(t *testing.T) {
	s := open(t)
	queued(t, s)
	c, _ := s.Claimant(t.Context())
	defer c.Close(t.Context())
	job := claim(t, c, 1)[0]

	want := errors.New("the result could not be written")
	if err := c.Done(t.Context(), job, func(context.Context, store.WriteTx) error {
		return want
	}); !errors.Is(err, want) {
		t.Fatalf("Done() = %v, want %v", err, want)
	}
	if got := count(t, s, `SELECT count(*) FROM jobs WHERE id = $1`, int64(job.ID)); got != 1 {
		t.Error("Done() took the work out although its result failed")
	}
}

func TestRetryReturnsTheWorkAndCountsAnAttempt(t *testing.T) {
	s := open(t)
	queued(t, s)
	c, _ := s.Claimant(t.Context())
	defer c.Close(t.Context())
	job := claim(t, c, 1)[0]

	if err := c.Retry(t.Context(), job, "rate limited", time.Time{}); err != nil {
		t.Fatalf("Retry() = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM jobs
		WHERE id = $1 AND claimed_by IS NULL AND attempts = 1 AND last_failed_reason = 'rate limited'`,
		int64(job.ID)); got != 1 {
		t.Error("Retry() did not return the work with its attempt counted")
	}
	// It is waiting again, so a claim finds it.
	if got := claim(t, c, 10); len(got) == 0 {
		t.Error("Claim() found none of the work that was returned")
	}
}

func TestWorkHeldBackIsNotClaimedBeforeItsTime(t *testing.T) {
	s := open(t)
	queued(t, s)
	c, _ := s.Claimant(t.Context())
	defer c.Close(t.Context())
	jobs := claim(t, c, 10)

	for _, j := range jobs {
		if err := c.Retry(t.Context(), j, "later", time.Now().Add(time.Hour)); err != nil {
			t.Fatalf("Retry() = %v", err)
		}
	}
	if got := claim(t, c, 10); len(got) != 0 {
		t.Errorf("Claim() = %d jobs, want none before their time has come", len(got))
	}
}

func TestAbandonSetsTheWorkAside(t *testing.T) {
	s := open(t)
	queued(t, s)
	c, _ := s.Claimant(t.Context())
	defer c.Close(t.Context())
	job := claim(t, c, 1)[0]

	if err := c.Abandon(t.Context(), job, "the model refused it"); err != nil {
		t.Fatalf("Abandon() = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM jobs WHERE id = $1`, int64(job.ID)); got != 0 {
		t.Error("Abandon() left the work in the queue")
	}

	var failed []store.FailedJob
	if err := s.ReadSystem(t.Context(), func(ctx context.Context, tx store.SystemReadTx) error {
		held, err := tx.ListFailedJobs(ctx, store.FailedJobSearch{
			Type: optional.Of(job.Type),
		})
		failed = held.Records
		return err
	}); err != nil {
		t.Fatalf("ListFailedJobs() = %v", err)
	}
	if len(failed) != 1 {
		t.Fatalf("Failed() = %d, want the work that was set aside", len(failed))
	}
	if failed[0].Reason != "the model refused it" {
		t.Errorf("reason = %q", failed[0].Reason)
	}
	if failed[0].Partition != "tenant" {
		t.Errorf("partition = %q, want tenant", failed[0].Partition)
	}

	// An application that repaired the fault queues the work again.
	if err := s.WriteSystem(t.Context(), func(ctx context.Context, tx store.SystemWriteTx) error {
		return tx.RequeueFailedJobs(ctx, []store.JobID{failed[0].ID})
	}); err != nil {
		t.Fatalf("Requeue() = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM failed_jobs`); got != 0 {
		t.Error("Requeue() left the work in the failed table")
	}
	if got := claim(t, c, 10); len(got) == 0 {
		t.Error("Claim() found none of the work that was queued again")
	}
}

// A job put back in the queue is the job that was abandoned: the same
// identity, the same time of creation and the same unique key. The key keeps a
// second job for the same work out of the queue, so a unique job queued after
// the requeue writes no second row.
// A job that is released did not run: it keeps its attempts, its last failure
// and its time to run, and the next claim takes it.
func TestAReleasedJobRecordsNoAttempt(t *testing.T) {
	s := open(t)
	queued(t, s)
	c, _ := s.Claimant(t.Context())
	defer c.Close(t.Context())

	// One run fails, so the job holds an attempt and a reason.
	job := claim(t, c, 1)[0]
	if err := c.Retry(t.Context(), job, "the service is down", time.Time{}); err != nil {
		t.Fatalf("Retry() = %v", err)
	}
	var held store.Job
	for _, j := range claim(t, c, 10) {
		if j.ID == job.ID {
			held = j
		}
	}
	if held.ID == 0 {
		t.Fatal("the claim did not take the job again")
	}
	runAfter := createdAt(t, s, `SELECT run_after FROM jobs WHERE id = $1`, held.ID)

	if err := c.Release(t.Context(), held); err != nil {
		t.Fatalf("Release() = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM jobs
		WHERE id = $1 AND claimed_by IS NULL AND attempts = 1
		  AND last_failed_reason = 'the service is down'`, int64(held.ID)); got != 1 {
		t.Error("Release() changed the attempts or the last failure of a job that did not run")
	}
	if got := createdAt(t, s, `SELECT run_after FROM jobs WHERE id = $1`, held.ID); got != runAfter {
		t.Errorf("the job runs after %s, want the %s it held", got, runAfter)
	}
	// A claimant that no longer holds the job changes nothing.
	if err := c.Release(t.Context(), held); !errors.Is(err, store.ErrClaimLost) {
		t.Errorf("a second Release() = %v, want ErrClaimLost", err)
	}
	if !slices.ContainsFunc(claim(t, c, 10), func(j store.Job) bool { return j.ID == held.ID }) {
		t.Error("the claim after a release did not take the job")
	}
}

// Work that a dispatcher releases goes back to the queue with no attempt
// counted against it.
func TestReleasedWorkRecordsNoAttempt(t *testing.T) {
	s := open(t)
	queue := make(chan mnemonic.WorkQueue, 1)
	e, err := mnemonic.New(s,
		extractsWith(&fakeModel{}),
		mnemonic.WithoutSweeps(),
		mnemonic.WithWorkDispatcher(func(_ context.Context, q mnemonic.WorkQueue) { queue <- q }))
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	t.Cleanup(func() { e.Close(false) })
	prepare(t, e)
	queued(t, s)
	q := <-queue
	extraction := mnemonic.WorkFilter{Types: []mnemonic.WorkType{mnemonic.WorkTypeExtract}}

	for range 3 {
		items, err := q.TakeWork(t.Context(), 1, extraction)
		if err != nil || len(items) != 1 {
			t.Fatalf("TakeWork() = %v, %v, want the extraction work", items, err)
		}
		if err := items[0].Release(t.Context()); err != nil {
			t.Fatalf("Release() = %v", err)
		}
	}
	if got := count(t, s, `SELECT count(*) FROM jobs
		WHERE type = 'extract' AND claimed_by IS NULL AND attempts = 0
		  AND last_failed_at IS NULL AND last_failed_reason IS NULL`); got != 1 {
		t.Error("work released three times holds an attempt or a failure, want neither")
	}
}

func TestRequeueRestoresTheJobThatWasAbandoned(t *testing.T) {
	s := open(t)
	queued(t, s)
	c, _ := s.Claimant(t.Context())
	defer c.Close(t.Context())

	pass := store.JobSpec{
		Type:    store.JobConsolidate,
		Subject: store.RecordRef{Type: store.RecordScope, ID: 7},
		Unique:  true,
	}
	enqueue(t, s, pass)
	job := claimConsolidation(t, c)
	created := createdAt(t, s, `SELECT created_at FROM jobs WHERE id = $1`, job.ID)

	if err := c.Abandon(t.Context(), job, "the model refused it"); err != nil {
		t.Fatalf("Abandon() = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM failed_jobs
		WHERE id = $1 AND unique_key IS NOT NULL AND created_at = $2`, int64(job.ID), created); got != 1 {
		t.Error("Abandon() did not keep the unique key and the time of creation of the job")
	}

	requeue(t, s, job.ID)
	if got := count(t, s, `SELECT count(*) FROM jobs
		WHERE id = $1 AND unique_key IS NOT NULL AND created_at = $2
		  AND attempts = 0 AND claimed_by IS NULL AND last_failed_at IS NULL`,
		int64(job.ID), created); got != 1 {
		t.Error("Requeue() did not write back the job that was abandoned, unclaimed and with no attempt")
	}

	enqueue(t, s, pass)
	if got := count(t, s, `SELECT count(*) FROM jobs WHERE type = $1`, string(store.JobConsolidate)); got != 1 {
		t.Errorf("the queue holds %d jobs for one scope after a requeue and an enqueue, want 1", got)
	}
}

// A unique key divides the work of one subject: the queue holds one job for
// each key, and a second job with a key it holds writes nothing.
func TestAUniqueKeyDividesTheWorkOfOneSubject(t *testing.T) {
	s := open(t)
	queued(t, s)
	scope := store.RecordRef{Type: store.RecordScope, ID: 7}
	pass := func(key string) store.JobSpec {
		return store.JobSpec{Type: store.JobConsolidate, Subject: scope, Unique: true, UniqueKey: key}
	}
	enqueue(t, s, pass("world"), pass("experience"), pass("world"))
	if got := count(t, s, `SELECT count(*) FROM jobs WHERE type = $1`, string(store.JobConsolidate)); got != 2 {
		t.Errorf("the queue holds %d jobs for two keys of one subject, want 2", got)
	}
}

// Work that is given up keeps when it was queued and when it last failed, and
// the list of abandoned work returns both.
func TestAbandonedWorkKeepsWhenItWasQueuedAndWhenItLastFailed(t *testing.T) {
	s := open(t)
	queued(t, s)
	c, _ := s.Claimant(t.Context())
	defer c.Close(t.Context())
	extract := store.ClaimFilter{Types: []store.JobType{store.JobExtract}}

	_, taken, err := c.Claim(t.Context(), extract, 1)
	if err != nil || len(taken) != 1 {
		t.Fatalf("Claim() = %v, %v", taken, err)
	}
	if err := c.Retry(t.Context(), taken[0], "the service was busy", time.Time{}); err != nil {
		t.Fatalf("Retry() = %v", err)
	}
	_, taken, err = c.Claim(t.Context(), extract, 1)
	if err != nil || len(taken) != 1 {
		t.Fatalf("Claim() = %v, %v", taken, err)
	}
	job := taken[0]
	if job.LastFailedAt.IsZero() {
		t.Fatal("the claim returned no time of the failure before it")
	}
	if err := c.Abandon(t.Context(), job, "the model refused it"); err != nil {
		t.Fatalf("Abandon() = %v", err)
	}

	var failed []store.FailedJob
	if err := s.ReadSystem(t.Context(), func(ctx context.Context, tx store.SystemReadTx) error {
		held, err := tx.ListFailedJobs(ctx, store.FailedJobSearch{Type: optional.Of(job.Type)})
		failed = held.Records
		return err
	}); err != nil {
		t.Fatalf("ListFailedJobs() = %v", err)
	}
	if len(failed) != 1 {
		t.Fatalf("ListFailedJobs() = %d jobs, want the one that was abandoned", len(failed))
	}
	if !failed[0].CreatedAt.Equal(job.CreatedAt) || !failed[0].LastFailedAt.Equal(job.LastFailedAt) {
		t.Errorf("the abandoned job was queued at %v and last failed at %v, want %v and %v",
			failed[0].CreatedAt, failed[0].LastFailedAt, job.CreatedAt, job.LastFailedAt)
	}

	work, err := newEngine(t, s).FailedWork(t.Context(), mnemonic.FailedWorkSearch{})
	if err != nil {
		t.Fatalf("FailedWork() = %v", err)
	}
	if len(work.Records) != 1 || !work.Records[0].CreatedAt.Equal(job.CreatedAt) ||
		!work.Records[0].LastRetryAt.Equal(job.LastFailedAt) {
		t.Errorf("FailedWork() = %+v, want the times of the job", work.Records)
	}
}

// A list of abandoned work in the zero order reads the oldest first, and one in
// the descending order reads the newest first.
func TestTheListOfAbandonedWorkReadsInTheOrderItAsksFor(t *testing.T) {
	s := open(t)
	queued(t, s)
	c, _ := s.Claimant(t.Context())
	defer c.Close(t.Context())
	var abandoned []store.JobID
	for _, kind := range []store.JobType{store.JobExtract, store.JobEmbed} {
		_, taken, err := c.Claim(t.Context(), store.ClaimFilter{Types: []store.JobType{kind}}, 1)
		if err != nil || len(taken) != 1 {
			t.Fatalf("Claim() = %v, %v", taken, err)
		}
		if err := c.Abandon(t.Context(), taken[0], "the model refused it"); err != nil {
			t.Fatalf("Abandon() = %v", err)
		}
		abandoned = append(abandoned, taken[0].ID)
	}

	for name, test := range map[string]struct {
		order page.Order
		want  []store.JobID
	}{
		"zero":       {page.Ascending, abandoned},
		"descending": {page.Descending, []store.JobID{abandoned[1], abandoned[0]}},
	} {
		var got []store.JobID
		if err := s.ReadSystem(t.Context(), func(ctx context.Context, tx store.SystemReadTx) error {
			var search store.FailedJobSearch
			search.Order = test.order
			held, err := tx.ListFailedJobs(ctx, search)
			for _, f := range held.Records {
				got = append(got, f.ID)
			}
			return err
		}); err != nil {
			t.Fatalf("ListFailedJobs() = %v", err)
		}
		if !slices.Equal(got, test.want) {
			t.Errorf("%s: ListFailedJobs() = %v, want %v", name, got, test.want)
		}
	}
}

// Putting back a unique job whose work the queue holds again already fails,
// and writes nothing: the queued job keeps its row, and the abandoned job stays
// in the failed table.
func TestRequeueOfAUniqueJobTheQueueHoldsFails(t *testing.T) {
	s := open(t)
	queued(t, s)
	c, _ := s.Claimant(t.Context())
	defer c.Close(t.Context())

	pass := store.JobSpec{
		Type:    store.JobConsolidate,
		Subject: store.RecordRef{Type: store.RecordScope, ID: 7},
		Unique:  true,
	}
	enqueue(t, s, pass)
	job := claimConsolidation(t, c)
	if err := c.Abandon(t.Context(), job, "no"); err != nil {
		t.Fatalf("Abandon() = %v", err)
	}
	enqueue(t, s, pass)

	err := s.WriteSystem(t.Context(), func(ctx context.Context, tx store.SystemWriteTx) error {
		return tx.RequeueFailedJobs(ctx, []store.JobID{job.ID})
	})
	if err == nil || !strings.Contains(err.Error(), "the queue holds the work of a unique job already") {
		t.Fatalf("Requeue() = %v, want an error for work the queue holds already", err)
	}
	if got := count(t, s, `SELECT count(*) FROM jobs WHERE type = $1`, string(store.JobConsolidate)); got != 1 {
		t.Errorf("the queue holds %d jobs for one scope, want 1", got)
	}
	if got := count(t, s, `SELECT count(*) FROM jobs WHERE id = $1`, int64(job.ID)); got != 0 {
		t.Error("Requeue() wrote the abandoned job beside the one the queue holds")
	}
	if got := count(t, s, `SELECT count(*) FROM failed_jobs WHERE id = $1`, int64(job.ID)); got != 1 {
		t.Error("Requeue() took the work out of the failed table")
	}
}

// claimConsolidation claims the one consolidation job the queue holds.
func claimConsolidation(t *testing.T, c store.Claimant) store.Job {
	t.Helper()
	_, taken, err := c.Claim(t.Context(), store.ClaimFilter{Types: []store.JobType{store.JobConsolidate}}, 1)
	if err != nil {
		t.Fatalf("Claim() = %v", err)
	}
	if len(taken) != 1 {
		t.Fatalf("Claim() took %d jobs, want the consolidation job", len(taken))
	}
	return taken[0]
}

// requeue puts abandoned jobs back in the queue.
func requeue(t *testing.T, s *Store, ids ...store.JobID) {
	t.Helper()
	if err := s.WriteSystem(t.Context(), func(ctx context.Context, tx store.SystemWriteTx) error {
		return tx.RequeueFailedJobs(ctx, ids)
	}); err != nil {
		t.Fatalf("Requeue() = %v", err)
	}
}

// createdAt runs a query that returns the time a job was created, as the store
// writes it.
func createdAt(t *testing.T, s *Store, query string, id store.JobID) string {
	t.Helper()
	var held time.Time
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		for row, err := range tx.(*readTx).conn.Query(ctx, query, int64(id)) {
			if err != nil {
				return err
			}
			if err := row.Scan(&held); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("query %q: %v", query, err)
	}
	if held.IsZero() {
		t.Fatalf("query %q returned no time", query)
	}
	return held.UTC().Format(time.RFC3339Nano)
}

func TestDiscardRemovesAbandonedWorkForGood(t *testing.T) {
	s := open(t)
	queued(t, s)
	c, _ := s.Claimant(t.Context())
	defer c.Close(t.Context())
	job := claim(t, c, 1)[0]

	if err := c.Abandon(t.Context(), job, "no"); err != nil {
		t.Fatalf("Abandon() = %v", err)
	}
	if err := s.WriteSystem(t.Context(), func(ctx context.Context, tx store.SystemWriteTx) error {
		failed, err := tx.ListFailedJobs(ctx, store.FailedJobSearch{Type: optional.Of(job.Type)})
		if err != nil {
			return err
		}
		return tx.DiscardFailedJobs(ctx, []store.JobID{failed.Records[0].ID})
	}); err != nil {
		t.Fatalf("Discard() = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM failed_jobs`); got != 0 {
		t.Error("Discard() left the work behind")
	}
}

func TestCloseFreesTheClaimsItHeld(t *testing.T) {
	s := open(t)
	queued(t, s)
	c, _ := s.Claimant(t.Context())
	if len(claim(t, c, 10)) == 0 {
		t.Fatal("the claimant took nothing")
	}
	if err := c.Close(t.Context()); err != nil {
		t.Fatalf("Close() = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM jobs WHERE claimed_by IS NOT NULL`); got != 0 {
		t.Errorf("%d jobs are still claimed after Close()", got)
	}
	if got := count(t, s, `SELECT count(*) FROM claimants`); got != 0 {
		t.Errorf("%d claimants remain after Close()", got)
	}
}

// enqueue writes one job of the partition and returns nothing about it: the
// tests below read the queue back through a claim.
func enqueue(t *testing.T, s *Store, specs ...store.JobSpec) {
	t.Helper()
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		return tx.Enqueue(ctx, specs)
	}); err != nil {
		t.Fatalf("Enqueue() = %v", err)
	}
}

func TestASystemWriteAndAPartitionWriteCommitTogether(t *testing.T) {
	s := open(t)
	queued(t, s)
	c, _ := s.Claimant(t.Context())
	defer c.Close(t.Context())
	job := claim(t, c, 1)[0]
	if err := c.Abandon(t.Context(), job, "the model refused it"); err != nil {
		t.Fatalf("Abandon() = %v", err)
	}

	// A transaction that discards abandoned work and writes a scope of one
	// partition. It fails after both, so neither reaches the store.
	fail := errors.New("nothing is written")
	err := s.WriteSystem(t.Context(), func(ctx context.Context, tx store.SystemWriteTx) error {
		failed, err := tx.ListFailedJobs(ctx, store.FailedJobSearch{Type: optional.Of(job.Type)})
		if err != nil {
			return err
		}
		if err := tx.DiscardFailedJobs(ctx, []store.JobID{failed.Records[0].ID}); err != nil {
			return err
		}
		if _, err := tx.In("tenant").CreateScope(ctx,
			store.Scope{Key: "team", Name: "Team"}); err != nil {
			return err
		}
		return fail
	})
	if !errors.Is(err, fail) {
		t.Fatalf("WriteSystem() = %v, want the error of the work", err)
	}
	if got := count(t, s, `SELECT count(*) FROM failed_jobs`); got != 1 {
		t.Errorf("%d abandoned jobs after a rollback, want the one that was there", got)
	}
	if got := count(t, s, `SELECT count(*) FROM scopes WHERE key = 'team'`); got != 0 {
		t.Errorf("%d scopes after a rollback, want none", got)
	}

	// The same work, allowed to commit: both writes land.
	if err := s.WriteSystem(t.Context(), func(ctx context.Context, tx store.SystemWriteTx) error {
		failed, err := tx.ListFailedJobs(ctx, store.FailedJobSearch{Type: optional.Of(job.Type)})
		if err != nil {
			return err
		}
		if err := tx.DiscardFailedJobs(ctx, []store.JobID{failed.Records[0].ID}); err != nil {
			return err
		}
		_, err = tx.In("tenant").CreateScope(ctx, store.Scope{Key: "team", Name: "Team"})
		return err
	}); err != nil {
		t.Fatalf("WriteSystem() = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM failed_jobs`); got != 0 {
		t.Errorf("%d abandoned jobs, want the one discarded", got)
	}
	if got := count(t, s, `SELECT count(*) FROM scopes WHERE key = 'team'`); got != 1 {
		t.Errorf("%d scopes named team, want the one written", got)
	}
}

// A store a claimant fences commits a write only while that claimant owns the
// queue. Work that a newer claimant has taken over writes nothing behind it,
// however many times it commits before it finishes.
func TestAFencedStoreWritesNothingOnceTheClaimantIsGone(t *testing.T) {
	s := open(t)
	first, err := s.Claimant(t.Context())
	if err != nil {
		t.Fatalf("Claimant() = %v", err)
	}
	fenced := first.FencedStore()

	// The partition is written before the writes below, because no write of a
	// scope creates one.
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		return tx.CreatePartition(ctx)
	}); err != nil {
		t.Fatalf("CreatePartition() = %v", err)
	}

	write := func(text string) error {
		return fenced.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
			_, err := tx.CreateScope(ctx, store.Scope{Key: text, Name: text})
			return err
		})
	}

	// While the claimant owns the queue, a write commits.
	if err := write("before"); err != nil {
		t.Fatalf("a write while the claimant owns the queue = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM scopes WHERE key = 'before'`); got != 1 {
		t.Fatalf("%d rows of the write before, want the one it made", got)
	}

	// The claimant is gone, so the write rolls back whole.
	if err := first.Close(t.Context()); err != nil {
		t.Fatalf("Close() = %v", err)
	}
	if err := write("after"); !errors.Is(err, store.ErrClaimLost) {
		t.Errorf("a write after the claimant was gone = %v, want ErrClaimLost", err)
	}
	if got := count(t, s, `SELECT count(*) FROM scopes WHERE key = 'after'`); got != 0 {
		t.Errorf("%d rows of the write after, want none", got)
	}

	// Reads are not fenced.
	if err := fenced.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		_, err := tx.Scopes(ctx)
		return err
	}); err != nil {
		t.Errorf("a read through the fenced store = %v, want nil", err)
	}
}

// The system writes are fenced as well: a store that fenced one kind of write
// and not the other would leave a way to write behind a claimant that is gone.
func TestAFencedStoreFencesSystemWrites(t *testing.T) {
	s := open(t)
	first, err := s.Claimant(t.Context())
	if err != nil {
		t.Fatalf("Claimant() = %v", err)
	}
	fenced := first.FencedStore()
	if err := first.Close(t.Context()); err != nil {
		t.Fatalf("Close() = %v", err)
	}

	err = fenced.WriteSystem(t.Context(), func(context.Context, store.SystemWriteTx) error {
		return nil
	})
	if !errors.Is(err, store.ErrClaimLost) {
		t.Errorf("a system write after the claimant was gone = %v, want ErrClaimLost", err)
	}
}

// failingSystemWrites is a store whose system writes fail while fail is set,
// the way they fail on a busy timeout while another write holds the lock.
type failingSystemWrites struct {
	*Store
	fail bool
}

var errBusy = errors.New("the database is busy")

func (s *failingSystemWrites) WriteSystem(ctx context.Context, fn func(context.Context, store.SystemWriteTx) error) error {
	if s.fail {
		return errBusy
	}
	return s.Store.WriteSystem(ctx, fn)
}

// A queue that cannot declare its schedules opens no claimant, so the claimant
// that owns the queue keeps it. Once the declare succeeds, the queue opens its
// claimant and takes the queue.
func TestAQueueThatCannotDeclareItsSchedulesLeavesTheQueueToItsOwner(t *testing.T) {
	s := open(t)
	queued(t, s)
	owner, err := s.Claimant(t.Context())
	if err != nil {
		t.Fatalf("Claimant() = %v", err)
	}
	defer owner.Close(t.Context())

	failing := &failingSystemWrites{Store: s}
	queue := make(chan mnemonic.WorkQueue, 1)
	e, err := mnemonic.New(failing,
		mnemonic.WithWorkDispatcher(func(_ context.Context, q mnemonic.WorkQueue) { queue <- q }))
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	t.Cleanup(func() { e.Close(false) })
	prepare(t, e)
	q := <-queue

	failing.fail = true
	if _, err := q.TakeWork(t.Context(), 10, mnemonic.WorkFilter{}); !errors.Is(err, errBusy) {
		t.Fatalf("TakeWork() = %v, want the error of the declare", err)
	}
	if got := count(t, s, `SELECT count(*) FROM claimants`); got != 1 {
		t.Errorf("%d claimants, want only the owner", got)
	}
	if len(claim(t, owner, 10)) == 0 {
		t.Error("the owner took nothing, want it to keep the queue")
	}

	failing.fail = false
	if _, err := q.TakeWork(t.Context(), 10, mnemonic.WorkFilter{}); err != nil {
		t.Fatalf("TakeWork() = %v", err)
	}
	// The queue opened a claimant of its own, and the owner keeps the work it
	// took: this store holds as many claimants as an application opens.
	if got := count(t, s, `SELECT count(*) FROM claimants`); got != 2 {
		t.Errorf("%d claimants, want the owner and the queue", got)
	}
	if _, _, err := owner.Claim(t.Context(), store.ClaimFilter{}, 10); err != nil {
		t.Errorf("a claim of the owner after the queue opened its claimant = %v", err)
	}
}
