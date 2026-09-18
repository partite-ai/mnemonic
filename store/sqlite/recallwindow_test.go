package sqlite

import (
	"strings"
	"testing"
	"time"

	"github.com/partite-ai/mnemonic"
)

// The days the facts of these tests were said on and hold over.
var (
	lastWeek = time.Date(2025, 4, 7, 12, 0, 0, 0, time.UTC)
	thisWeek = time.Date(2025, 4, 14, 12, 0, 0, 0, time.UTC)
)

// saidOverTime ingests one fact said last week and one said this week, and a
// third said this week that holds over a period in last week.
func saidOverTime(t *testing.T) (*Store, *mnemonic.Engine) {
	t.Helper()
	s := open(t, WithCommonTerms(1))
	runExtraction(t, s, extracting(
		factOut{Text: "Bob shipped the parser", Class: "world", Entities: []string{"Bob"}},
	), mnemonic.DocumentInput{Time: lastWeek}, "a turn of the conversation")
	runExtraction(t, s, extracting(
		factOut{Text: "Bob shipped the scheduler", Class: "world", Entities: []string{"Bob"}},
	), mnemonic.DocumentInput{Time: thisWeek}, "another turn")
	// Said this week, about last week.
	runExtraction(t, s, extracting(
		factOut{Text: "Bob was on call the week before", Class: "world", Entities: []string{"Bob"}, Start: day(lastWeek.AddDate(0, 0, -1)), End: day(lastWeek.AddDate(0, 0, 1))},
	), mnemonic.DocumentInput{Time: thisWeek}, "a third turn")
	return s, newEngine(t, s)
}

// texts returns the text of every fact a recall over a window returned.
func recalledIn(t *testing.T, e *mnemonic.Engine, window mnemonic.TimeWindow) []string {
	t.Helper()
	got, err := e.Recall(t.Context(), "tenant", mnemonic.RecallQuery{
		Query:      "Bob",
		Types:      []mnemonic.RecordType{mnemonic.RecordFact},
		TimeWindow: window,
		Budget:     500,
	})
	if err != nil {
		t.Fatalf("Recall() = %v", err)
	}
	return recalled(got)
}

func holdsText(held []string, want string) bool {
	for _, text := range held {
		if text == want {
			return true
		}
	}
	return false
}

func TestARecallWithNoWindowReturnsEveryFact(t *testing.T) {
	_, e := saidOverTime(t)
	if got := recalledIn(t, e, mnemonic.TimeWindow{}); len(got) != 3 {
		t.Errorf("a recall with no window returned %v, want all three facts", got)
	}
}

// A window takes what was said in it, and what a claim of another date says
// holds over it.
func TestAWindowTakesWhatWasSaidInItAndWhatItCovers(t *testing.T) {
	_, e := saidOverTime(t)
	got := recalledIn(t, e, mnemonic.TimeWindow{
		From:   lastWeek.AddDate(0, 0, -2),
		Before: lastWeek.AddDate(0, 0, 2),
	})
	if !holdsText(got, "Bob shipped the parser") {
		t.Errorf("the recall returned %v, want the fact said in the window", got)
	}
	if !holdsText(got, "Bob was on call the week before") {
		t.Errorf("the recall returned %v, want the fact whose period covers the window", got)
	}
	if holdsText(got, "Bob shipped the scheduler") {
		t.Errorf("the recall returned %v, which was said outside the window", got)
	}
}

func TestAWindowOpenAtItsEndTakesEverythingFromItsStart(t *testing.T) {
	_, e := saidOverTime(t)
	got := recalledIn(t, e, mnemonic.TimeWindow{From: thisWeek.AddDate(0, 0, -1)})
	if !holdsText(got, "Bob shipped the scheduler") {
		t.Errorf("the recall returned %v, want the fact said after the start", got)
	}
	if holdsText(got, "Bob shipped the parser") {
		t.Errorf("the recall returned %v, which was said before the start", got)
	}
}

func TestAWindowOpenAtItsStartTakesEverythingUpToItsEnd(t *testing.T) {
	_, e := saidOverTime(t)
	got := recalledIn(t, e, mnemonic.TimeWindow{Before: lastWeek.AddDate(0, 0, 1)})
	if !holdsText(got, "Bob shipped the parser") {
		t.Errorf("the recall returned %v, want the fact said before the end", got)
	}
	if holdsText(got, "Bob shipped the scheduler") {
		t.Errorf("the recall returned %v, which was said after the end", got)
	}
}

// The window narrows every arm, so a search by meaning is bounded by it as
// well as a search over words.
func TestAWindowNarrowsTheSearchByMeaning(t *testing.T) {
	s, _ := saidOverTime(t)
	e := newEngine(t, s)
	got, err := e.Recall(t.Context(), "tenant", mnemonic.RecallQuery{
		Query:      "nothing that matches these words",
		Types:      []mnemonic.RecordType{mnemonic.RecordFact},
		TimeWindow: mnemonic.TimeWindow{Before: lastWeek.AddDate(0, 0, 1)},
		Budget:     500,
	})
	if err != nil {
		t.Fatalf("Recall() = %v", err)
	}
	for _, m := range got.Records {
		if m.Record.Text == "Bob shipped the scheduler" {
			t.Errorf("a search that matched no words returned %q, which is outside the window",
				m.Record.Text)
		}
	}
}

// A chunk holds no time of its own, so a window reads the day the document it
// came from was said.
func TestAWindowNarrowsChunksByTheTimeOfTheirDocument(t *testing.T) {
	s, _ := saidOverTime(t)
	e := newEngine(t, s)
	ask := func(window mnemonic.TimeWindow) []string {
		t.Helper()
		got, err := e.Recall(t.Context(), "tenant", mnemonic.RecallQuery{
			Query:      "conversation",
			Types:      []mnemonic.RecordType{mnemonic.RecordChunk},
			TimeWindow: window,
			Budget:     500,
		})
		if err != nil {
			t.Fatalf("Recall() = %v", err)
		}
		return recalled(got)
	}
	// The turn that holds the word was said last week.
	if got := ask(mnemonic.TimeWindow{}); len(got) != 1 {
		t.Fatalf("a recall of chunks with no window returned %v, want the turn that holds the word", got)
	}
	if got := ask(mnemonic.TimeWindow{Before: lastWeek.AddDate(0, 0, 1)}); len(got) != 1 {
		t.Errorf("a window that covers the day it was said returned %v, want the turn", got)
	}
	if got := ask(mnemonic.TimeWindow{From: thisWeek.AddDate(0, 0, -1)}); len(got) != 0 {
		t.Errorf("a window after the day it was said returned %v, want nothing", got)
	}
}

// The window holds the moment it starts from and stops short of the moment it
// runs to, so two windows that meet hold a record on the join one time.
//
// A record can still be in both when it matches on the other half: a claim said
// this week about last week is in the window of what was said this week and in
// the window of what holds over last week, which is two questions answered and
// not one record counted twice.
func TestAWindowHoldsItsStartAndStopsShortOfItsEnd(t *testing.T) {
	_, e := saidOverTime(t)
	const said = "Bob shipped the scheduler" // said at thisWeek, and holds no period

	if got := recalledIn(t, e, mnemonic.TimeWindow{From: thisWeek}); !holdsText(got, said) {
		t.Errorf("a window from the moment it was said returned %v, want the fact", got)
	}
	if got := recalledIn(t, e, mnemonic.TimeWindow{Before: thisWeek}); holdsText(got, said) {
		t.Errorf("a window up to the moment it was said returned %v, want it left out", got)
	}
}

// TestARecalledTurnStatesWhoSaidIt reads a conversation back and checks that
// each turn comes with the speaker of its document. An application that shows a
// conversation, or puts it in a prompt, states who said each turn from this.
func TestARecalledTurnStatesWhoSaidIt(t *testing.T) {
	s := open(t)
	e := engineWith(t, s, namedEmbedder{"model", 3}, nil)
	p := mnemonic.Partition("tenant")
	prepareIn(t, e, p)

	said := []struct {
		text    string
		speaker *mnemonic.Speaker
	}{
		{"Where is my order?", &mnemonic.Speaker{Name: "Ada", Role: mnemonic.SpeakerExternal}},
		{"It shipped on Tuesday.", &mnemonic.Speaker{Name: "support", Role: mnemonic.SpeakerAgent}},
		{"A note with no speaker.", nil},
	}
	for i, turn := range said {
		if _, err := e.Ingest(t.Context(), p, mnemonic.DocumentInput{
			Conversation: "one",
			Sequence:     int64(i + 1),
			Speaker:      turn.speaker,
		}, strings.NewReader(turn.text)); err != nil {
			t.Fatalf("Ingest() = %v", err)
		}
	}

	got, err := e.Recall(t.Context(), p, mnemonic.RecallQuery{Conversation: "one", Budget: 1000})
	if err != nil {
		t.Fatalf("Recall() = %v", err)
	}
	if len(got.Records) != len(said) {
		t.Fatalf("%d turns, want %d", len(got.Records), len(said))
	}
	for i, record := range got.Records {
		want := said[i].speaker
		held := record.Record.Speaker
		if want == nil {
			if held != nil {
				t.Errorf("turn %d has the speaker %+v, want none", i, held)
			}
			continue
		}
		if held == nil {
			t.Errorf("turn %d has no speaker, want %+v", i, want)
			continue
		}
		if held.Name != want.Name || held.Role != want.Role {
			t.Errorf("turn %d was said by %+v, want %+v", i, held, want)
		}
	}
}
