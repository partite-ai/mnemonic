package postgres

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/partite-ai/mnemonic"
	"github.com/partite-ai/mnemonic/provider/embedding"
)

// remembered ingests turns and extracts facts from them, and returns an engine
// that can read them back.
func remembered(t *testing.T, facts ...[]factOut) (*Store, *mnemonic.Engine) {
	t.Helper()
	s := open(t)
	for _, set := range facts {
		runExtraction(t, s, extracting(set...), mnemonic.DocumentInput{Time: time.Now()},
			"a turn of the conversation")
	}
	e := newEngine(t, s)
	return s, e
}

func recalled(r mnemonic.Recall[mnemonic.Memory]) []string {
	out := make([]string, len(r.Records))
	for i, m := range r.Records {
		out[i] = m.Record.Text
	}
	return out
}

func TestRecallFindsAFactByItsWords(t *testing.T) {
	_, e := remembered(t,
		[]factOut{{Text: "Bob moved to Lisbon", Class: "world", Entities: []string{"Bob", "Lisbon"}}},
		[]factOut{{Text: "The build pipeline runs on Kubernetes", Class: "world", Entities: []string{"Kubernetes"}}},
	)
	got, err := e.Recall(t.Context(), "tenant", mnemonic.RecallQuery{
		Query: "Lisbon", Types: []mnemonic.RecordType{mnemonic.RecordFact}, Budget: 500,
	})
	if err != nil {
		t.Fatalf("Recall() = %v", err)
	}
	if len(got.Records) == 0 || !strings.Contains(got.Records[0].Record.Text, "Lisbon") {
		t.Errorf("Recall() = %v, want the fact about Lisbon first", recalled(got))
	}
	if got.Spent == 0 || got.Spent > got.Budget {
		t.Errorf("spent %d of %d", got.Spent, got.Budget)
	}
}

// lisbonEmbedder puts the query "Lisbon" beside the fact that names it, and
// puts everything else at a right angle to both.
type lisbonEmbedder struct{}

func (lisbonEmbedder) Format() embedding.Format {
	return embedding.Format{Model: "lisbon", Dimensions: 3}
}

func (lisbonEmbedder) Embed(_ context.Context, texts []string) (embedding.Result, error) {
	vectors := make([][]float32, len(texts))
	for i, t := range texts {
		if strings.Contains(t, "Lisbon") {
			vectors[i] = []float32{1, 0, 0}
			continue
		}
		vectors[i] = []float32{0, 1, 0}
	}
	return embedding.Result{
		Format:  embedding.Format{Model: "lisbon", Dimensions: 3},
		Vectors: vectors,
	}, nil
}

// The graph returns no record of its own. It states how far a record the other
// searches found is about the subjects they found, and a record that shares a
// subject with the query and nothing else does not answer it.
func TestTheGraphReturnsNoFactOfItsOwn(t *testing.T) {
	// The second fact never names Lisbon and shares the entity Bob with the
	// first, so the graph is the only search that reaches it.
	s := open(t)
	em := mnemonic.WithEmbedder(lisbonEmbedder{})
	for _, set := range [][]factOut{
		{{Text: "Bob moved to Lisbon", Class: "world", Entities: []string{"Bob", "Lisbon"}}},
		{{Text: "Bob prefers morning meetings", Class: "world", Entities: []string{"Bob"}}},
	} {
		runExtraction(t, s, extracting(set...),
			mnemonic.DocumentInput{Time: time.Now()}, "a turn of the conversation", em)
	}
	e := newEngine(t, s, em)

	got, err := e.Recall(t.Context(), "tenant", mnemonic.RecallQuery{
		Query: "Lisbon", Types: []mnemonic.RecordType{mnemonic.RecordFact}, Budget: 500,
	})
	if err != nil {
		t.Fatalf("Recall() = %v", err)
	}
	var words, entities int = -1, -1
	for i, m := range got.Records {
		if strings.Contains(m.Record.Text, "Lisbon") {
			words = i
		}
		if strings.Contains(m.Record.Text, "morning meetings") {
			entities = i
		}
	}
	if words < 0 {
		t.Fatalf("Recall() = %v, want the fact that holds the word", recalled(got))
	}
	if entities < 0 {
		t.Errorf("Recall() = %v, want the fact the entities of the seeds reach", recalled(got))
	} else if entities < words {
		t.Errorf("Recall() = %v, want the fact that holds the word first", recalled(got))
	}
}

func TestTheGraphDoesNotWalkOutFromAMatchOnWordsAlone(t *testing.T) {
	// No embedder, so the search over meaning finds nothing and seeds nothing.
	// The words still find the first fact, and the graph walks out from none of
	// it, so the second fact is not reached.
	_, e := remembered(t,
		[]factOut{{Text: "Bob moved to Lisbon", Class: "world", Entities: []string{"Bob", "Lisbon"}}},
		[]factOut{{Text: "Bob prefers morning meetings", Class: "world", Entities: []string{"Bob"}}},
	)
	got, err := e.Recall(t.Context(), "tenant", mnemonic.RecallQuery{
		Query: "Lisbon", Types: []mnemonic.RecordType{mnemonic.RecordFact}, Budget: 500,
	})
	if err != nil {
		t.Fatalf("Recall() = %v", err)
	}
	for _, m := range got.Records {
		if strings.Contains(m.Record.Text, "morning meetings") {
			t.Errorf("Recall() = %v, want nothing the graph reached from a match on words",
				recalled(got))
		}
	}
}
func TestRecallNarrowsByClassAndTag(t *testing.T) {
	_, e := remembered(t, []factOut{
		{Text: "Bob prefers morning meetings", Class: "world", Entities: []string{"Bob"}},
		{Text: "The agent rescheduled the standup", Class: "experience"},
	})
	got, err := e.Recall(t.Context(), "tenant", mnemonic.RecallQuery{
		Query: "meetings standup", Class: mnemonic.ClassExperience,
		Types: []mnemonic.RecordType{mnemonic.RecordFact}, Budget: 500,
	})
	if err != nil {
		t.Fatalf("Recall() = %v", err)
	}
	for _, m := range got.Records {
		if m.Record.Class != mnemonic.ClassExperience {
			t.Errorf("Recall() returned a %s fact under a filter for experience: %q",
				m.Record.Class, m.Record.Text)
		}
	}
	if len(got.Records) == 0 {
		t.Error("Recall() returned nothing, want the one experience fact")
	}
}

func TestRecallReturnsOneRecordWhenNothingFits(t *testing.T) {
	_, e := remembered(t, []factOut{
		{Text: strings.Repeat("a long claim about Lisbon ", 40), Class: "world"},
	})
	got, err := e.Recall(t.Context(), "tenant", mnemonic.RecallQuery{
		Query: "Lisbon", Types: []mnemonic.RecordType{mnemonic.RecordFact}, Budget: 5,
	})
	if err != nil {
		t.Fatalf("Recall() = %v", err)
	}
	if len(got.Records) != 1 {
		t.Errorf("Recall() returned %d records, want the first whole so that an empty "+
			"answer and no such memory do not look the same", len(got.Records))
	}
}

func TestRecallSkipsALongRecordAndKeepsTheShorterOnesBehindIt(t *testing.T) {
	_, e := remembered(t, []factOut{
		{Text: "Lisbon " + strings.Repeat("word ", 200), Class: "world"},
		{Text: "Lisbon is warm", Class: "world"},
	})
	got, err := e.Recall(t.Context(), "tenant", mnemonic.RecallQuery{
		Query: "Lisbon", Types: []mnemonic.RecordType{mnemonic.RecordFact}, Budget: 60,
	})
	if err != nil {
		t.Fatalf("Recall() = %v", err)
	}
	if len(got.Records) == 0 {
		t.Fatal("Recall() returned nothing")
	}
	for _, m := range got.Records {
		if m.Tokens > got.Budget {
			t.Errorf("a record of %d tokens came back under a budget of %d", m.Tokens, got.Budget)
		}
	}
}

func TestRecallOfAnEmptyStoreReturnsNothing(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	got, err := e.Recall(t.Context(), "tenant", mnemonic.RecallQuery{Query: "anything", Budget: 500})
	if err != nil {
		t.Fatalf("Recall() = %v", err)
	}
	if len(got.Records) != 0 {
		t.Errorf("Recall() = %v, want nothing from an empty store", recalled(got))
	}
}

func TestRecallNeedsABudget(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	if _, err := e.Recall(t.Context(), "tenant", mnemonic.RecallQuery{Query: "x"}); err == nil {
		t.Error("Recall() took a budget of zero")
	}
}

// Every recall asks each search for the ceiling on its depth, whatever its
// budget, and the ceiling is the one the engine was given.
func TestRecallAsksEachSearchForItsCeiling(t *testing.T) {
	var made []factOut
	for i := range 12 {
		made = append(made, factOut{
			Text:     fmt.Sprintf("fact %d about Lisbon and the weather there", i),
			Class:    "world",
			Entities: []string{"Lisbon"},
		})
	}
	s, e := remembered(t, made)

	deep := func(e *mnemonic.Engine, budget int) int {
		t.Helper()
		got, err := e.Recall(t.Context(), "tenant", mnemonic.RecallQuery{
			Query: "Lisbon", Types: []mnemonic.RecordType{mnemonic.RecordFact}, Budget: budget,
		})
		if err != nil {
			t.Fatalf("Recall() = %v", err)
		}
		return got.Depth
	}

	for _, budget := range []int{30, 4000} {
		if got := deep(e, budget); got != mnemonic.DefaultCandidates {
			t.Errorf("a budget of %d searched %d deep, want the ceiling of %d", budget, got, mnemonic.DefaultCandidates)
		}
	}
	narrow := newEngine(t, s, mnemonic.WithMaxCandidates(50))
	if got := deep(narrow, 30); got != 50 {
		t.Errorf("an engine with a ceiling of 50 searched %d deep, want 50", got)
	}
}

func TestRecallOfAnEmptyStoreSearchesTheCeiling(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	got, err := e.Recall(t.Context(), "tenant", mnemonic.RecallQuery{Query: "x", Budget: 500})
	if err != nil {
		t.Fatalf("Recall() = %v", err)
	}
	if got.Depth != mnemonic.DefaultCandidates {
		t.Errorf("Depth = %d over a store that holds nothing, want the ceiling of %d",
			got.Depth, mnemonic.DefaultCandidates)
	}
}

func TestTheCeilingOfARecallIsWhatTheApplicationSet(t *testing.T) {
	// Enough facts that a large budget would search past the ceiling, so the
	// ceiling is what the depth comes to.
	var made []factOut
	for i := range 40 {
		made = append(made, factOut{
			Text:     fmt.Sprintf("fact %d about Lisbon and the weather there", i),
			Class:    "world",
			Entities: []string{"Lisbon"},
		})
	}
	s, _ := remembered(t, made)

	const ceiling = 12
	e := newEngine(t, s, mnemonic.WithMaxCandidates(ceiling))
	got, err := e.Recall(t.Context(), "tenant", mnemonic.RecallQuery{
		Query: "Lisbon", Types: []mnemonic.RecordType{mnemonic.RecordFact}, Budget: 1 << 20,
	})
	if err != nil {
		t.Fatalf("Recall() = %v", err)
	}
	if got.Depth != ceiling {
		t.Errorf("Depth = %d, want the %d the application set", got.Depth, ceiling)
	}
	// The ceiling bounds the answer as well as the search.
	if len(got.Records) > ceiling {
		t.Errorf("Recall() returned %d records, want no more than the ceiling of %d",
			len(got.Records), ceiling)
	}
}

func TestACeilingBelowOneIsAnError(t *testing.T) {
	if _, err := mnemonic.New(open(t), mnemonic.WithMaxCandidates(0)); err == nil {
		t.Error("New() took a ceiling of zero, want an error")
	}
}
