package sqlite

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strconv"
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
		Subject: store.JobSubject{Type: store.RecordChunk, ID: strconv.FormatInt(ids[0], 10)},
	})
}

func claim(t *testing.T, c store.Claimant, n int) []store.Job {
	t.Helper()
	jobs, err := c.Claim(t.Context(), store.ClaimFilter{}, n)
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
		if j.Subject.Type != store.RecordChunk || j.Subject.ID == "" {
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

	jobs, err := c.Claim(t.Context(), store.ClaimFilter{Types: []store.JobType{store.JobEmbed}}, 10)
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

	jobs, err := c.Claim(t.Context(), store.ClaimFilter{Partitions: []store.Partition{"other"}}, 10)
	if err != nil {
		t.Fatalf("Claim() = %v", err)
	}
	if len(jobs) != 0 {
		t.Errorf("Claim() = %v, want none from a partition that holds no work", jobs)
	}
}

// A store holds as many claimants as an application opens, and the work one
// claimed is work another passes over.
func TestTwoClaimantsTakeDisjointWork(t *testing.T) {
	s := open(t)
	queued(t, s)

	first, _ := s.Claimant(t.Context())
	defer first.Close(t.Context())
	held := claim(t, first, 10)
	if len(held) == 0 {
		t.Fatal("the first claimant took nothing")
	}

	second, err := s.Claimant(t.Context())
	if err != nil {
		t.Fatalf("Claimant() = %v", err)
	}
	defer second.Close(t.Context())
	if got := claim(t, second, 10); len(got) != 0 {
		t.Errorf("the second claimant took %d jobs, want none: the first holds them", len(got))
	}

	// What the first claimant releases, the second takes.
	if err := first.Release(t.Context(), held[0]); err != nil {
		t.Fatalf("Release() = %v", err)
	}
	got := claim(t, second, 10)
	if len(got) != 1 || got[0].ID != held[0].ID {
		t.Errorf("the second claimant took %v, want the job the first released", got)
	}
}

// A claim outlives the process that took it, so the process that opens next
// frees the claims of the one that died. It reads them first, and freeing them
// makes the work claimable again.
func TestClaimsOfAProcessThatDiedAreReadAndFreed(t *testing.T) {
	forgetScopes()
	path := filepath.Join(t.TempDir(), "memory.db")

	// A store whose claimant is never closed stands in for a process that died.
	dead := openAt(t, path)
	queued(t, dead)
	deadClaimant, _ := dead.Claimant(t.Context())
	held := claim(t, deadClaimant, 10)
	if len(held) == 0 {
		t.Fatal("the claimant took nothing")
	}

	// The process that opens next reads the claims that stand.
	next := openAt(t, path)
	left, err := next.ListClaimedJobs(t.Context())
	if err != nil {
		t.Fatalf("ListClaimedJobs() = %v", err)
	}
	if len(left) != len(held) {
		t.Fatalf("ListClaimedJobs() = %d jobs, want the %d that were claimed", len(left), len(held))
	}
	for i, j := range left {
		if j.ID != held[i].ID || j.Partition != held[i].Partition {
			t.Errorf("claimed job %d = %+v, want %+v", i, j, held[i])
		}
	}

	freed, err := next.ReleaseAllClaims(t.Context())
	if err != nil {
		t.Fatalf("ReleaseAllClaims() = %v", err)
	}
	if freed != len(held) {
		t.Errorf("ReleaseAllClaims() freed %d claims, want the %d that were held", freed, len(held))
	}
	if got, err := next.ListClaimedJobs(t.Context()); err != nil || len(got) != 0 {
		t.Errorf("ListClaimedJobs() = %d, %v, want none after the claims were freed", len(got), err)
	}

	c, _ := next.Claimant(t.Context())
	defer c.Close(t.Context())
	if got := claim(t, c, 10); len(got) != len(held) {
		t.Errorf("the claimant of the next process took %d jobs, want the %d that were freed",
			len(got), len(held))
	}
}

// Freeing every claim while a claimant of this store works would take that
// claimant's work away and remove the row it holds, so the call refuses.
func TestReleaseAllClaimsRefusesWhileAClaimantIsOpen(t *testing.T) {
	s := open(t)
	queued(t, s)
	c, _ := s.Claimant(t.Context())
	claim(t, c, 10)

	if _, err := s.ReleaseAllClaims(t.Context()); err == nil {
		t.Error("ReleaseAllClaims() freed the claims of an open claimant, want an error")
	}
	if got, err := s.ListClaimedJobs(t.Context()); err != nil || len(got) == 0 {
		t.Errorf("ListClaimedJobs() = %d, %v, want the work that is still claimed", len(got), err)
	}

	if err := c.Close(t.Context()); err != nil {
		t.Fatalf("Close() = %v", err)
	}
	if _, err := s.ReleaseAllClaims(t.Context()); err != nil {
		t.Errorf("ReleaseAllClaims() after the close = %v", err)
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
			Ref: recordOf(t, job.Subject),
			Embedding: store.Embedding{
				Format: store.EmbeddingFormat{Model: "m", Dimensions: 3},
				Vector: []float32{1, 2, 3},
			},
		}})
	})
	if err != nil {
		t.Fatalf("Done() = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM jobs WHERE id = ?`, int64(job.ID)); got != 0 {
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
	if got := count(t, s, `SELECT count(*) FROM jobs WHERE id = ?`, int64(job.ID)); got != 1 {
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
		WHERE id = ? AND claimed_by IS NULL AND attempts = 1 AND last_failed_reason = 'rate limited'`,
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
	if got := count(t, s, `SELECT count(*) FROM jobs WHERE id = ?`, int64(job.ID)); got != 0 {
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
// the requeue does not write a second row.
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
	runAfter := createdAt(t, s, `SELECT run_after FROM jobs WHERE id = ?`, held.ID)

	if err := c.Release(t.Context(), held); err != nil {
		t.Fatalf("Release() = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM jobs
		WHERE id = ? AND claimed_by IS NULL AND attempts = 1
		  AND last_failed_reason = 'the service is down'`, int64(held.ID)); got != 1 {
		t.Error("Release() changed the attempts or the last failure of a job that did not run")
	}
	if got := createdAt(t, s, `SELECT run_after FROM jobs WHERE id = ?`, held.ID); got != runAfter {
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

// Work that a caller releases goes back to the queue with no attempt
// counted against it.
func TestReleasedWorkRecordsNoAttempt(t *testing.T) {
	s := open(t)
	e, err := mnemonic.New(s,
		extractsWith(&fakeModel{}))
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	t.Cleanup(func() { e.Close(false) })
	prepare(t)
	queued(t, s)
	q := e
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
		Subject: store.JobSubject{Type: store.RecordScope, ID: "7"},
		Unique:  true,
	}
	enqueue(t, s, pass)
	job := claimConsolidation(t, c)
	created := createdAt(t, s, `SELECT created_at FROM jobs WHERE id = ?`, job.ID)

	if err := c.Abandon(t.Context(), job, "the model refused it"); err != nil {
		t.Fatalf("Abandon() = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM failed_jobs
		WHERE id = ? AND unique_key IS NOT NULL AND created_at = ?`, int64(job.ID), created); got != 1 {
		t.Error("Abandon() did not keep the unique key and the time of creation of the job")
	}

	requeue(t, s, job.ID)
	if got := count(t, s, `SELECT count(*) FROM jobs
		WHERE id = ? AND unique_key IS NOT NULL AND created_at = ?
		  AND attempts = 0 AND claimed_by IS NULL AND last_failed_at IS NULL`,
		int64(job.ID), created); got != 1 {
		t.Error("Requeue() did not write back the job that was abandoned, unclaimed and with no attempt")
	}

	enqueue(t, s, pass)
	if got := count(t, s, `SELECT count(*) FROM jobs WHERE type = ?`, string(store.JobConsolidate)); got != 1 {
		t.Errorf("the queue holds %d jobs for one scope after a requeue and an enqueue, want 1", got)
	}
}

// A unique key divides the work of one subject: the queue holds one job for
// each key, and a second job with a key it holds writes nothing.
func TestAUniqueKeyDividesTheWorkOfOneSubject(t *testing.T) {
	s := open(t)
	queued(t, s)
	scope := store.JobSubject{Type: store.RecordScope, ID: "7"}
	pass := func(key string) store.JobSpec {
		return store.JobSpec{Type: store.JobConsolidate, Subject: scope, Unique: true, UniqueKey: key}
	}
	enqueue(t, s, pass("world"), pass("experience"), pass("world"))
	if got := count(t, s, `SELECT count(*) FROM jobs WHERE type = ?`, string(store.JobConsolidate)); got != 2 {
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

	taken, err := c.Claim(t.Context(), extract, 1)
	if err != nil || len(taken) != 1 {
		t.Fatalf("Claim() = %v, %v", taken, err)
	}
	if err := c.Retry(t.Context(), taken[0], "the service was busy", time.Time{}); err != nil {
		t.Fatalf("Retry() = %v", err)
	}
	taken, err = c.Claim(t.Context(), extract, 1)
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
		taken, err := c.Claim(t.Context(), store.ClaimFilter{Types: []store.JobType{kind}}, 1)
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
		Subject: store.JobSubject{Type: store.RecordScope, ID: "7"},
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
	if got := count(t, s, `SELECT count(*) FROM jobs WHERE type = ?`, string(store.JobConsolidate)); got != 1 {
		t.Errorf("the queue holds %d jobs for one scope, want 1", got)
	}
	if got := count(t, s, `SELECT count(*) FROM jobs WHERE id = ?`, int64(job.ID)); got != 0 {
		t.Error("Requeue() wrote the abandoned job beside the one the queue holds")
	}
	if got := count(t, s, `SELECT count(*) FROM failed_jobs WHERE id = ?`, int64(job.ID)); got != 1 {
		t.Error("Requeue() took the work out of the failed table")
	}
}

// claimConsolidation claims the one consolidation job the queue holds.
func claimConsolidation(t *testing.T, c store.Claimant) store.Job {
	t.Helper()
	taken, err := c.Claim(t.Context(), store.ClaimFilter{Types: []store.JobType{store.JobConsolidate}}, 1)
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
	var out string
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		for row, err := range tx.(*readTx).conn.Query(ctx, query, int64(id)) {
			if err != nil {
				return err
			}
			if err := row.Scan(&out); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("query %q: %v", query, err)
	}
	if out == "" {
		t.Fatalf("query %q returned no time", query)
	}
	return out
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
		if _, err := tx.In("tenant").PutDocument(ctx, store.DocumentInput{ExternalID: "team"}); err != nil {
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
	if got := count(t, s, `SELECT count(*) FROM documents WHERE external_id = 'team'`); got != 0 {
		t.Errorf("%d documents after a rollback, want none", got)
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
		_, err = tx.In("tenant").PutDocument(ctx, store.DocumentInput{ExternalID: "team"})
		return err
	}); err != nil {
		t.Fatalf("WriteSystem() = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM failed_jobs`); got != 0 {
		t.Errorf("%d abandoned jobs, want the one discarded", got)
	}
	if got := count(t, s, `SELECT count(*) FROM documents WHERE external_id = 'team'`); got != 1 {
		t.Errorf("%d documents named team, want the one written", got)
	}
}

// recordOf is the record a job subject names, for a test that writes what the
// work produced.
func recordOf(t *testing.T, s store.JobSubject) store.RecordRef {
	t.Helper()
	ref, err := s.Record()
	if err != nil {
		t.Fatalf("the subject %q names no record: %v", s.ID, err)
	}
	return ref
}
