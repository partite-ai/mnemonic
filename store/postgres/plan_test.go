package postgres

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/partite-ai/mnemonic"
	"github.com/partite-ai/mnemonic/internal/jobs"
	"github.com/partite-ai/mnemonic/store"
)

// everything is a run that packs the whole set into batches of any size.
var everything = store.ExtractionPlan{Chunks: 1000, Tokens: 1_000_000}

// plan runs one planning run of extraction and returns how many jobs it wrote.
func plan(t *testing.T, s *Store, p store.ExtractionPlan) int {
	t.Helper()
	var planned int
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		var err error
		planned, err = tx.PlanExtraction(ctx, p, storeScopesOf("tenant"))
		return err
	}); err != nil {
		t.Fatalf("PlanExtraction() = %v", err)
	}
	return planned
}

// A plannedJob is one job a planning run wrote: its subject and its payload.
type plannedJob struct {
	subject int64
	payload []byte
}

// plannedJobs returns the jobs of one type, in the order they were written.
func plannedJobs(t *testing.T, s *Store, typ store.JobType) []plannedJob {
	t.Helper()
	var out []plannedJob
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		for row, err := range tx.(*readTx).conn.Query(ctx,
			`SELECT subject_id::bigint, payload FROM jobs WHERE type = $1 ORDER BY id`, string(typ)) {
			if err != nil {
				return err
			}
			var j plannedJob
			if err := row.Scan(&j.subject, &j.payload); err != nil {
				return err
			}
			out = append(out, j)
		}
		return nil
	}); err != nil {
		t.Fatalf("read the jobs: %v", err)
	}
	return out
}

// batches returns the chunks of each extraction job, in the order the jobs
// were written.
func batches(t *testing.T, s *Store) [][]store.ChunkID {
	t.Helper()
	var out [][]store.ChunkID
	for _, j := range plannedJobs(t, s, store.JobExtract) {
		payload, err := jobs.DecodeExtract(j.payload)
		if err != nil {
			t.Fatalf("DecodeExtract() = %v", err)
		}
		out = append(out, payload.Chunks)
	}
	return out
}

// ingestAt writes one document and returns its chunks, in the order of their
// place in it.
func ingestAt(t *testing.T, e *mnemonic.Engine, s *Store, d mnemonic.DocumentInput, text string) []store.ChunkID {
	t.Helper()
	id, err := e.Ingest(t.Context(), "tenant", d, strings.NewReader(text))
	if err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	fanOut(t, s)
	var out []store.ChunkID
	for _, c := range chunksOfDocument(t, s, store.DocumentID(id)) {
		out = append(out, c.ID)
	}
	return out
}

// fanOut matches the documents that no planning run has read against the scopes
// the test declared, and marks them read. It is the first half of a planning
// run: it leaves the chunks waiting and packs no batch, so a test can take a
// chunk out of the set before the batches are cut.
func fanOut(t *testing.T, s *Store) {
	t.Helper()
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		c := tx.(*writeTx).conn
		pid, err := c.partitionID(ctx)
		if err != nil {
			return err
		}
		held, err := scopesJSON(storeScopesOf("tenant"))
		if err != nil {
			return err
		}
		if err := c.q.extraction.InsertPlannedPendingExtraction(ctx, held, pid,
			stamp(time.Now())); err != nil {
			return err
		}
		return c.q.extraction.MarkDocumentsExtracted(ctx, pid)
	}); err != nil {
		t.Fatalf("fan a document out to its scopes: %v", err)
	}
}

// read takes a chunk out of the pending set, the way a batch that read it
// does.
func read(t *testing.T, s *Store, chunk store.ChunkID) {
	t.Helper()
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		_, err := tx.(*writeTx).conn.Exec(ctx, `DELETE FROM pending_extraction WHERE chunk_id = $1`, int64(chunk))
		return err
	}); err != nil {
		t.Fatalf("remove a chunk from the pending set: %v", err)
	}
}

// A batch holds the chunks in the order they were said, whatever order they
// arrived in, and its job names the first of them and the scopes it reads.
func TestAPlannedBatchHoldsItsChunksInTheOrderTheyWereSaid(t *testing.T) {
	s := open(t)
	e, _, _ := batching(t, s, &reader{})
	second := ingestAt(t, e, s, mnemonic.DocumentInput{Conversation: "chat", Sequence: 2}, "two.")
	first := ingestAt(t, e, s, mnemonic.DocumentInput{Conversation: "chat", Sequence: 1}, "one.")

	if got := plan(t, s, everything); got != 1 {
		t.Fatalf("PlanExtraction() wrote %d jobs, want the one batch of the conversation", got)
	}
	held := plannedJobs(t, s, store.JobExtract)
	payload, err := jobs.DecodeExtract(held[0].payload)
	if err != nil {
		t.Fatalf("DecodeExtract() = %v", err)
	}
	if want := []store.ChunkID{first[0], second[0]}; !slices.Equal(payload.Chunks, want) {
		t.Errorf("the batch holds %v, want %v in the order they were said", payload.Chunks, want)
	}
	if held[0].subject != int64(first[0]) {
		t.Errorf("the subject of the job is %d, want the first chunk %d", held[0].subject, first[0])
	}
	all := allScope(t, "tenant")
	if !slices.Equal(payload.Scopes, []store.ScopeID{store.ScopeID(all.ID)}) {
		t.Errorf("the batch reads the scopes %v, want the unsliced scope %s", payload.Scopes, all.ID)
	}
	if got := count(t, s, `SELECT count(*) FROM pending_extraction WHERE job_id IS NULL OR batch_key IS NOT NULL`); got != 0 {
		t.Errorf("%d rows are free or still hold the key of a batch, want each held and no key left", got)
	}
}

// Two chunks share a batch only where nothing of the conversation is between
// them: the next chunk of a document, or the first chunk of the document
// straight after, following the last chunk of the one before.
func TestAPlannedBatchIsCutWhereSomethingIsBetweenTwoChunks(t *testing.T) {
	long := "The first part of the turn is here. The second part of the turn is here."
	for _, c := range []struct {
		name string
		// setup writes the documents and takes out of the set the chunks that a
		// batch read already. It returns the chunks that wait, in order.
		setup func(t *testing.T, e *mnemonic.Engine, s *Store) []store.ChunkID
		want  []int // the chunks of each batch, as places in what waits
	}{
		{
			name: "nothing between",
			setup: func(t *testing.T, e *mnemonic.Engine, s *Store) []store.ChunkID {
				one := ingestAt(t, e, s, mnemonic.DocumentInput{Conversation: "chat", Sequence: 1}, long)
				two := ingestAt(t, e, s, mnemonic.DocumentInput{Conversation: "chat", Sequence: 2}, "two.")
				return append(one, two...)
			},
			want: []int{3},
		},
		{
			name: "a chunk of the same document read already",
			setup: func(t *testing.T, e *mnemonic.Engine, s *Store) []store.ChunkID {
				one := ingestAt(t, e, s, mnemonic.DocumentInput{Conversation: "chat", Sequence: 1},
					long+" The third part of the turn is here.")
				read(t, s, one[1])
				return []store.ChunkID{one[0], one[2]}
			},
			want: []int{1, 1},
		},
		{
			name: "the last chunk of the document before read already",
			setup: func(t *testing.T, e *mnemonic.Engine, s *Store) []store.ChunkID {
				one := ingestAt(t, e, s, mnemonic.DocumentInput{Conversation: "chat", Sequence: 1}, long)
				two := ingestAt(t, e, s, mnemonic.DocumentInput{Conversation: "chat", Sequence: 2}, "two.")
				read(t, s, one[1])
				return []store.ChunkID{one[0], two[0]}
			},
			want: []int{1, 1},
		},
		{
			name: "the first chunk of the document after read already",
			setup: func(t *testing.T, e *mnemonic.Engine, s *Store) []store.ChunkID {
				one := ingestAt(t, e, s, mnemonic.DocumentInput{Conversation: "chat", Sequence: 1}, "one.")
				two := ingestAt(t, e, s, mnemonic.DocumentInput{Conversation: "chat", Sequence: 2}, long)
				read(t, s, two[0])
				return []store.ChunkID{one[0], two[1]}
			},
			want: []int{1, 1},
		},
		{
			name: "a document between that holds no chunk",
			setup: func(t *testing.T, e *mnemonic.Engine, s *Store) []store.ChunkID {
				one := ingestAt(t, e, s, mnemonic.DocumentInput{Conversation: "chat", Sequence: 1}, "one.")
				ingestAt(t, e, s, mnemonic.DocumentInput{Conversation: "chat", Sequence: 2}, "   ")
				three := ingestAt(t, e, s, mnemonic.DocumentInput{Conversation: "chat", Sequence: 3}, "three.")
				return []store.ChunkID{one[0], three[0]}
			},
			want: []int{1, 1},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := open(t)
			e, _, _ := batching(t, s, &reader{}, mnemonic.WithChunkBudget(40))
			waiting := c.setup(t, e, s)

			plan(t, s, everything)
			var want [][]store.ChunkID
			at := 0
			for _, n := range c.want {
				want = append(want, waiting[at:at+n])
				at += n
			}
			if got := batches(t, s); !slices.EqualFunc(got, want, slices.Equal) {
				t.Errorf("the batches hold %v, want %v", got, want)
			}
		})
	}
}

// Scopes share a call where they hold the same instructions and the same
// vocabulary, and the chunks that wait for them share one batch.
func TestScopesShareABatchWhereTheyHoldTheSameInstructionsAndVocabulary(t *testing.T) {
	topic := []mnemonic.Label{{Key: "topic", Values: []mnemonic.LabelValue{{Value: "work"}}}}
	mood := []mnemonic.Label{{Key: "mood", Values: []mnemonic.LabelValue{{Value: "glad"}}}}

	for _, c := range []struct {
		name       string
		user, team mnemonic.Scope
		want       int
	}{
		{"no vocabulary and the same instructions",
			mnemonic.Scope{}, mnemonic.Scope{}, 1},
		{"one vocabulary between them",
			mnemonic.Scope{Labels: topic}, mnemonic.Scope{}, 2},
		{"the same vocabulary",
			mnemonic.Scope{Labels: topic}, mnemonic.Scope{Labels: topic}, 1},
		{"different vocabularies",
			mnemonic.Scope{Labels: topic}, mnemonic.Scope{Labels: mood}, 2},
		{"the same vocabulary but different instructions",
			mnemonic.Scope{Labels: topic, ExtractionInstructions: "note the deadlines"},
			mnemonic.Scope{Labels: topic}, 2},
		// A call is one request to one model, so two scopes that ask for
		// different models ask for different calls.
		{"the same instructions but different models",
			mnemonic.Scope{ExtractionModel: "fast"},
			mnemonic.Scope{ExtractionModel: "careful"}, 2},
		{"the same instructions and the same model",
			mnemonic.Scope{ExtractionModel: "fast"},
			mnemonic.Scope{ExtractionModel: "fast"}, 1},
		{"one model id between them",
			mnemonic.Scope{ExtractionModel: "fast"},
			mnemonic.Scope{}, 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := open(t)
			e, _, _ := batching(t, s, &reader{})
			c.user.Key, c.team.Key = "user", "team"
			// The unsliced scope of the partition is left out, so the batches
			// are the ones these two scopes ask for.
			forgetScopes()
			declareScope(t, "tenant", c.user)
			declareScope(t, "tenant", c.team)
			ingestAt(t, e, s, mnemonic.DocumentInput{Tags: []mnemonic.Tag{
				{Key: "user", Value: "bob"}, {Key: "team", Value: "eng"},
			}}, "Bob ships the release.")

			if got := plan(t, s, everything); got != c.want {
				t.Errorf("PlanExtraction() wrote %d jobs, want %d", got, c.want)
			}
		})
	}
}

// A batch is closed when it holds its budget of chunks or of tokens, and the
// chunk after it opens the next.
func TestAPlannedBatchIsClosedAtItsBudget(t *testing.T) {
	for _, c := range []struct {
		name   string
		budget store.ExtractionPlan
		want   []int
	}{
		{"of chunks", store.ExtractionPlan{Chunks: 2, Tokens: 1_000_000}, []int{2, 2, 1}},
		{"of tokens", store.ExtractionPlan{Chunks: 100, Tokens: 1}, []int{1, 1, 1, 1, 1}},
		{"that nothing meets", everything, []int{5}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := open(t)
			e, _, _ := batching(t, s, &reader{})
			for i, text := range []string{"one.", "two.", "three.", "four.", "five."} {
				ingestAt(t, e, s, mnemonic.DocumentInput{Conversation: "chat", Sequence: int64(i + 1)}, text)
			}
			plan(t, s, c.budget)
			var sizes []int
			for _, b := range batches(t, s) {
				sizes = append(sizes, len(b))
			}
			if !slices.Equal(sizes, c.want) {
				t.Errorf("the batches hold %v chunks, want %v", sizes, c.want)
			}
		})
	}
}

// One run packs the whole of the pending set, however many batches that comes
// to, and leaves nothing free for a later run.
func TestOnePlanningRunWritesEveryBatchOfTheSet(t *testing.T) {
	s := open(t)
	e, _, _ := batching(t, s, &reader{})
	for i, text := range []string{"one.", "two.", "three.", "four.", "five."} {
		ingestAt(t, e, s, mnemonic.DocumentInput{Conversation: "chat", Sequence: int64(i + 1)}, text)
	}
	run := store.ExtractionPlan{Chunks: 1, Tokens: 1_000_000}

	if got := plan(t, s, run); got != 5 {
		t.Errorf("one run wrote %d jobs, want one for each of the five chunks", got)
	}
	if got := plan(t, s, run); got != 0 {
		t.Errorf("the run after it wrote %d jobs, want none left to write", got)
	}
	if got := count(t, s, `SELECT count(*) FROM pending_extraction WHERE job_id IS NULL`); got != 0 {
		t.Errorf("%d chunks are free after one run, want every one held", got)
	}
	if got := len(batches(t, s)); got != 5 {
		t.Errorf("%d extraction jobs, want one for each chunk", got)
	}
}

// A batch whose key a job holds already, such as a failed job that was put back
// in the queue, does not write a second job: its chunks are held by the job that is
// there.
func TestAPlannedBatchWhoseKeyAJobHoldsIsHeldByThatJob(t *testing.T) {
	s := open(t)
	e, _, _ := batching(t, s, &reader{})
	chunks := ingestAt(t, e, s, mnemonic.DocumentInput{}, "Bob moved to Lisbon.")
	all := allScope(t, "tenant")

	var job int64
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		for row, err := range tx.(*writeTx).conn.Query(ctx, `
			INSERT INTO jobs (partition_id, type, subject_type, subject_id, run_after, created_at, unique_key)
			SELECT id, 'extract', 'chunk', $1, $2, $3, 'extract:' || $4 || ':' || $5 FROM partitions
			RETURNING id`,
			strconv.FormatInt(int64(chunks[0]), 10), stamp(time.Now()), stamp(time.Now()),
			strconv.FormatInt(int64(chunks[0]), 10), string(all.ID)) {
			if err != nil {
				return err
			}
			if err := row.Scan(&job); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("write the job: %v", err)
	}

	if got := plan(t, s, everything); got != 0 {
		t.Errorf("PlanExtraction() wrote %d jobs, want none beside the job that holds the key", got)
	}
	if got := count(t, s, `SELECT count(*) FROM pending_extraction
		WHERE job_id = $1 AND batch_key IS NULL`, job); got != 1 {
		t.Errorf("%d chunks held by the job that holds the key, want the chunk of the batch", got)
	}
}

// Merge planning puts the conflicts of one conversation and one scope in one
// call, and one run writes the call of every conversation that is ready.
func TestPlanningPutsTheConflictsOfOneConversationInOneMergeCall(t *testing.T) {
	s := open(t)
	e, _, _ := batching(t, s, &reader{})
	chat := ingestAt(t, e, s, mnemonic.DocumentInput{Conversation: "chat", Sequence: 1}, "Bob moved to Lisbon.")
	other := ingestAt(t, e, s, mnemonic.DocumentInput{Conversation: "other", Sequence: 1}, "Jane moved to Porto.")
	all := store.ScopeID(allScope(t, "tenant").ID)
	for _, c := range []store.ChunkID{chat[0], other[0]} {
		read(t, s, c)
	}

	fact := func(text string) store.FactInput {
		return store.FactInput{
			Text: text, Class: store.ClassWorld, Origin: store.OriginInferred,
			ObservedAt: time.Now(), Tags: []store.Tag{{Key: allTag.Key, Value: allTag.Value}}, Tokens: 4,
		}
	}
	var facts []store.FactID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		var err error
		in := []store.FactInput{fact("Bob moved"), fact("Bob lives in Lisbon"), fact("Jane moved")}
		in[0].Chunk, in[1].Chunk, in[2].Chunk = chat[0], chat[0], other[0]
		if facts, err = tx.PutFacts(ctx, scopeNamed(all), in); err != nil {
			return err
		}
		return tx.WriteConflicts(ctx, []store.ExtractionConflict{
			{Fact: facts[0], Chunk: chat[0]},
			{Fact: facts[1], Chunk: chat[0]},
			{Fact: facts[2], Chunk: other[0]},
		})
	}); err != nil {
		t.Fatalf("write the conflicts: %v", err)
	}

	merges := func() int {
		t.Helper()
		var planned int
		if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
			var err error
			planned, err = tx.PlanMerges(ctx, storeScopesOf("tenant"))
			return err
		}); err != nil {
			t.Fatalf("PlanMerges() = %v", err)
		}
		return planned
	}
	if got := merges(); got != 2 {
		t.Fatalf("one run wrote %d jobs, want the call of each conversation", got)
	}
	if got := merges(); got != 0 {
		t.Fatalf("the run after it wrote %d jobs, want none left to write", got)
	}

	want := []jobs.MergeFacts{
		{Scope: all, Conflicts: []jobs.Conflict{{Fact: facts[0], Chunk: chat[0]}, {Fact: facts[1], Chunk: chat[0]}}},
		{Scope: all, Conflicts: []jobs.Conflict{{Fact: facts[2], Chunk: other[0]}}},
	}
	held := plannedJobs(t, s, store.JobMergeFacts)
	if len(held) != len(want) {
		t.Fatalf("%d merge jobs, want %d", len(held), len(want))
	}
	for i, j := range held {
		got, err := jobs.DecodeMergeFacts(j.payload)
		if err != nil {
			t.Fatalf("DecodeMergeFacts() = %v", err)
		}
		if got.Scope != want[i].Scope || !slices.Equal(got.Conflicts, want[i].Conflicts) {
			t.Errorf("merge job %d decides %+v, want %+v", i, got, want[i])
		}
		if j.subject != int64(want[i].Conflicts[0].Chunk) {
			t.Errorf("merge job %d is about chunk %d, want %d", i, j.subject, want[i].Conflicts[0].Chunk)
		}
	}
	if got := count(t, s, `SELECT count(*) FROM extraction_conflict WHERE job_id IS NULL OR batch_key IS NOT NULL`); got != 0 {
		t.Errorf("%d conflicts are free or still hold the key of a call, want each held and no key left", got)
	}
}
