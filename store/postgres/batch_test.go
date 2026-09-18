package postgres

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/partite-ai/mnemonic"
	"github.com/partite-ai/mnemonic/provider"
	"github.com/partite-ai/mnemonic/provider/model"
	"github.com/partite-ai/mnemonic/store"
)

// a reader answers every extraction call with one fact, and keeps the chunks
// each call read.
type reader struct {
	calls [][]string
}

func (r *reader) Ask(_ context.Context, req *model.Request, into any) (model.Usage, error) {
	if req.AnswerSchema.Name != "facts" {
		return model.Usage{}, nil
	}
	r.calls = append(r.calls, sourceText.FindAllString(req.Input, -1))
	return answerWith(factsOut{Facts: []factOut{{
		Text: "a claim", Class: "world"}}}, into)
}

// batching returns an engine whose work a test drives itself.
func batching(t *testing.T, s *Store, x model.Model, opts ...mnemonic.Option) (*mnemonic.Engine, mnemonic.WorkQueue, func(mnemonic.DocumentInput, string)) {
	t.Helper()
	return batchingUnder(t, s, x, quiet, opts...)
}

// batchingUnder is batching with a failure policy of the caller's choosing.
func batchingUnder(t *testing.T, s *Store, x model.Model, policy mnemonic.WorkFailurePolicy, opts ...mnemonic.Option) (*mnemonic.Engine, mnemonic.WorkQueue, func(mnemonic.DocumentInput, string)) {
	t.Helper()
	queue := make(chan mnemonic.WorkQueue, 1)
	e, err := mnemonic.New(s, append([]mnemonic.Option{
		extractsWith(x),
		mnemonic.WithoutSweeps(),
		mnemonic.WithWorkFailurePolicy(policy),
		mnemonic.WithWorkDispatcher(func(_ context.Context, q mnemonic.WorkQueue) { queue <- q }),
	}, opts...)...)
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	t.Cleanup(func() { e.Close(false) })
	prepare(t, e)
	return e, <-queue, func(d mnemonic.DocumentInput, text string) {
		t.Helper()
		if _, err := e.Ingest(t.Context(), "tenant", d, strings.NewReader(text)); err != nil {
			t.Fatalf("Ingest() = %v", err)
		}
	}
}

// extracted packs what is waiting, takes every piece of extraction work and
// runs it.
func extracted(t *testing.T, e *mnemonic.Engine, q mnemonic.WorkQueue) int {
	t.Helper()
	if err := e.PlanExtraction(t.Context()); err != nil {
		t.Fatalf("PlanExtraction() = %v", err)
	}
	items, err := q.TakeWork(t.Context(), 10, mnemonic.WorkFilter{
		Types: []mnemonic.WorkType{mnemonic.WorkTypeExtract},
	})
	if err != nil {
		t.Fatalf("TakeWork() = %v", err)
	}
	for _, item := range items {
		if err := item.Run(t.Context()); err != nil {
			t.Fatalf("Run() = %v", err)
		}
	}
	return len(items)
}

func TestABatchHoldsTheTurnsOfOneConversation(t *testing.T) {
	s := open(t)
	x := &reader{}
	e, q, ingest := batching(t, s, x)
	for i, text := range []string{"one.", "two.", "three."} {
		ingest(mnemonic.DocumentInput{Conversation: "chat", Sequence: int64(i + 1)}, text)
	}
	// A turn of another conversation, which shares no call with them.
	ingest(mnemonic.DocumentInput{Conversation: "other", Sequence: 1}, "elsewhere.")

	if got := extracted(t, e, q); got != 2 {
		t.Fatalf("%d pieces of extraction work, want one for each conversation", got)
	}
	if len(x.calls) != 2 {
		t.Fatalf("made %d extraction calls, want 2", len(x.calls))
	}
	if len(x.calls[0]) != 3 {
		t.Errorf("the first call read %d chunks, want the three turns of the conversation",
			len(x.calls[0]))
	}
	if len(x.calls[1]) != 1 {
		t.Errorf("the second call read %d chunks, want the turn of the other conversation",
			len(x.calls[1]))
	}
	if got := count(t, s, `SELECT count(*) FROM pending_extraction`); got != 0 {
		t.Errorf("%d chunks still wait for extraction, want none", got)
	}
}

// A scope that selects some turns of a conversation and not others leaves a
// gap between the turns it selects. The turns on either side of the gap are
// not consecutive, so no call reads them side by side: a call that read
// "Should we cancel the Lisbon trip?" straight before "OK, let's do that."
// would miss the turn that answered the question.
func TestABatchDoesNotSpanATurnTheScopeDoesNotSelect(t *testing.T) {
	s := open(t)
	x := &reader{}
	e, q, ingest := batching(t, s, x)
	if _, err := e.CreateScope(t.Context(), "tenant", mnemonic.ScopeCreateInput{Key: "user", Name: "The user"}); err != nil {
		t.Fatalf("CreateScope() = %v", err)
	}
	bob := []mnemonic.Tag{{Key: "user", Value: "bob"}}
	ingest(mnemonic.DocumentInput{Conversation: "chat", Sequence: 1, Tags: bob}, "Should we cancel the Lisbon trip?")
	ingest(mnemonic.DocumentInput{Conversation: "chat", Sequence: 2}, "No, Dana still wants to go.")
	ingest(mnemonic.DocumentInput{Conversation: "chat", Sequence: 3, Tags: bob}, "OK, let's do that.")

	extracted(t, e, q)
	for i, call := range x.calls {
		if len(call) != 1 {
			t.Errorf("call %d read %d chunks, want each turn on its own: %v", i, len(call), call)
		}
	}
	if got := count(t, s, `SELECT count(*) FROM pending_extraction`); got != 0 {
		t.Errorf("%d chunks still wait for extraction, want none", got)
	}
}

// A clear removes the extraction of the scope that has not run: the chunks that
// wait for it and the job that holds them. That job was planned under the
// instructions a reprocess replaces, and a backfill that follows the clear
// queues the chunk again, so the job would write a second set of facts for it.
// The extraction of another scope is left as it was.
func TestClearScopeRemovesTheExtractionOfTheScopeThatHasNotRun(t *testing.T) {
	s := open(t)
	x := &reader{}
	e, q, ingest := batching(t, s, x)
	user, err := e.CreateScope(t.Context(), "tenant", mnemonic.ScopeCreateInput{
		Key: "user", Name: "The user", ExtractionInstructions: "what the user said",
	})
	if err != nil {
		t.Fatalf("CreateScope() = %v", err)
	}
	ingest(mnemonic.DocumentInput{Tags: []mnemonic.Tag{{Key: "user", Value: "bob"}}}, "Bob moved to Lisbon.")
	if err := e.PlanExtraction(t.Context()); err != nil {
		t.Fatalf("PlanExtraction() = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM jobs WHERE type = 'extract'`); got != 2 {
		t.Fatalf("%d extraction jobs, want one for each set of instructions", got)
	}

	if err := e.ClearScope(t.Context(), "tenant", user.ID); err != nil {
		t.Fatalf("ClearScope() = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM pending_extraction WHERE scope_id = $1`, int64(user.ID)); got != 0 {
		t.Errorf("%d chunks wait for the cleared scope, want none", got)
	}
	if got := count(t, s, `SELECT count(*) FROM jobs WHERE type = 'extract'`); got != 1 {
		t.Errorf("%d extraction jobs, want the one of the unsliced scope", got)
	}
	if got := count(t, s, `SELECT count(*) FROM pending_extraction
		WHERE scope_id <> $1 AND job_id IS NOT NULL`, int64(user.ID)); got != 1 {
		t.Errorf("%d chunks of the unsliced scope held by a job, want the one planned", got)
	}

	extracted(t, e, q)
	if got := count(t, s, `SELECT count(*) FROM facts WHERE scope_id = $1`, int64(user.ID)); got != 0 {
		t.Errorf("%d facts of the cleared scope, want none from work planned before the clear", got)
	}
	if got := count(t, s, `SELECT count(*) FROM facts WHERE scope_id <> $1`, int64(user.ID)); got != 1 {
		t.Errorf("%d facts of the unsliced scope, want the one its job wrote", got)
	}
}

// One job reads a chunk for every scope of one set of instructions. A clear of
// one of those scopes removes the job, and the chunks of the other scope return
// to the pending set, where a planner packs them again.
func TestClearScopeReturnsTheChunksOfAJobItSharedToThePendingSet(t *testing.T) {
	s := open(t)
	x := &reader{}
	e, q, ingest := batching(t, s, x)
	user, err := e.CreateScope(t.Context(), "tenant", mnemonic.ScopeCreateInput{Key: "user", Name: "The user"})
	if err != nil {
		t.Fatalf("CreateScope() = %v", err)
	}
	ingest(mnemonic.DocumentInput{Tags: []mnemonic.Tag{{Key: "user", Value: "bob"}}}, "Bob moved to Lisbon.")
	if err := e.PlanExtraction(t.Context()); err != nil {
		t.Fatalf("PlanExtraction() = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM jobs WHERE type = 'extract'`); got != 1 {
		t.Fatalf("%d extraction jobs, want one job for both scopes", got)
	}

	if err := e.ClearScope(t.Context(), "tenant", user.ID); err != nil {
		t.Fatalf("ClearScope() = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM jobs WHERE type = 'extract'`); got != 0 {
		t.Errorf("%d extraction jobs, want the shared job gone", got)
	}
	if got := count(t, s, `SELECT count(*) FROM pending_extraction WHERE job_id IS NULL`); got != 1 {
		t.Errorf("%d chunks wait in the pending set, want the one of the unsliced scope", got)
	}

	if got := extracted(t, e, q); got != 1 {
		t.Fatalf("%d pieces of extraction work, want the one the planner packed again", got)
	}
	if got := count(t, s, `SELECT count(*) FROM facts WHERE scope_id = $1`, int64(user.ID)); got != 0 {
		t.Errorf("%d facts of the cleared scope, want none", got)
	}
	if got := count(t, s, `SELECT count(*) FROM facts WHERE scope_id <> $1`, int64(user.ID)); got != 1 {
		t.Errorf("%d facts of the unsliced scope, want the one its work wrote", got)
	}
}

// A job that a claimant took before the clear loses its claim with the clear,
// so the facts it writes for the cleared scope do not commit.
func TestAJobRunningAtAClearWritesNothing(t *testing.T) {
	s := open(t)
	x := &reader{}
	e, q, ingest := batching(t, s, x)
	user, err := e.CreateScope(t.Context(), "tenant", mnemonic.ScopeCreateInput{
		Key: "user", Name: "The user", ExtractionInstructions: "what the user said",
	})
	if err != nil {
		t.Fatalf("CreateScope() = %v", err)
	}
	ingest(mnemonic.DocumentInput{Tags: []mnemonic.Tag{{Key: "user", Value: "bob"}}}, "Bob moved to Lisbon.")
	if err := e.PlanExtraction(t.Context()); err != nil {
		t.Fatalf("PlanExtraction() = %v", err)
	}
	items, err := q.TakeWork(t.Context(), 10, mnemonic.WorkFilter{
		Types: []mnemonic.WorkType{mnemonic.WorkTypeExtract},
	})
	if err != nil {
		t.Fatalf("TakeWork() = %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("took %d pieces of extraction work, want 2", len(items))
	}

	if err := e.ClearScope(t.Context(), "tenant", user.ID); err != nil {
		t.Fatalf("ClearScope() = %v", err)
	}
	for _, item := range items {
		// The work of the cleared scope fails to commit, and the failure is
		// what this test is about.
		_ = item.Run(t.Context())
	}
	if got := count(t, s, `SELECT count(*) FROM facts WHERE scope_id = $1`, int64(user.ID)); got != 0 {
		t.Errorf("%d facts of the cleared scope, want none from a job whose claim the clear took", got)
	}
	if got := count(t, s, `SELECT count(*) FROM facts WHERE scope_id <> $1`, int64(user.ID)); got != 1 {
		t.Errorf("%d facts of the unsliced scope, want the one its job wrote", got)
	}
}

func TestADocumentWithNoConversationIsReadOnItsOwn(t *testing.T) {
	s := open(t)
	x := &reader{}
	e, q, ingest := batching(t, s, x)
	ingest(mnemonic.DocumentInput{}, "the first reference.")
	ingest(mnemonic.DocumentInput{}, "the second reference.")

	// Reference material shares a call with nothing: two documents that belong
	// to no conversation say nothing about each other.
	if got := extracted(t, e, q); got != 2 {
		t.Fatalf("%d pieces of extraction work, want one for each document", got)
	}
	for i, call := range x.calls {
		if len(call) != 1 {
			t.Errorf("call %d read %d chunks, want the one document", i, len(call))
		}
	}
}

func TestABatchOfOneDocumentHoldsEveryChunkOfIt(t *testing.T) {
	s := open(t)
	x := &reader{}
	e, q, ingest := batching(t, s, x, mnemonic.WithChunkBudget(30))
	ingest(mnemonic.DocumentInput{}, strings.Repeat("word ", 100))

	chunks := count(t, s, `SELECT count(*) FROM chunks`)
	if chunks < 5 {
		t.Fatalf("%d chunks, want several", chunks)
	}
	if got := extracted(t, e, q); got != 1 {
		t.Fatalf("%d pieces of extraction work, want the one batch of the document", got)
	}
	if len(x.calls) != 1 || int64(len(x.calls[0])) != chunks {
		t.Errorf("the call read %d chunks, want every one of the %d", len(x.calls[0]), chunks)
	}
}

func TestTheBudgetCutsABatch(t *testing.T) {
	s := open(t)
	x := &reader{}
	e, q, ingest := batching(t, s, x, batchOf(2))
	for i, text := range []string{"one.", "two.", "three.", "four.", "five."} {
		ingest(mnemonic.DocumentInput{Conversation: "chat", Sequence: int64(i + 1)}, text)
	}

	if got := extracted(t, e, q); got != 3 {
		t.Fatalf("%d pieces of extraction work, want three batches of two turns at most", got)
	}
	for i, want := range []int{2, 2, 1} {
		if len(x.calls[i]) != want {
			t.Errorf("call %d read %d chunks, want %d", i, len(x.calls[i]), want)
		}
	}
}

func TestWhatIsWaitingWhenThePlanningRunsIsWhatABatchHolds(t *testing.T) {
	s := open(t)
	x := &reader{}
	e, q, ingest := batching(t, s, x)
	ingest(mnemonic.DocumentInput{Conversation: "chat", Sequence: 1}, "one.")

	// The planning packs what is waiting at the moment it runs, so the first
	// turn is read on its own and the turn that follows it is a batch of its
	// own with the first as background.
	if got := extracted(t, e, q); got != 1 {
		t.Fatalf("%d pieces of extraction work, want the one turn that was waiting", got)
	}
	ingest(mnemonic.DocumentInput{Conversation: "chat", Sequence: 2}, "two.")
	if got := extracted(t, e, q); got != 1 {
		t.Fatalf("%d pieces of extraction work, want the turn that arrived after", got)
	}
	if len(x.calls) != 2 || len(x.calls[1]) != 1 {
		t.Errorf("the second call read %d chunks, want the one turn", len(x.calls[1]))
	}
}

// a picky model refuses any call that reads more than a number of chunks, in
// the way that a model refuses a call whose answer would be too long.
type picky struct {
	most  int
	calls [][]string
}

func (p *picky) Ask(_ context.Context, req *model.Request, into any) (model.Usage, error) {
	if req.AnswerSchema.Name != "facts" {
		return model.Usage{}, nil
	}
	read := sourceText.FindAllString(req.Input, -1)
	p.calls = append(p.calls, read)
	if len(read) > p.most {
		return model.Usage{}, &provider.Refusal{Reason: "too much at one time"}
	}
	facts := make([]factOut, len(read))
	for i := range read {
		facts[i] = factOut{
			Text: "a claim", Class: "world", Sources: []string{"c" + strconv.Itoa(i+1)},
		}
	}
	return answerWith(factsOut{Facts: facts}, into)
}

// down is a model whose service fails every call. The failure is not a
// refusal, so the same call may pass later.
type down struct{}

func (down) Ask(context.Context, *model.Request, any) (model.Usage, error) {
	return model.Usage{}, errors.New("the service is down")
}

// Work that is abandoned for a reason other than a refusal is not kept in the
// failed list. Its chunks return to the pending set, and the planner writes the
// batch again, so a job put back by hand would read them a second time.
func TestExtractionAbandonedForAnotherReasonIsNotKept(t *testing.T) {
	s := open(t)
	e, q, ingest := batchingUnder(t, s, down{},
		func(context.Context, mnemonic.WorkFailure) mnemonic.WorkAction {
			return mnemonic.AbandonWork()
		})
	ingest(mnemonic.DocumentInput{Conversation: "chat", Sequence: 1}, "one.")

	if got := extracted(t, e, q); got != 1 {
		t.Fatalf("%d pieces of extraction work, want the one batch", got)
	}
	if got := count(t, s, `SELECT count(*) FROM failed_jobs`); got != 0 {
		t.Errorf("%d failed jobs, want none for work the planner writes again", got)
	}
	if got := count(t, s, `SELECT count(*) FROM jobs WHERE type = $1`, string(store.JobExtract)); got != 0 {
		t.Errorf("%d extraction jobs in the queue, want the abandoned batch gone", got)
	}
	if got := count(t, s, `SELECT count(*) FROM pending_extraction WHERE job_id IS NULL`); got != 1 {
		t.Errorf("%d chunks wait with no job, want the chunk of the abandoned batch", got)
	}
	if got := extracted(t, e, q); got != 1 {
		t.Errorf("%d pieces of work on a second pass, want the batch planned again", got)
	}
}

// A refusal fails the work. The batch is not taken apart, and nothing is written
// against a chunk a model never read. The chunks leave the pending set and the
// job is kept, so putting it back in the queue runs the batch again.
func TestARefusedBatchFailsTheWork(t *testing.T) {
	s := open(t)
	x := &picky{most: 1}
	var held []mnemonic.WorkFailure
	e, q, ingest := batchingUnder(t, s, x,
		func(_ context.Context, f mnemonic.WorkFailure) mnemonic.WorkAction {
			held = append(held, f)
			return mnemonic.AbandonWork()
		})
	for i, text := range []string{"one.", "two.", "three.", "four."} {
		ingest(mnemonic.DocumentInput{Conversation: "chat", Sequence: int64(i + 1)}, text)
	}

	if got := extracted(t, e, q); got != 1 {
		t.Fatalf("%d pieces of extraction work, want the one batch", got)
	}
	if len(x.calls) != 1 || len(x.calls[0]) != 4 {
		t.Errorf("the model was asked %d times, want the one call over the whole batch", len(x.calls))
	}
	if len(held) != 1 {
		t.Fatalf("%d failures, want the one the refusal produced", len(held))
	}
	if !held[0].Refused {
		t.Errorf("the failure reads %+v, want Refused", held[0])
	}
	if got := count(t, s, `SELECT count(*) FROM facts`); got != 0 {
		t.Errorf("%d facts, want none from a batch the model refused", got)
	}
	// The chunks leave the pending set and the job goes to the failed table,
	// so the planner writes no second call over them.
	if got := count(t, s, `SELECT count(*) FROM pending_extraction`); got != 0 {
		t.Errorf("%d chunks wait for extraction, want none after a refusal", got)
	}
	if got := count(t, s, `SELECT count(*) FROM failed_jobs`); got != 1 {
		t.Errorf("%d failed jobs, want the refused batch", got)
	}
	if got := extracted(t, e, q); got != 0 {
		t.Errorf("%d pieces of work on a second pass, want none", got)
	}
	if len(x.calls) != 1 {
		t.Errorf("the model was asked %d times over two passes, want the one call", len(x.calls))
	}

	// The failed job names the chunks it read, so an application puts it back
	// in the queue and the batch runs again.
	failed, err := e.FailedWork(t.Context(), mnemonic.FailedWorkSearch{})
	if err != nil {
		t.Fatalf("FailedWork() = %v", err)
	}
	if len(failed.Records) != 1 {
		t.Fatalf("%d failed records, want the refused batch", len(failed.Records))
	}
	if err := e.RequeueWork(t.Context(), []mnemonic.WorkID{failed.Records[0].ID}); err != nil {
		t.Fatalf("RequeueWork() = %v", err)
	}
	x.most = 4
	items, err := q.TakeWork(t.Context(), 10, mnemonic.WorkFilter{
		Types: []mnemonic.WorkType{mnemonic.WorkTypeExtract},
	})
	if err != nil {
		t.Fatalf("TakeWork() = %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("%d pieces of work after the requeue, want the batch", len(items))
	}
	if err := items[0].Run(t.Context()); err != nil {
		t.Fatalf("Run() = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM facts`); got != 4 {
		t.Errorf("%d facts after the requeue, want the one of each chunk", got)
	}
}
