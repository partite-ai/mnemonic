package postgres

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/partite-ai/mnemonic"
	"github.com/partite-ai/mnemonic/provider"
	"github.com/partite-ai/mnemonic/provider/model"
	"github.com/partite-ai/mnemonic/store"
)

// A windowExtractor answers one set of facts for each extraction call, in turn,
// and answers a merge call with what it was built with. It stands for the model
// of a provider, which reads chunks and merges facts with one model.
type windowExtractor struct {
	turns  [][]factOut
	every  []factOut
	merges []mergedOut

	// mergeErr is what the call over a boundary fails with, where it is set.
	mergeErr error

	calls  int
	merged []*ask
}

// A mergedOut is one memory that another memory of the window replaces, as a
// model writes it.
type mergedOut struct {
	Memory         string   `json:"memory"`
	Classification string   `json:"classification"`
	DuplicateOf    []string `json:"duplicate_of,omitempty"`
	Reason         string   `json:"reason"`
}

// Ask answers the call of whichever shape it was asked for.
func (w *windowExtractor) Ask(ctx context.Context, r *model.Request, into any) (model.Usage, error) {
	if r.AnswerSchema.Name == "classified_memories" {
		w.merged = append(w.merged, &ask{
			Name: r.AnswerSchema.Name, Instructions: r.Instructions, Input: r.Input,
		})
		if w.mergeErr != nil {
			return model.Usage{}, w.mergeErr
		}
		return answerWith(map[string]any{"memories": w.merges}, into)
	}
	w.calls++
	facts := w.every
	if facts == nil {
		if w.calls > len(w.turns) {
			return model.Usage{}, nil
		}
		facts = w.turns[w.calls-1]
	}
	return answerWith(factsOut{Facts: facts}, into)
}

// twoTurns runs the extraction of a conversation of two turns, where the
// second turn adds a detail to the claim of the first, and returns the store
// and the queue that holds what extraction left behind.
//
// The turns are read by two calls, because the first is extracted before the
// second arrives. The second batch reads the first turn as background, so a
// claim that runs across the two is whole in it, and the fact it writes may be
// a second version of what the first call wrote.
func twoTurns(t *testing.T, x *windowExtractor) (*Store, *mnemonic.Engine, *mnemonic.Engine) {
	t.Helper()
	return twoTurnsUnder(t, x, quiet)
}

// twoTurnsUnder is twoTurns with a failure policy of the caller's choosing.
func twoTurnsUnder(t *testing.T, x *windowExtractor, policy mnemonic.WorkFailurePolicy) (*Store, *mnemonic.Engine, *mnemonic.Engine) {
	t.Helper()
	s, e, q, ingest := aConversationUnder(t, x, policy)
	for _, turn := range theTurns() {
		ingest(turn)
		runExtractionWork(t, e, q, 1)
	}
	return s, e, q
}

// runExtractionWork packs what is waiting, takes the extraction work and runs
// it.
func runExtractionWork(t *testing.T, e *mnemonic.Engine, q *mnemonic.Engine, want int) []mnemonic.WorkItem {
	t.Helper()
	if err := e.PlanExtract(t.Context(), "tenant", scopesOf("tenant")); err != nil {
		t.Fatalf("PlanExtraction() = %v", err)
	}
	items, err := q.TakeWork(t.Context(), 10, mnemonic.WorkFilter{
		Types: []mnemonic.WorkType{mnemonic.WorkTypeExtract},
	})
	if err != nil {
		t.Fatalf("TakeWork() = %v", err)
	}
	if len(items) != want {
		t.Fatalf("took %d pieces of extraction work, want %d", len(items), want)
	}
	for _, item := range items {
		if err := item.Run(t.Context(), scopesOf("tenant")); err != nil {
			t.Fatalf("Run() = %v", err)
		}
	}
	return items
}

// A turn is one thing said in the conversation these tests read.
type turn struct {
	speaker string
	text    string
}

// theTurns are the two turns of that conversation.
func theTurns() []turn {
	return []turn{
		{"Bob", "I painted a watercolour yesterday."},
		{"Nancy", "Looks great! I love the bright colours and abstract designs."},
	}
}

// aConversation returns the store, the queue of the work that ingest leaves,
// and a function that ingests one turn.
func aConversation(t *testing.T, x *windowExtractor, opts ...mnemonic.Option) (*Store, *mnemonic.Engine, *mnemonic.Engine, func(turn)) {
	t.Helper()
	return aConversationUnder(t, x, quiet, opts...)
}

// aConversationUnder is aConversation with a failure policy of the caller's
// choosing.
func aConversationUnder(t *testing.T, x *windowExtractor, policy mnemonic.WorkFailurePolicy, opts ...mnemonic.Option) (*Store, *mnemonic.Engine, *mnemonic.Engine, func(turn)) {
	t.Helper()
	s := open(t)
	e, err := mnemonic.New(s, append([]mnemonic.Option{
		extractsWith(x),
		mnemonic.WithWorkFailurePolicy(policy),
	}, opts...)...)
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	t.Cleanup(func() { e.Close(false) })
	prepare(t)

	said := time.Date(2025, 3, 10, 12, 0, 0, 0, time.UTC)
	at := 0
	return s, e, e, func(one turn) {
		t.Helper()
		at++
		_, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{
			Conversation: "chat",
			Sequence:     int64(at),
			Time:         said,
			Speaker:      &mnemonic.Speaker{Name: one.speaker, Role: mnemonic.SpeakerExternal},
		}, strings.NewReader(one.text))
		if err != nil {
			t.Fatalf("Ingest() = %v", err)
		}
	}
}

// theTwoVersions is what the two calls of that conversation return: the second
// turn states the whole claim, and the first states part of it.
func theTwoVersions() [][]factOut {
	return [][]factOut{
		{{
			Text:     "Bob painted a watercolour on March 9, 2025",
			Class:    "world",
			Entities: []string{"Bob"},
			Sources:  []string{"c1"},
		}},
		{{
			Text:     "Bob painted a watercolour with bright colours and abstract designs on March 9, 2025",
			Class:    "world",
			Entities: []string{"Bob"},
			Sources:  []string{"c1", "c2"},
		}},
	}
}

func TestABatchRecordsAConflictForAFactOfTheChunksBeforeIt(t *testing.T) {
	s, e, q := twoTurns(t, &windowExtractor{turns: theTwoVersions()})

	// The first call read its chunk on its own, so it recorded nothing. The
	// second read a claim that runs across the head of its batch, so it
	// recorded one conflict.
	if got := count(t, s, "SELECT count(*) FROM extraction_conflict"); got != 1 {
		t.Fatalf("%d conflicts, want 1", got)
	}
	if err := e.PlanExtract(t.Context(), "tenant", scopesOf("tenant")); err != nil {
		t.Fatalf("PlanExtraction() = %v", err)
	}
	items, err := q.TakeWork(t.Context(), 10, mnemonic.WorkFilter{
		Types: []mnemonic.WorkType{mnemonic.WorkTypeMergeFacts},
	})
	if err != nil {
		t.Fatalf("TakeWork() = %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("took %d pieces of merge work, want 1", len(items))
	}
	if items[0].Type != mnemonic.WorkTypeMergeFacts {
		t.Errorf("work type = %q, want %q", items[0].Type, mnemonic.WorkTypeMergeFacts)
	}
}

func TestABatchRecordsNoConflictForAFactOfItsOwnChunks(t *testing.T) {
	turns := theTwoVersions()
	// The second call finds a claim of its own turn alone.
	turns[1][0].Sources = []string{"c2"}
	s, _, _ := twoTurns(t, &windowExtractor{turns: turns})

	if got := count(t, s, "SELECT count(*) FROM extraction_conflict"); got != 0 {
		t.Errorf("%d conflicts, want none for facts that each came from the batch", got)
	}
}

func TestABatchWritesAFactOfAChunkBeforeIt(t *testing.T) {
	turns := theTwoVersions()
	// The second call finds a claim that its background chunk holds and its
	// own turn does not. Every call writes what it finds, so the fact is
	// written and the merge decides between it and what the earlier call wrote.
	turns[1][0].Sources = []string{"c1"}
	s, _, _ := twoTurns(t, &windowExtractor{turns: turns})

	if got := count(t, s, "SELECT count(*) FROM facts"); got != 2 {
		t.Errorf("%d facts, want the fact of each call", got)
	}
	if got := count(t, s, "SELECT count(*) FROM extraction_conflict"); got != 1 {
		t.Errorf("%d conflicts, want one for the claim of an earlier chunk", got)
	}
}

func TestOneBatchReadsAWholeConversationInOneCall(t *testing.T) {
	// Both turns are waiting when the planner packs, so one call reads them
	// both and no claim crosses a cut.
	x := &windowExtractor{every: []factOut{{
		Text:     "Bob painted a watercolour with bright colours on March 9, 2025",
		Class:    "world",
		Entities: []string{"Bob"},
		Sources:  []string{"c1", "c2"},
	}}}
	s, e, q, ingest := aConversation(t, x)
	for _, one := range theTurns() {
		ingest(one)
	}
	runExtractionWork(t, e, q, 1)

	if x.calls != 1 {
		t.Errorf("made %d extraction calls, want the one that read both turns", x.calls)
	}
	if got := count(t, s, "SELECT count(*) FROM extraction_conflict"); got != 0 {
		t.Errorf("%d conflicts, want none: one call read the whole claim", got)
	}
	if got := count(t, s, "SELECT count(*) FROM pending_extraction"); got != 0 {
		t.Errorf("%d chunks still wait for extraction, want none", got)
	}
	// The fact is written against the last chunk it names, which is where the
	// claim is complete.
	if got := count(t, s,
		`SELECT count(*) FROM facts f JOIN chunks c ON c.id = f.chunk_id WHERE c.idx = 0
		 AND c.document_id = (SELECT max(id) FROM documents)`); got != 1 {
		t.Error("the fact is not written against the turn that completes it")
	}
}

func TestAMergeWaitsForTheBatchThatHoldsTheOtherHalf(t *testing.T) {
	// Every call finds one claim across the two turns, and a batch of one
	// chunk puts each turn in a call of its own.
	x := &windowExtractor{every: []factOut{{
		Text:     "Bob painted a watercolour with bright colours on March 9, 2025",
		Class:    "world",
		Entities: []string{"Bob"},
		Sources:  []string{"c1", "c2"},
	}}}
	s, e, q, ingest := aConversation(t, x, batchOf(1))
	for _, one := range theTurns() {
		ingest(one)
	}
	if err := e.PlanExtract(t.Context(), "tenant", scopesOf("tenant")); err != nil {
		t.Fatalf("PlanExtraction() = %v", err)
	}

	items, err := q.TakeWork(t.Context(), 2, mnemonic.WorkFilter{
		Types: []mnemonic.WorkType{mnemonic.WorkTypeExtract},
	})
	if err != nil {
		t.Fatalf("TakeWork() = %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("took %d pieces of extraction work, want one for each turn", len(items))
	}
	// Nothing orders the batches of a conversation, so the second turn is read
	// while the first is still waiting.
	if err := items[1].Run(t.Context(), scopesOf("tenant")); err != nil {
		t.Fatalf("Run() = %v", err)
	}
	if got := count(t, s, "SELECT count(*) FROM extraction_conflict"); got != 1 {
		t.Fatalf("%d conflicts, want the one the second batch recorded", got)
	}

	if err := e.PlanExtract(t.Context(), "tenant", scopesOf("tenant")); err != nil {
		t.Fatalf("PlanExtraction() = %v", err)
	}
	waiting, err := q.TakeWork(t.Context(), 10, mnemonic.WorkFilter{
		Types: []mnemonic.WorkType{mnemonic.WorkTypeMergeFacts},
	})
	if err != nil {
		t.Fatalf("TakeWork() = %v", err)
	}
	if len(waiting) != 0 {
		t.Fatalf("took %d pieces of merge work, want none before the other half is read",
			len(waiting))
	}

	// The turn it was waiting for is read, and the conflict is ready to
	// decide.
	if err := items[0].Run(t.Context(), scopesOf("tenant")); err != nil {
		t.Fatalf("Run() = %v", err)
	}
	if err := e.PlanExtract(t.Context(), "tenant", scopesOf("tenant")); err != nil {
		t.Fatalf("PlanExtraction() = %v", err)
	}
	free, err := q.TakeWork(t.Context(), 10, mnemonic.WorkFilter{
		Types: []mnemonic.WorkType{mnemonic.WorkTypeMergeFacts},
	})
	if err != nil {
		t.Fatalf("TakeWork() = %v", err)
	}
	if len(free) != 1 {
		t.Fatalf("took %d pieces of merge work, want the one that is ready", len(free))
	}
	// It reads the facts of both turns, which is what it waited for.
	if err := free[0].Run(t.Context(), scopesOf("tenant")); err != nil {
		t.Fatalf("Run() = %v", err)
	}
	if len(x.merged) != 1 || len(memoryTexts(x.merged[0].Input)) != 2 {
		t.Errorf("the merge read %d memories, want the facts of both turns",
			len(memoryTexts(x.merged[0].Input)))
	}
}

func TestMergingMarksTheFactThatAnotherFactReplaces(t *testing.T) {
	x := &windowExtractor{
		turns:  theTwoVersions(),
		merges: duplicate("f1", "f2", "f2 adds the colours and the style"),
	}
	s, e, q := twoTurns(t, x)
	runMerge(t, e, q)

	// The call read both facts of the window, oldest first.
	if len(x.merged) != 1 {
		t.Fatalf("made %d merge calls, want 1", len(x.merged))
	}
	held := x.merged[0]
	if held.Instructions == "" {
		t.Error("the call carried no instructions from mnemonic")
	}
	memories := memoryTexts(held.Input)
	if len(memories) != 2 {
		t.Fatalf("the call read %d memories, want both facts of the window", len(memories))
	}
	if !strings.HasPrefix(memories[0], "Bob painted a watercolour on") {
		t.Errorf("the first memory of the call is %q, want the oldest one", memories[0])
	}

	if got := count(t, s, "SELECT count(*) FROM facts WHERE state = $1",
		string(store.FactMerged)); got != 1 {
		t.Errorf("%d merged facts, want the thinner version marked", got)
	}
	if got := count(t, s,
		"SELECT count(*) FROM facts WHERE state = $1 AND text LIKE $2",
		string(store.FactActive), "%bright colours%"); got != 1 {
		t.Error("the fuller version is not the one that is active")
	}
	if got := count(t, s, "SELECT count(*) FROM jobs WHERE type = $1",
		string(store.JobMergeFacts)); got != 0 {
		t.Errorf("%d merge jobs left, want none", got)
	}
}

func TestRecallReturnsNoMergedFact(t *testing.T) {
	x := &windowExtractor{
		turns:  theTwoVersions(),
		merges: duplicate("f1", "f2", "f2 says more"),
	}
	s, e, q := twoTurns(t, x)

	before := factsFound(t, s, "watercolour")
	if len(before) != 2 {
		t.Fatalf("a search found %d facts before the merge, want both", len(before))
	}
	runMerge(t, e, q)

	after := factsFound(t, s, "watercolour")
	if len(after) != 1 {
		t.Fatalf("a search found %d facts after the merge, want only the active fact", len(after))
	}

	// Every arm reads the active facts.
	var reached []store.RecordRef
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		entities, err := seedEntities(ctx, tx, after)
		if err != nil {
			return err
		}
		reached, err = tx.SearchText(ctx, store.RecallFilter{
			Types: []store.RecordType{store.RecordFact},
		}, "watercolour", entities, 10)
		return err
	}); err != nil {
		t.Fatalf("SearchText() = %v", err)
	}
	// The entities of the seed reach the facts that share them, and the merged
	// fact is out of every search.
	for _, ref := range reached {
		if ref != after[0] {
			t.Errorf("the search reached %v, want the active fact %v and no merged fact",
				ref, after[0])
		}
	}
}

func TestMergingKeepsAFactThatNothingWouldReplace(t *testing.T) {
	// The model names a fact of no call, and then a pair that replace each
	// other. Neither answer leaves a fact that is kept.
	x := &windowExtractor{
		turns: theTwoVersions(),
		merges: append(duplicate("f1", "f9", "a fact of no call"),
			duplicate("f2", "f2", "itself")...),
	}
	s, e, q := twoTurns(t, x)
	runMerge(t, e, q)

	if got := count(t, s, "SELECT count(*) FROM facts WHERE state = $1",
		string(store.FactActive)); got != 2 {
		t.Errorf("%d active facts, want both kept", got)
	}
}

// runMerge takes the merge work that extraction queued and runs it.
func runMerge(t *testing.T, e *mnemonic.Engine, q *mnemonic.Engine) {
	t.Helper()
	// The conflicts that a batch recorded become work when the planning next
	// runs, which an engine does on a schedule and these tests do themselves.
	if err := e.PlanExtract(t.Context(), "tenant", scopesOf("tenant")); err != nil {
		t.Fatalf("PlanExtraction() = %v", err)
	}
	items, err := q.TakeWork(t.Context(), 10, mnemonic.WorkFilter{
		Types: []mnemonic.WorkType{mnemonic.WorkTypeMergeFacts},
	})
	if err != nil {
		t.Fatalf("TakeWork() = %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("took %d pieces of merge work, want 1", len(items))
	}
	if err := items[0].Run(t.Context(), scopesOf("tenant")); err != nil {
		t.Fatalf("Run() = %v", err)
	}
}

// factsFound returns the facts that a search over words returns.
func factsFound(t *testing.T, s *Store, query string) []store.RecordRef {
	t.Helper()
	var out []store.RecordRef
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		out, err = tx.SearchText(ctx, store.RecallFilter{
			Types: []store.RecordType{store.RecordFact},
		}, query, nil, 10)
		return err
	}); err != nil {
		t.Fatalf("SearchText() = %v", err)
	}
	return out
}

func TestTheSearchByMeaningReturnsNoMergedFact(t *testing.T) {
	s := open(t)
	chunk, pass := factPartition(t, s)
	format := store.EmbeddingFormat{Model: "test", Dimensions: 3}
	vector := []float32{1, 0, 0}

	var ids []store.FactID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		var err error
		ids, err = putFacts(ctx, tx, chunk, pass.Scope, []store.FactInput{
			{
				Text: "Bob painted a watercolour", Class: store.ClassWorld,
				Origin: store.OriginInferred, ObservedAt: time.Now(),
				Embeddings: []store.Embedding{{Format: format, Vector: vector}},
			},
			{
				Text: "Bob painted a watercolour with bright colours", Class: store.ClassWorld,
				Origin: store.OriginInferred, ObservedAt: time.Now(),
				Embeddings: []store.Embedding{{Format: format, Vector: vector}},
			},
		})
		return err
	}); err != nil {
		t.Fatalf("PutFacts() = %v", err)
	}

	nearest := func() []store.RecordRef {
		t.Helper()
		var out []store.RecordRef
		if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
			var err error
			out, err = nearestRefs(ctx, tx, store.RecallFilter{
				Types: []store.RecordType{store.RecordFact},
			}, store.Embedding{Format: format, Vector: vector}, 10)
			return err
		}); err != nil {
			t.Fatalf("SearchEmbedding() = %v", err)
		}
		return out
	}
	if got := nearest(); len(got) != 2 {
		t.Fatalf("the search by meaning found %d facts, want both", len(got))
	}

	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		return tx.MarkMerged(ctx, []store.FactMerge{
			{Fact: ids[0], Into: ids[1], Reason: "the second says more"},
		})
	}); err != nil {
		t.Fatalf("MarkMerged() = %v", err)
	}
	got := nearest()
	if len(got) != 1 || got[0].ID != int64(ids[1]) {
		t.Errorf("the search by meaning found %v, want only the active fact", got)
	}
}

// A clear removes the merge job that holds a conflict of a fact of the scope.
// The fact goes with the clear, and a job left in the queue would compare the
// facts that a backfill writes for the chunk, none of which it was queued for.
func TestClearScopeRemovesTheMergeJobsOfItsFacts(t *testing.T) {
	s := open(t)
	chunk, pass := factPartition(t, s)
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		ids, err := putFacts(ctx, tx, chunk, pass.Scope, []store.FactInput{
			{Text: "Bob moved to Lisbon", Class: store.ClassWorld, Origin: store.OriginStated,
				ObservedAt: time.Now(), Tags: []store.Tag{{Key: allTag.Key, Value: allTag.Value}}, Tokens: 4},
		})
		if err != nil {
			return err
		}
		return tx.WriteConflicts(ctx, []store.ExtractionConflict{{Fact: ids[0], Chunk: chunk}})
	}); err != nil {
		t.Fatalf("WriteConflicts() = %v", err)
	}
	// A conflict is ready once its chunk has been read for the scope of the
	// fact.
	read(t, s, chunk)
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		planned, err := tx.PlanMerges(ctx, storeScopesOf("tenant"))
		if err == nil && planned != 1 {
			t.Errorf("PlanMerges() wrote %d jobs, want the one of the conflict", planned)
		}
		return err
	}); err != nil {
		t.Fatalf("PlanMerges() = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM jobs WHERE type = $1`, string(store.JobMergeFacts)); got != 1 {
		t.Fatalf("%d merge jobs, want the one planned", got)
	}

	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		return tx.ClearScope(ctx, pass.Scope)
	}); err != nil {
		t.Fatalf("ClearScope() = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM jobs WHERE type = $1`, string(store.JobMergeFacts)); got != 0 {
		t.Errorf("%d merge jobs, want none for facts the clear removed", got)
	}
}

func TestFactsOfChunksReadsTheActiveFactsOldestFirst(t *testing.T) {
	s := open(t)
	chunk, pass := factPartition(t, s)

	var ids []store.FactID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		var err error
		ids, err = putFacts(ctx, tx, chunk, pass.Scope, []store.FactInput{
			{Text: "first", Class: store.ClassWorld, Origin: store.OriginInferred, ObservedAt: time.Now()},
			{Text: "second", Class: store.ClassWorld, Origin: store.OriginInferred, ObservedAt: time.Now()},
		})
		return err
	}); err != nil {
		t.Fatalf("PutFacts() = %v", err)
	}

	read := func() []store.Fact {
		t.Helper()
		var out []store.Fact
		if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
			var err error
			out, err = tx.FactsOfChunks(ctx, []store.ChunkID{chunk})
			return err
		}); err != nil {
			t.Fatalf("FactsOfChunks() = %v", err)
		}
		return out
	}
	got := read()
	if len(got) != 2 || got[0].Text != "first" || got[1].Text != "second" {
		t.Fatalf("FactsOfChunks() = %v, want both facts oldest first", got)
	}
	if got[0].State != store.FactActive {
		t.Errorf("a written fact holds the state %q, want %q", got[0].State, store.FactActive)
	}

	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		return tx.MarkMerged(ctx, []store.FactMerge{
			{Fact: ids[0], Into: ids[1], Reason: "the second says more"},
		})
	}); err != nil {
		t.Fatalf("MarkMerged() = %v", err)
	}
	if got := read(); len(got) != 1 || got[0].Text != "second" {
		t.Errorf("FactsOfChunks() = %v, want the merged fact left out", got)
	}
	// The fact that replaced it is recorded, so the chain of versions of one
	// claim reads back.
	var chain []store.Fact
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		chain, err = tx.Facts(ctx, []store.FactID{ids[0]})
		return err
	}); err != nil {
		t.Fatalf("Facts() = %v", err)
	}
	if len(chain) != 1 || chain[0].MergedInto != ids[1] {
		t.Errorf("the merged fact names %v, want the fact that replaced it", chain)
	}
	if chain[0].MergedReason != "the second says more" {
		t.Errorf("the reason is %q, want the one the call gave", chain[0].MergedReason)
	}
	// The row remains, and reading it by identity still finds it.
	var one []store.Fact
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		one, err = tx.Facts(ctx, []store.FactID{ids[0]})
		return err
	}); err != nil {
		t.Fatalf("Facts() = %v", err)
	}
	if len(one) != 1 || one[0].State != store.FactMerged {
		t.Errorf("Facts() = %v, want the row kept with the merged state", one)
	}
}

func TestTheSearchByMeaningReadsTheClassOfTheFilter(t *testing.T) {
	s := open(t)
	chunk, pass := factPartition(t, s)
	format := store.EmbeddingFormat{Model: "test", Dimensions: 3}
	vector := []float32{1, 0, 0}

	var ids []store.FactID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		var err error
		ids, err = putFacts(ctx, tx, chunk, pass.Scope, []store.FactInput{
			{
				Text: "Bob paints watercolours", Class: store.ClassWorld,
				Origin: store.OriginInferred, ObservedAt: time.Now(),
				Embeddings: []store.Embedding{{Format: format, Vector: vector}},
			},
			{
				Text: "Bob showed me a watercolour", Class: store.ClassExperience,
				Origin: store.OriginInferred, ObservedAt: time.Now(),
				Embeddings: []store.Embedding{{Format: format, Vector: vector}},
			},
		})
		return err
	}); err != nil {
		t.Fatalf("PutFacts() = %v", err)
	}

	var got []store.RecordRef
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		got, err = nearestRefs(ctx, tx, store.RecallFilter{
			Types: []store.RecordType{store.RecordFact},
			Class: store.ClassWorld,
		}, store.Embedding{Format: format, Vector: vector}, 10)
		return err
	}); err != nil {
		t.Fatalf("SearchEmbedding() = %v", err)
	}
	if len(got) != 1 || got[0].ID != int64(ids[0]) {
		t.Errorf("the search by meaning found %v, want only the fact of the class the filter names", got)
	}
}

func TestTheSearchByMeaningReadsTheClassOfAnObservation(t *testing.T) {
	// An observation holds one class, and a consolidation pass over one class
	// looks for the observations its facts belong to. An observation of the
	// other class does not match them, whatever its text is near.
	s := open(t)
	_, pass := consolidated(t, s, "Melanie fed the horse a carrot")
	format := store.EmbeddingFormat{Model: "test", Dimensions: 3}
	vector := []float32{1, 0, 0}

	var world store.ObservationID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		for _, o := range []struct {
			class store.Class
			topic string
		}{
			{store.ClassExperience, "Melanie feeding a horse"},
			{store.ClassWorld, "Melanie's pottery"},
		} {
			id, err := tx.CreateObservation(ctx, store.ObservationCreate{
				Scope:      pass.Scope,
				ScopeTag:   allTag,
				Topic:      o.topic,
				Text:       o.topic,
				Class:      o.class,
				Tokens:     8,
				Embeddings: []store.Embedding{{Format: format, Vector: vector}},
			})
			if err != nil {
				return err
			}
			if o.class == store.ClassWorld {
				world = id
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("CreateObservation() = %v", err)
	}

	var got []store.RecordRef
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		got, err = nearestRefs(ctx, tx, store.RecallFilter{
			Types: []store.RecordType{store.RecordObservation},
			Class: store.ClassWorld,
			Tags:  []store.TagMatch{store.MatchTag(allTag.Key, allTag.Value)},
		}, store.Embedding{Format: format, Vector: vector}, 10)
		return err
	}); err != nil {
		t.Fatalf("SearchEmbedding() = %v", err)
	}
	if len(got) != 1 || got[0].ID != int64(world) {
		t.Errorf("the search by meaning found %v, want only the observation of the class the filter names", got)
	}
}

// duplicate is what a model writes for a memory that another memory replaces.
func duplicate(memory, into, why string) []mergedOut {
	return []mergedOut{{
		Memory: memory, Classification: "duplicate",
		DuplicateOf: []string{into}, Reason: why,
	}}
}

// memoryTexts returns what each memory of a merge call says, in the order the
// call reads them.
func memoryTexts(input string) []string {
	var out []string
	for _, m := range memoryTag.FindAllStringSubmatch(input, -1) {
		out = append(out, strings.TrimSpace(m[1]))
	}
	return out
}

var memoryTag = regexp.MustCompile(`(?s)<memory id="[^"]*">(.*?)</memory>`)

// batchOf reads a number of chunks in each call, so that a test can put two
// turns of one conversation in two calls.
func batchOf(chunks int) mnemonic.Option {
	return mnemonic.WithExtractionBatch(mnemonic.ExtractionBatch{
		Chunks: chunks,
		Tokens: mnemonic.DefaultExtractionBatchTokens,
	})
}

// A model that will not read a boundary fails the work. The conflicts leave
// the set, so the planner does not write a second call over them, and the job holds
// the boundary it read for an application that puts it back in the queue.
func TestABoundaryTheModelRefusesFailsTheWorkAndTakesTheConflicts(t *testing.T) {
	x := &windowExtractor{
		turns:    theTwoVersions(),
		mergeErr: &provider.Refusal{Reason: "the content was refused"},
	}
	var held []mnemonic.WorkFailure
	s, e, q := twoTurnsUnder(t, x,
		func(_ context.Context, f mnemonic.WorkFailure) mnemonic.WorkAction {
			held = append(held, f)
			return mnemonic.AbandonWork()
		})
	runMerge(t, e, q)

	if len(x.merged) != 1 {
		t.Fatalf("made %d merge calls, want the one that was refused", len(x.merged))
	}
	if len(held) != 1 {
		t.Fatalf("%d failures, want the one the refusal produced", len(held))
	}
	if !held[0].Refused {
		t.Errorf("the failure reads %+v, want Refused", held[0])
	}
	if got := count(t, s, "SELECT count(*) FROM extraction_conflict"); got != 0 {
		t.Errorf("%d conflicts left, want none after a refusal", got)
	}
	if got := count(t, s, "SELECT count(*) FROM failed_jobs"); got != 1 {
		t.Errorf("%d failed jobs, want the refused boundary", got)
	}
	// Nothing was merged: both versions of the claim stay active.
	if got := count(t, s, "SELECT count(*) FROM facts WHERE state = $1",
		string(store.FactMerged)); got != 0 {
		t.Errorf("%d merged facts, want none", got)
	}

	// The planner does not write a second call over the same boundary.
	if err := e.PlanExtract(t.Context(), "tenant", scopesOf("tenant")); err != nil {
		t.Fatalf("PlanExtraction() = %v", err)
	}
	items, err := q.TakeWork(t.Context(), 10, mnemonic.WorkFilter{
		Types: []mnemonic.WorkType{mnemonic.WorkTypeMergeFacts},
	})
	if err != nil {
		t.Fatalf("TakeWork() = %v", err)
	}
	if len(items) != 0 {
		t.Errorf("%d pieces of merge work on a second pass, want none", len(items))
	}
	if len(x.merged) != 1 {
		t.Errorf("the model was asked %d times, want the one call", len(x.merged))
	}
}
