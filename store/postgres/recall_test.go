package postgres

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/partite-ai/mnemonic"
	"github.com/partite-ai/mnemonic/provider/embedding"
	"github.com/partite-ai/mnemonic/store"
	"github.com/partite-ai/mnemonic/trace"
)

// conversation ingests turns into one conversation, each its own document.
// readTurns is a read of working memory: the chunks of one conversation, with
// the turn boost, in the order they were said.
func readTurns(t *testing.T, e *mnemonic.Engine, c mnemonic.ConversationID,
	query string, budget int, opts ...mnemonic.RecallOption) mnemonic.Recall[mnemonic.Memory] {
	t.Helper()
	got, err := e.Recall(t.Context(), "tenant", mnemonic.RecallQuery{
		Query:        query,
		Conversation: c,
		Types:        []mnemonic.RecordType{mnemonic.RecordChunk},
		Boosts:       mnemonic.BoostTurns(),
		Sort:         mnemonic.SortSequence,
		Budget:       budget,
	}, opts...)
	if err != nil {
		t.Fatalf("a read of the conversation = %v", err)
	}
	return got
}

func conversation(t *testing.T, e *mnemonic.Engine, id mnemonic.ConversationID, turns ...string) {
	t.Helper()
	for i, turn := range turns {
		if _, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{
			Conversation: id,
			Sequence:     int64(i),
		}, strings.NewReader(turn)); err != nil {
			t.Fatalf("Ingest() = %v", err)
		}
	}
}

func texts(records []mnemonic.Scored[mnemonic.Memory]) []string {
	out := make([]string, len(records))
	for i, r := range records {
		out[i] = r.Record.Text
	}
	return out
}

func TestAConversationThatFitsComesBackWhole(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	conversation(t, e, "conv-1", "I moved to Berlin.", "Do you like it?", "Very much.")

	m := readTurns(t, e, "conv-1", "", 10_000)
	got := m.Records
	want := []string{"I moved to Berlin.", "Do you like it?", "Very much."}
	if len(got) != 3 {
		t.Fatalf("a read of the conversation = %q, want the three turns", texts(got))
	}
	for i := range want {
		if got[i].Record.Text != want[i] {
			t.Errorf("turn %d = %q, want %q", i, got[i].Record.Text, want[i])
		}
	}
}

func TestAConversationComesBackInTheOrderItWasSaid(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	conversation(t, e, "conv-1", "one", "two", "three", "four")

	m := readTurns(t, e, "conv-1", "", 10_000)
	got := m.Records
	if want := []string{"one", "two", "three", "four"}; !equal(texts(got), want) {
		t.Errorf("a read of the conversation = %q, want %q", texts(got), want)
	}
}

// A read of a conversation with no query keeps to its tags and its time
// window: the chunks come from the documents that carry one of the tags and
// that were said in the stretch.
func TestAReadOfAConversationKeepsToItsTagsAndItsTimeWindow(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	old := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	recent := time.Date(2024, 6, 1, 0, 0, 0, 0, time.UTC)
	for i, turn := range []struct {
		text string
		at   time.Time
		tags []mnemonic.Tag
	}{
		{"an old turn", old, nil},
		{"a recent turn", recent, nil},
		{"a recent turn about the project", recent, []mnemonic.Tag{{Key: "project", Value: "x"}}},
	} {
		if _, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{
			Conversation: "conv-1", Sequence: int64(i), Time: turn.at, Tags: turn.tags,
		}, strings.NewReader(turn.text)); err != nil {
			t.Fatalf("Ingest() = %v", err)
		}
	}

	for name, test := range map[string]struct {
		q    mnemonic.RecallQuery
		want []string
	}{
		"time window": {
			mnemonic.RecallQuery{TimeWindow: mnemonic.TimeWindow{From: time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC)}},
			[]string{"a recent turn", "a recent turn about the project"},
		},
		"tags": {
			mnemonic.RecallQuery{Tags: []mnemonic.TagMatch{mnemonic.MatchTag("project", "x")}},
			[]string{"a recent turn about the project"},
		},
	} {
		q := test.q
		q.Conversation, q.Types = "conv-1", []mnemonic.RecordType{mnemonic.RecordChunk}
		q.Sort, q.Budget = mnemonic.SortSequence, 10_000
		got, err := e.Recall(t.Context(), "tenant", q)
		if err != nil {
			t.Fatalf("%s: Recall() = %v", name, err)
		}
		if !equal(texts(got.Records), test.want) {
			t.Errorf("%s: a read of the conversation = %q, want %q", name, texts(got.Records), test.want)
		}
	}
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestAConversationOfAnotherPartitionIsNotRead(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	conversation(t, e, "conv-1", "hello")

	m, err := e.Recall(t.Context(), "other", mnemonic.RecallQuery{
		Conversation: "conv-1", Types: []mnemonic.RecordType{mnemonic.RecordChunk},
		Sort: mnemonic.SortSequence, Budget: 10_000,
	})
	if err != nil {
		t.Fatalf("a read of the conversation = %v", err)
	}
	got := m.Records
	if len(got) != 0 {
		t.Errorf("a read of the conversation = %q, want nothing", texts(got))
	}
}

func TestAConversationThatIsNotThereIsEmpty(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	m := readTurns(t, e, "conv-9", "", 10_000)
	got := m.Records
	if len(got) != 0 {
		t.Errorf("a read of the conversation = %q, want nothing", texts(got))
	}
}

func TestABudgetThatIsTooSmallStillAnswers(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	conversation(t, e, "conv-1", "a turn that is longer than one token")

	// An empty answer and "no such memory" must not look the same.
	m := readTurns(t, e, "conv-1", "", 1)
	got := m.Records
	if len(got) != 1 {
		t.Errorf("a read of the conversation = %q, want the one chunk it could not fit", texts(got))
	}
}

func TestTheNewestTurnsComeBackWhenTheBudgetIsTight(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	// Ten turns of about the same size, and room for a few of them.
	turns := []string{
		"alpha alpha", "bravo bravo", "charlie charlie", "delta delta",
		"echo echo", "foxtrot foxtrot", "golf golf", "hotel hotel",
		"india india", "juliet juliet",
	}
	conversation(t, e, "conv-1", turns...)

	m := readTurns(t, e, "conv-1", "", 20)
	got := m.Records
	if len(got) == 0 || len(got) == len(turns) {
		t.Fatalf("a read of the conversation = %d turns, want some of the ten", len(got))
	}
	// With no query, what is near the head of the conversation wins.
	if last := got[len(got)-1].Record.Text; last != "juliet juliet" {
		t.Errorf("the last turn returned is %q, want the newest", last)
	}
	// What comes back is still in the order it was said.
	for i := 1; i < len(got); i++ {
		if got[i-1].Record.Document >= got[i].Record.Document {
			t.Errorf("turns came back out of order: %q", texts(got))
			break
		}
	}
}

func TestAQueryPullsTheTurnThatMatchesIt(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	turns := []string{
		"the elephant sat down", "bravo bravo", "charlie charlie", "delta delta",
		"echo echo", "foxtrot foxtrot", "golf golf", "hotel hotel",
		"india india", "juliet juliet",
	}
	conversation(t, e, "conv-1", turns...)

	// The oldest turn would lose on proximity alone, and the query carries it.
	m := readTurns(t, e, "conv-1", "elephant", 20)
	got := m.Records
	found := false
	for _, c := range got {
		if strings.Contains(c.Record.Text, "elephant") {
			found = true
		}
	}
	if !found {
		t.Errorf("a read of the conversation = %q, want the turn the query matches", texts(got))
	}
}

func TestAQueryOfPunctuationAloneIsHarmless(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	conversation(t, e, "conv-1", "one", "two", "three")

	// FTS5 gives punctuation a meaning of its own, and none of it reaches it.
	for _, query := range []string{`"`, `AND OR NOT`, `*`, `^ ( )`} {
		if _, err := e.Recall(t.Context(), "tenant", mnemonic.RecallQuery{
			Query: query, Conversation: "conv-1",
			Types: []mnemonic.RecordType{mnemonic.RecordChunk}, Budget: 5,
		}); err != nil {
			t.Errorf("a read of the conversation for %q = %v", query, err)
		}
	}
}

func TestARecallNeedsABudget(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	if _, err := e.Recall(t.Context(), "tenant", mnemonic.RecallQuery{
		Conversation: "conv-1", Budget: 0,
	}); err == nil {
		t.Error("a recall of no budget = nil, want an error")
	}
}

func TestARecallWithNoQueryAndNoConversationAnswersNothing(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	conversation(t, e, "conv-1", "one", "two", "three")

	// Nothing was asked: no query to search for, and no conversation to
	// answer from.
	got, err := e.Recall(t.Context(), "tenant", mnemonic.RecallQuery{Budget: 1000})
	if err != nil {
		t.Fatalf("Recall() = %v", err)
	}
	if len(got.Records) != 0 {
		t.Errorf("Recall() = %q, want nothing", texts(got.Records))
	}
}

func TestMeaningPullsATurnThatTheWordsMiss(t *testing.T) {
	s := open(t)
	em := &nearEmbedder{}
	e, err := mnemonic.New(s, mnemonic.WithEmbedder(em),
		mnemonic.WithWorkFailurePolicy(quiet))
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	defer e.Close(false)
	prepare(t)

	turns := []string{
		"a large grey animal", "bravo bravo", "charlie charlie", "delta delta",
		"echo echo", "foxtrot foxtrot", "golf golf", "hotel hotel",
		"india india", "juliet juliet",
	}
	conversation(t, e, "conv-1", turns...)
	waitFor(t, e, "every turn to be embedded", func() bool {
		return vectors(t, s, 3, "") == int64(len(turns))
	})

	// The query shares no word with the turn, and the embedder puts the two
	// beside each other.
	m := readTurns(t, e, "conv-1", "elephant", 20)
	got := m.Records
	found := false
	for _, c := range got {
		if strings.Contains(c.Record.Text, "grey animal") {
			found = true
		}
	}
	if !found {
		t.Errorf("a read of the conversation = %q, want the turn the query means", texts(got))
	}
}

// nearEmbedder puts "elephant" and the turn about a grey animal beside each
// other, and everything else far away.
type nearEmbedder struct{}

func (nearEmbedder) Format() embedding.Format {
	return embedding.Format{Model: "near", Dimensions: 3}
}

func (nearEmbedder) Embed(_ context.Context, texts []string) (embedding.Result, error) {
	vectors := make([][]float32, len(texts))
	for i, t := range texts {
		switch {
		case strings.Contains(t, "elephant"), strings.Contains(t, "grey animal"):
			vectors[i] = []float32{1, 0, 0}
		default:
			vectors[i] = []float32{0, 1, 0}
		}
	}
	return embedding.Result{
		Format:  embedding.Format{Model: "near", Dimensions: 3},
		Vectors: vectors,
	}, nil
}

// quiet keeps the work that has no handler out of the test output.
func quiet(context.Context, mnemonic.WorkFailure) mnemonic.WorkAction {
	return mnemonic.RetryAfter(time.Hour)
}

func TestNearnessFallsAwayFromTheHead(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)

	// Thirty turns, and a query that matches the oldest one alone.
	turns := make([]string, 30)
	turns[0] = "the elephant sat down"
	for i := 1; i < len(turns); i++ {
		turns[i] = fmt.Sprintf("turn %02d of the conversation", i)
	}
	conversation(t, e, "conv-1", turns...)

	// Thirty turns back is far enough that nearness is worth almost nothing,
	// so a turn that answers the query comes back over turns that do not.
	m := readTurns(t, e, "conv-1", "elephant", 30)
	got := m.Records
	if len(got) == 0 {
		t.Fatal("WorkingMemory() returned nothing")
	}
	if !strings.Contains(got[0].Record.Text, "elephant") {
		t.Errorf("a read of the conversation = %q, want the turn the query matches", texts(got))
	}
}

func TestNearnessCountsTurnsAndNotChunks(t *testing.T) {
	s := open(t)
	e := newEngine(t, s, mnemonic.WithChunkBudget(20))

	// One long turn becomes many chunks, and a short turn follows it. The
	// short turn is one turn from the head whatever the long turn cost.
	conversation(t, e, "conv-1",
		strings.Repeat("word ", 60),
		"the last thing said")

	m := readTurns(t, e, "conv-1", "", 20)
	got := m.Records
	if len(got) == 0 {
		t.Fatal("WorkingMemory() returned nothing")
	}
	if last := got[len(got)-1].Record.Text; last != "the last thing said" {
		t.Errorf("the last turn returned is %q, want the newest", last)
	}
}

func TestNothingEntersARecallForBeingRecent(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	turns := []string{
		"the elephant sat down", "bravo bravo", "charlie charlie",
		"delta delta", "echo echo", "foxtrot foxtrot", "golf golf",
		"hotel hotel", "india india", "juliet juliet",
	}
	conversation(t, e, "conv-1", turns...)

	// The newest turns say nothing about the query, and the query names the
	// oldest turn of all.
	m := readTurns(t, e, "conv-1", "elephant", 20)
	if len(m.Records) != 1 || !strings.Contains(m.Records[0].Record.Text, "elephant") {
		t.Errorf("a read of the conversation = %q, want the turn the query names and nothing else",
			texts(m.Records))
	}
}

func TestTurnsBackOfZeroTakesTheDefault(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	conversation(t, e, "conv-1", "the elephant sat down", "bravo", "charlie", "delta")

	// A turn boost that has no window reaches as far back as
	// [mnemonic.DefaultRecentTurns], so the newest turns still carry a lift.
	got, err := e.Recall(t.Context(), "tenant", mnemonic.RecallQuery{
		Query: "elephant", Conversation: "conv-1",
		Types:  []mnemonic.RecordType{mnemonic.RecordChunk},
		Boosts: mnemonic.Boosts{Turn: 0.5}, Budget: 200,
	})
	if err != nil {
		t.Fatalf("Recall() = %v", err)
	}
	var lifted bool
	for _, r := range got.Records {
		if r.Ranks.Recent > 0 {
			lifted = true
		}
	}
	if !lifted {
		t.Error("no record came back with a distance from the head of the conversation")
	}
}

func TestARecallReportsWhatItWeighedAndReturned(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	turns := []string{
		"the elephant sat down", "bravo bravo", "charlie charlie", "delta delta",
		"echo echo", "foxtrot foxtrot", "golf golf", "hotel hotel",
		"india india", "juliet juliet",
	}
	conversation(t, e, "conv-1", turns...)

	tr := readTurns(t, e, "conv-1", "elephant", 20)
	if len(tr.Records) == 0 || len(tr.Records) > len(turns) {
		t.Fatalf("the recall returned %d chunks, want some of the %d the searches reached",
			len(tr.Records), len(turns))
	}
	if !(tr.Depth > 0) {
		t.Fatal("the recall says nothing was scored, and the budget is too small for the whole")
	}
	if tr.Spent > tr.Budget {
		t.Errorf("the recall spent %d tokens against a budget of %d", tr.Spent, tr.Budget)
	}

	// A second recall returns the same chunks.
	m := readTurns(t, e, "conv-1", "elephant", 20)
	got := m.Records
	if kept := texts(tr.Records); len(kept) != len(got) {
		t.Fatalf("Kept() = %q, want the %q of the read", kept, texts(got))
	}
	for i, c := range tr.Records {
		if c.Record.Text != got[i].Record.Text {
			t.Errorf("Records[%d] = %q, want %q", i, c.Record.Text, got[i].Record.Text)
		}
	}

	// Every chunk the searches reached carries what they said about it, and
	// nearness to the head brings no chunk in on its own.
	for i, c := range tr.Records {
		if c.Tokens == 0 {
			t.Errorf("chunk %d costs no tokens", i)
		}
		if c.Ranks.Text == 0 && c.Ranks.Meaning == 0 {
			t.Errorf("chunk %d came from no search at all", i)
		}
	}
	// The turn the query names scores highest.
	best := 0
	for i, c := range tr.Records {
		if c.Score > tr.Records[best].Score {
			best = i
		}
	}
	if !strings.Contains(tr.Records[best].Record.Text, "elephant") {
		t.Errorf("the best chunk is %q, want the one the query matches", tr.Records[best].Record.Text)
	}
}

func TestARecallSaysWhereTheTimeWent(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	conversation(t, e, "conv-1", "one one one", "two two two", "three three three")

	tr := readTurns(t, e, "conv-1", "two", 4)
	if tr.Took.Total <= 0 || tr.Took.Text <= 0 {
		t.Errorf("the recall took %v, of which %v searching the words", tr.Took.Total, tr.Took.Text)
	}
	if tr.Took.Total < tr.Took.Text {
		t.Errorf("the parts of the recall add up to more than the %v it took", tr.Took.Total)
	}
	if tr.TextFound == 0 {
		t.Error("the search over words reached no chunk, and one holds the query")
	}
	// This engine has no embedder, so the read says why it has no vector.
	if tr.EmbedError == nil {
		t.Error("the recall gives no reason for the query having no vector")
	}
	if tr.MeaningFound != 0 {
		t.Errorf("the search over meaning reached %d chunks without an embedder", tr.MeaningFound)
	}
}

// searchChunks runs a text search through the store, as a recall arm does, and
// returns the text of what it found.
func searchChunks(t *testing.T, s *Store, p mnemonic.Partition, c mnemonic.ConversationID, query string) []string {
	t.Helper()
	var out []string
	err := s.Read(t.Context(), store.Partition(p), func(ctx context.Context, tx store.ReadTx) error {
		found, err := tx.SearchText(ctx, store.RecallFilter{
			Types:        []store.RecordType{store.RecordChunk},
			Conversation: store.ConversationID(c),
		}, query, nil, 50)
		if err != nil {
			return err
		}
		refs, err := refsOf(found, err)
		if err != nil {
			return err
		}
		set, err := tx.Records(ctx, refs)
		if err != nil {
			return err
		}
		for _, chunk := range set.Chunks {
			out = append(out, chunk.Text)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("SearchText() = %v", err)
	}
	return out
}

func TestASearchStaysInsideItsPartition(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	for i, p := range []mnemonic.Partition{"tenant", "other"} {
		prepareIn(t, p)
		if _, err := e.Ingest(t.Context(), p, mnemonic.DocumentInput{
			Conversation: "conv-1", Sequence: int64(i),
		}, strings.NewReader("the elephant belongs to "+string(p))); err != nil {
			t.Fatalf("Ingest() = %v", err)
		}
	}

	got := searchChunks(t, s, "tenant", "", "elephant")
	if len(got) != 1 {
		t.Fatalf("SearchText() = %q, want the one chunk of this partition", got)
	}
	if !strings.Contains(got[0], "tenant") {
		t.Errorf("SearchText() = %q, which belongs to another partition", got[0])
	}
}

func TestASearchStaysInsideItsConversation(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	conversation(t, e, "conv-1", "the elephant sat down")
	conversation(t, e, "conv-2", "the elephant stood up")

	got := searchChunks(t, s, "tenant", "conv-1", "elephant")
	if len(got) != 1 {
		t.Fatalf("SearchText() = %q, want the one chunk of this conversation", got)
	}
	if !strings.Contains(got[0], "sat down") {
		t.Errorf("SearchText() = %q, which belongs to another conversation", got[0])
	}

	// With no conversation named, the search takes both.
	if both := searchChunks(t, s, "tenant", "", "elephant"); len(both) != 2 {
		t.Errorf("a search of the whole partition returned %q, want both conversations", both)
	}
}

// oneEmbedder embeds anything it is given, so that a test can control which
// chunks hold an embedding by controlling which ones it is asked about.
type oneEmbedder struct{}

func (oneEmbedder) Format() embedding.Format {
	return embedding.Format{Model: "one", Dimensions: 3}
}

func (oneEmbedder) Embed(_ context.Context, texts []string) (embedding.Result, error) {
	out := make([][]float32, len(texts))
	for i, text := range texts {
		out[i] = []float32{float32(len(text)), 1, 0}
	}
	return embedding.Result{
		Format:  embedding.Format{Model: "one", Dimensions: 3},
		Vectors: out,
	}, nil
}

// A chunk still waiting for its embedding work is weighed with the chunks the
// search over meaning reached. The search gives it no place, and the estimate
// that stands in for what the search would have said is tested in
// internal/recall.
func TestAChunkWithNoEmbeddingIsWeighedWithTheOthers(t *testing.T) {
	s := open(t)
	e, err := mnemonic.New(s, mnemonic.WithEmbedder(oneEmbedder{}),
		mnemonic.WithWorkFailurePolicy(quiet))
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	t.Cleanup(func() { e.Close(false) })
	prepare(t)
	conversation(t, e, "conv-1", "alpha alpha", "alpha beta", "alpha gamma", "alpha delta")
	waitFor(t, e, "every turn to be embedded", func() bool {
		return vectors(t, s, 3, "") == 4
	})

	// One chunk loses its embedding, which is the state of any chunk still
	// waiting for its embedding work to run.
	bare := count(t, s, `SELECT min(id) FROM chunks`)
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		_, err := tx.(*writeTx).conn.Exec(ctx,
			`DELETE FROM embeddings WHERE subject_id = $1`, bare)
		return err
	}); err != nil {
		t.Fatalf("drop an embedding: %v", err)
	}

	// A budget too small for the four turns, so the recall has to choose and
	// therefore has to search. Every chunk it weighed comes back, kept or not:
	// what is under test is what the searches said about each one, and not
	// which turns the budget held.
	m := readTurns(t, e, "conv-1", "alpha", 6,
		mnemonic.WithDropped())
	weighed := append(append([]mnemonic.Scored[mnemonic.Memory]{}, m.Records...), m.Dropped...)

	// Exactly the chunk with no embedding is out of the search's reach. Every
	// other chunk has a place in it.
	if m.MeaningFound == 0 {
		t.Fatal("the search over meaning returned nothing, so this proves nothing")
	}
	var missing *mnemonic.Scored[mnemonic.Memory]
	for i, r := range weighed {
		if r.Record.Text == "alpha alpha" {
			missing = &weighed[i]
			continue
		}
		if r.Ranks.Meaning == 0 {
			t.Errorf("the search over meaning holds an embedding of %q, and gave it no place",
				r.Record.Text)
		}
	}
	if missing == nil {
		t.Fatal("the chunk with no embedding was weighed by neither search")
	}
	if missing.Ranks.Meaning != 0 {
		t.Errorf("the chunk with no embedding has place %d in the search over meaning, want none",
			missing.Ranks.Meaning)
	}
}

func TestTheRankAttributesSayWhichChunksHoldAVector(t *testing.T) {
	s := open(t)
	e, err := mnemonic.New(s, mnemonic.WithEmbedder(oneEmbedder{}),
		mnemonic.WithWorkFailurePolicy(quiet))
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	t.Cleanup(func() { e.Close(false) })
	prepare(t)
	conversation(t, e, "conv-1", "alpha", "bravo", "charlie", "delta")
	waitFor(t, e, "every turn to be embedded", func() bool {
		return vectors(t, s, 3, "") == 4
	})
	bare := count(t, s, `SELECT min(id) FROM chunks`)
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		_, err := tx.(*writeTx).conn.Exec(ctx, `DELETE FROM embeddings WHERE subject_id = $1`, bare)
		return err
	}); err != nil {
		t.Fatalf("drop an embedding: %v", err)
	}

	var refs []store.RecordRef
	for id := bare; id < bare+4; id++ {
		refs = append(refs, store.RecordRef{Type: store.RecordChunk, ID: id})
	}
	costs := func(f store.EmbeddingFormat) []store.RankAttributes {
		t.Helper()
		var got []store.RankAttributes
		if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
			var err error
			got, err = tx.RankAttributes(ctx, refs, f)
			return err
		}); err != nil {
			t.Fatalf("RankAttributes() = %v", err)
		}
		if len(got) != len(refs) {
			t.Fatalf("RankAttributes() = %d records, want %d", len(got), len(refs))
		}
		return got
	}

	held := 0
	for _, c := range costs(store.EmbeddingFormat{Model: "one", Dimensions: 3}) {
		if c.Embedded {
			held++
		}
		if c.Ref.ID == bare && c.Embedded {
			t.Errorf("chunk %d holds an embedding, and its embedding was removed", bare)
		}
		if c.Tokens == 0 {
			t.Errorf("chunk %d costs nothing", c.Ref.ID)
		}
		if c.Said.IsZero() {
			t.Errorf("chunk %d holds no day it was said, want the time of its document", c.Ref.ID)
		}
	}
	if held != 3 {
		t.Errorf("%d of the 4 chunks hold an embedding, want the 3 that were not stripped", held)
	}

	// A format nothing was written in holds nothing, and a zero format asks
	// about nothing at all.
	for _, f := range []store.EmbeddingFormat{{Model: "other", Dimensions: 3}, {}} {
		for _, c := range costs(f) {
			if c.Embedded {
				t.Errorf("chunk %d holds an embedding of format %+v", c.Ref.ID, f)
			}
		}
	}
}

// slowEmbedder takes its time, as a call to a model over the network does.
type slowEmbedder struct{ wait time.Duration }

func (s slowEmbedder) Format() embedding.Format {
	return embedding.Format{Model: "slow", Dimensions: 3}
}

func (s slowEmbedder) Embed(ctx context.Context, texts []string) (embedding.Result, error) {
	select {
	case <-ctx.Done():
		return embedding.Result{}, ctx.Err()
	case <-time.After(s.wait):
	}
	out := make([][]float32, len(texts))
	for i, text := range texts {
		out[i] = []float32{float32(len(text)), 1, 0}
	}
	return embedding.Result{
		Format:  embedding.Format{Model: "slow", Dimensions: 3},
		Vectors: out,
	}, nil
}

func TestEmbeddingAQueryHoldsNoStoreConnection(t *testing.T) {
	const wait = 150 * time.Millisecond
	// Two connections, and more recalls than that at once. If a recall held a
	// connection while it waited for the model, they would have to queue.
	s := open(t, WithPoolSize(2))
	e, err := mnemonic.New(s, mnemonic.WithEmbedder(slowEmbedder{wait: wait}),
		mnemonic.WithWorkFailurePolicy(quiet))
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	t.Cleanup(func() { e.Close(false) })
	prepare(t)
	conversation(t, e, "conv-1", "alpha alpha", "alpha beta", "gamma gamma", "delta delta")

	const recalls = 6
	started := time.Now()
	var wg sync.WaitGroup
	for range recalls {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := e.Recall(t.Context(), "tenant", mnemonic.RecallQuery{
				Query: "alpha", Conversation: "conv-1",
				Types: []mnemonic.RecordType{mnemonic.RecordChunk}, Budget: 8,
			}); err != nil {
				t.Errorf("a read of the conversation = %v", err)
			}
		}()
	}
	wg.Wait()
	took := time.Since(started)

	// Six recalls waiting on the model at once take about as long as one. If
	// they queued two at a time they would take three times as long.
	if took > 2*wait {
		t.Errorf("%d recalls over a pool of 2 took %v, want about the %v of a single call:"+
			" a recall is holding a connection while it waits for the model", recalls, took, wait)
	}
}

func TestAChunkOneSearchMissedIsNotScoredAsIfThatSearchNeverRan(t *testing.T) {
	// Every word is searched for, because this is about how a chunk is scored
	// and not about which words a search asks for.
	s := open(t, WithCommonTerms(1))
	e, err := mnemonic.New(s, mnemonic.WithEmbedder(&nearEmbedder{}),
		mnemonic.WithWorkFailurePolicy(quiet))
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	defer e.Close(false)
	prepare(t)

	turns := []string{
		"a large grey animal", "bravo bravo", "charlie charlie", "delta delta",
		"echo echo", "foxtrot foxtrot", "golf golf", "hotel hotel",
	}
	conversation(t, e, "conv-1", turns...)
	waitFor(t, e, "every turn to be embedded", func() bool {
		return vectors(t, s, 3, "") == int64(len(turns))
	})

	// The query shares a word with one turn and its meaning with another, so
	// the two searches return different chunks.
	got := readTurns(t, e, "conv-1", "elephant bravo", 20,
		mnemonic.WithDropped())
	all := append(append([]mnemonic.Scored[mnemonic.Memory]{}, got.Records...), got.Dropped...)
	if len(all) < 2 {
		t.Fatalf("weighed %d chunks, want the searches to disagree", len(all))
	}

	// The search over words ran, so it counts for every chunk that was
	// weighed. A chunk it passed over stood below what it did return, which is
	// an answer about that chunk and not an absence of one.
	if got.TextFound == 0 {
		t.Fatal("the search over words returned nothing")
	}
	missed := 0
	for _, c := range all {
		if c.Ranks.Text == 0 {
			missed++
		}
	}
	if missed == 0 {
		t.Fatal("the search over words returned every chunk, so this proves nothing")
	}

	// A chunk that only one search returned cannot outscore one that both
	// returned at the same place or better.
	for _, a := range all {
		for _, b := range all {
			if a.Ranks.Text > 0 && b.Ranks.Text == 0 &&
				a.Ranks.Meaning > 0 && b.Ranks.Meaning > 0 &&
				a.Ranks.Meaning <= b.Ranks.Meaning && a.Score < b.Score {
				t.Errorf("%q stands at words #%d meaning #%d and scores %.3f,\n"+
					"and %q stands at words none meaning #%d and scores %.3f",
					a.Record.Text, a.Ranks.Text, a.Ranks.Meaning, a.Score,
					b.Record.Text, b.Ranks.Meaning, b.Score)
			}
		}
	}
}

func TestTheMeaningArmLeavesOutWhatIsTooFarAway(t *testing.T) {
	s := open(t)
	chunk, pass := factPartition(t, s)
	format := store.EmbeddingFormat{Model: "test", Dimensions: 3}
	along := store.Embedding{Format: format, Vector: []float32{1, 0, 0}}
	across := store.Embedding{Format: format, Vector: []float32{0, 1, 0}}

	var near, far store.FactID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		ids, err := putFacts(ctx, tx, chunk, pass.Scope, []store.FactInput{
			{Text: "the one alongside", ObservedAt: time.Now(), Tokens: 4, Embeddings: []store.Embedding{along}},
			{Text: "the one across", ObservedAt: time.Now(), Tokens: 4, Embeddings: []store.Embedding{across}},
		})
		if err != nil {
			return err
		}
		near, far = ids[0], ids[1]
		return nil
	}); err != nil {
		t.Fatalf("PutFacts() = %v", err)
	}

	search := func(min float64) []store.RecordRef {
		t.Helper()
		var got []store.RecordRef
		if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
			var err error
			got, err = nearestRefs(ctx, tx, store.RecallFilter{
				Types: []store.RecordType{store.RecordFact}, MinSimilarity: min,
			}, along, 10)
			return err
		}); err != nil {
			t.Fatalf("SearchEmbedding() = %v", err)
		}
		return got
	}

	// The second fact is at a right angle, so its similarity is zero.
	if got := search(0.3); len(got) != 1 || got[0].ID != int64(near) {
		t.Errorf("a threshold of 0.3 returned %v, want the fact alongside alone", got)
	}
	if got := search(0); len(got) != 2 {
		t.Errorf("no threshold returned %d records, want both", len(got))
	}
	if got := search(1.1); len(got) != 0 {
		t.Errorf("a threshold above one returned %d records, want none", len(got))
	}
	_ = far
}

func TestTheMeaningArmDoesNotCareHowLongAVectorIs(t *testing.T) {
	s := open(t)
	chunk, pass := factPartition(t, s)
	format := store.EmbeddingFormat{Model: "test", Dimensions: 3}
	// One direction, three lengths. A measure that read the length would call
	// these far apart; a measure of the angle calls them the same.
	short := store.Embedding{Format: format, Vector: []float32{1, 0, 0}}
	long := store.Embedding{Format: format, Vector: []float32{100, 0, 0}}
	across := store.Embedding{Format: format, Vector: []float32{0, 50, 0}}

	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		_, err := putFacts(ctx, tx, chunk, pass.Scope, []store.FactInput{
			{Text: "the long one, same direction", ObservedAt: time.Now(), Tokens: 4, Embeddings: []store.Embedding{long}},
			{Text: "the one across", ObservedAt: time.Now(), Tokens: 4, Embeddings: []store.Embedding{across}},
		})
		return err
	}); err != nil {
		t.Fatalf("PutFacts() = %v", err)
	}

	var got []store.RecordRef
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		got, err = nearestRefs(ctx, tx, store.RecallFilter{
			Types: []store.RecordType{store.RecordFact}, MinSimilarity: 0.9,
		}, short, 10)
		return err
	}); err != nil {
		t.Fatalf("SearchEmbedding() = %v", err)
	}
	// A hundred times as long and pointing the same way: the same claim.
	if len(got) != 1 {
		t.Fatalf("a threshold of 0.9 returned %d records, want the one pointing the same way", len(got))
	}
}

// a counter is a model that counts the searches an arm made of it.
type counter struct{ calls int }

func (c *counter) Format() embedding.Format {
	return embedding.Format{Model: "counter", Dimensions: 3}
}

func (c *counter) Embed(_ context.Context, texts []string) (embedding.Result, error) {
	c.calls++
	vectors := make([][]float32, len(texts))
	for i := range vectors {
		vectors[i] = []float32{1, 0, 0}
	}
	return embedding.Result{Format: c.Format(), Vectors: vectors}, nil
}

// A recall with a query searches however little the store holds, and each arm
// is asked for the ceiling on its depth.
func TestARecallWithAQuerySearchesHoweverLittleTheStoreHolds(t *testing.T) {
	s := open(t)
	x := &counter{}
	e := newEngine(t, s, mnemonic.WithEmbedder(x))
	conversation(t, e, "conv-1", "I moved to Berlin.", "Do you like it?", "Very much.")
	wrote := x.calls

	got := readTurns(t, e, "conv-1", "Berlin", 10_000)
	if x.calls == wrote {
		t.Error("the recall embedded no query, want the search over meaning to have run")
	}
	if got.Depth != mnemonic.DefaultCandidates {
		t.Errorf("the recall searched %d deep, want the ceiling of %d", got.Depth, mnemonic.DefaultCandidates)
	}
	if len(got.Records) == 0 || got.Spent > got.Budget {
		t.Errorf("the recall returned %q and spent %d of %d", texts(got.Records), got.Spent, got.Budget)
	}
}

// A recall that names tags returns the chunks of the documents that carry one
// of them. A chunk has no tag of its own, so the filter reads the document it
// came from.
func TestARecallThatNamesTagsNarrowsChunks(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	for _, held := range []struct {
		text string
		tag  mnemonic.Tag
	}{
		{"Bob moved to Lisbon", mnemonic.Tag{Key: "user", Value: "bob"}},
		{"Ada moved to Porto", mnemonic.Tag{Key: "user", Value: "ada"}},
	} {
		if _, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{
			Time: time.Now(), Tags: []mnemonic.Tag{held.tag},
		}, strings.NewReader(held.text)); err != nil {
			t.Fatalf("Ingest() = %v", err)
		}
	}

	// A budget that holds everything, so the read is of the whole partition.
	got, err := e.Recall(t.Context(), "tenant", mnemonic.RecallQuery{
		Query:  "moved",
		Types:  []mnemonic.RecordType{mnemonic.RecordChunk},
		Tags:   []mnemonic.TagMatch{mnemonic.MatchTag("user", "bob")},
		Budget: 10_000,
	})
	if err != nil {
		t.Fatalf("Recall() = %v", err)
	}
	held := texts(got.Records)
	if len(held) != 1 || !strings.Contains(held[0], "Bob") {
		t.Errorf("the recall returned %q, want the chunk of the document tagged for bob", held)
	}
}

// The read of a whole budget takes the time window with it, and the measure
// that decides the budget counts the same records the read returns.
func TestTheWholeBudgetReadTakesTheTimeWindow(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	old := time.Date(2024, 3, 1, 12, 0, 0, 0, time.UTC)
	recent := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	for _, held := range []struct {
		text string
		at   time.Time
	}{
		{"Bob moved to Lisbon", old},
		{"Ada moved to Porto", recent},
	} {
		if _, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{Time: held.at},
			strings.NewReader(held.text)); err != nil {
			t.Fatalf("Ingest() = %v", err)
		}
	}

	got, err := e.Recall(t.Context(), "tenant", mnemonic.RecallQuery{
		Query:      "moved",
		Types:      []mnemonic.RecordType{mnemonic.RecordChunk},
		TimeWindow: mnemonic.TimeWindow{From: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)},
		// Any order but SortScore reads the whole budget rather than ranking.
		Sort:   mnemonic.SortSequence,
		Budget: 10_000,
	})
	if err != nil {
		t.Fatalf("Recall() = %v", err)
	}
	held := texts(got.Records)
	if len(held) != 1 || !strings.Contains(held[0], "Ada") {
		t.Errorf("the recall returned %q, want the chunk of the document inside the window", held)
	}
}

// A fact is ranked by the day it was observed and its origin, and an
// observation by the newest day a fact under it was observed, or by the time
// it was written when it has no fact. A record the partition does not hold is
// absent.
func TestTheRankAttributesOfFactsAndObservations(t *testing.T) {
	s := open(t)
	facts, pass := consolidated(t, s, "Bob moved to Lisbon", "Bob lives in Lisbon")
	observed := time.Date(2024, 3, 15, 12, 0, 0, 0, time.UTC)
	held := anObservation(t, s, pass, facts)
	var empty store.ObservationID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		var err error
		empty, err = tx.CreateObservation(ctx, store.ObservationCreate{
			Scope: pass.Scope, ScopeTag: allTag, Class: store.ClassWorld,
			Topic: "Jane", Text: "Jane paints.", Tokens: 3,
		})
		return err
	}); err != nil {
		t.Fatalf("CreateObservation() = %v", err)
	}

	refs := []store.RecordRef{
		{Type: store.RecordFact, ID: int64(facts[0])},
		{Type: store.RecordObservation, ID: int64(held)},
		{Type: store.RecordObservation, ID: int64(empty)},
		{Type: store.RecordFact, ID: 99999},
	}
	got := make(map[store.RecordRef]store.RankAttributes)
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		rows, err := tx.RankAttributes(ctx, refs, store.EmbeddingFormat{})
		for _, r := range rows {
			got[r.Ref] = r
		}
		return err
	}); err != nil {
		t.Fatalf("RankAttributes() = %v", err)
	}

	if len(got) != 3 {
		t.Errorf("RankAttributes() = %d records, want 3: the fact that is not there is absent", len(got))
	}
	fact := got[refs[0]]
	if fact.Tokens != 8 || !fact.Said.Equal(observed) || fact.Origin != store.OriginInferred || fact.Embedded {
		t.Errorf("the fact is ranked by %+v, want 8 tokens, said %v, inferred, and no embedding", fact, observed)
	}
	observation := got[refs[1]]
	if observation.Tokens != 8 || !observation.Said.Equal(observed) || observation.Origin != "" {
		t.Errorf("the observation is ranked by %+v, want 8 tokens and said when its facts were observed", observation)
	}
	if bare := got[refs[2]]; bare.Tokens != 3 || bare.Said.IsZero() {
		t.Errorf("the observation of no fact is ranked by %+v, want 3 tokens and said when it was written", bare)
	}
}

// A recall packs its budget from the rank attributes of what its searches
// found, and reads the rows of only the records it returns.
func TestARecallReadsTheRowsOfOnlyTheRecordsItKeeps(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	var turns []string
	for i := range 20 {
		turns = append(turns, fmt.Sprintf("alpha turn number %d of the conversation", i))
	}
	conversation(t, e, "conv-1", turns...)

	ctx, tr := trace.With(t.Context())
	got, err := e.Recall(ctx, "tenant", mnemonic.RecallQuery{
		Query: "alpha", Types: []mnemonic.RecordType{mnemonic.RecordChunk}, Budget: 30,
	})
	if err != nil {
		t.Fatalf("Recall() = %v", err)
	}
	if got.Weighed <= len(got.Records) || len(got.Records) == 0 {
		t.Fatalf("the recall weighed %d records and returned %d, want a budget that holds some of them",
			got.Weighed, len(got.Records))
	}
	read := spanNamed(tr.Root(), "read the rows")
	if read == nil {
		t.Fatalf("the trace holds no read of the rows:\n%s", tr)
	}
	counted := false
	for _, stat := range read.Stats() {
		if stat.Key != "refs" {
			continue
		}
		counted = true
		if stat.Value != len(got.Records) {
			t.Errorf("the recall read %v rows, want the %d it returned", stat.Value, len(got.Records))
		}
	}
	if !counted {
		t.Errorf("the read of the rows counts no refs:\n%s", tr)
	}
}

// spanNamed returns the first span under a span that holds a name.
func spanNamed(s *trace.Span, name string) *trace.Span {
	if s.Name() == name {
		return s
	}
	for _, child := range s.Spans() {
		if found := spanNamed(child, name); found != nil {
			return found
		}
	}
	return nil
}
