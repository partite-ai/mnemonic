package postgres

import (
	"context"
	"strings"
	"testing"

	"github.com/partite-ai/mnemonic"
	"github.com/partite-ai/mnemonic/store"
)

// spread writes turns where one word is in every one and another is in a
// single turn.
func spread(t *testing.T, s *Store) *mnemonic.Engine {
	t.Helper()
	e := newEngine(t, s)
	for i := range 30 {
		text := "the project is going well and the team is happy about the project"
		if i == 17 {
			text = "the project uses Kubernetes for the build pipeline"
		}
		if _, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{
			Conversation: "conv-1", Sequence: int64(i),
		}, strings.NewReader(text)); err != nil {
			t.Fatalf("Ingest() = %v", err)
		}
	}
	analyze(t, s)
	return e
}

func TestASearchKeepsTheWordsFewestRecordsHold(t *testing.T) {
	s := lexemeStore(t, WithQueryTerms(1))
	e := spread(t, s)

	// "project" is in every turn and "Kubernetes" in one. Keeping one word
	// must keep the one that separates them.
	got := readTurns(t, e, "conv-1", "what does the project use Kubernetes for", 200)
	if len(got.Records) == 0 {
		t.Fatal("a read of the conversation returned nothing")
	}
	if !strings.Contains(got.Records[0].Record.Text, "Kubernetes") {
		t.Errorf("the first record is %q, want the turn that holds the rare word",
			got.Records[0].Record.Text)
	}
	if got.Records[0].Ranks.Text != 1 {
		t.Errorf("the words search put it at %d, want first", got.Records[0].Ranks.Text)
	}
}

func TestASearchLeavesOutAWordMostRecordsHold(t *testing.T) {
	// "project" is in all thirty turns and "Kubernetes" in one, so at a share
	// of 0.4 the common word goes and the rare one stays.
	s := lexemeStore(t, WithCommonTerms(0.4), withCommonFloor(0))
	e := spread(t, s)

	got := readTurns(t, e, "conv-1", "what does the project use Kubernetes for", 200)
	if got.TextFound != 1 {
		t.Errorf("the words search found %d records, want the one that holds the rare word", got.TextFound)
	}
}

// An index below the floor leaves out no word for being common, so the word
// that every turn holds still matches.
func TestASmallIndexKeepsItsCommonWords(t *testing.T) {
	s := lexemeStore(t, WithCommonTerms(0.4))
	e := spread(t, s)

	got := readTurns(t, e, "conv-1", "what does the project use Kubernetes for", 200)
	if got.TextFound < 10 {
		t.Errorf("the words search found %d records, want the common word to match many", got.TextFound)
	}
}

func TestASearchThatKeepsEveryWordFindsTheCommonOnesToo(t *testing.T) {
	s := lexemeStore(t, WithCommonTerms(1))
	e := spread(t, s)

	got := readTurns(t, e, "conv-1", "what does the project use Kubernetes for", 200)
	if got.TextFound < 10 {
		t.Errorf("the words search found %d records, want the common word to match many", got.TextFound)
	}
}

func TestAQuestionOfNothingButCommonWordsStillSearches(t *testing.T) {
	s := lexemeStore(t, WithCommonTerms(0.4))
	e := spread(t, s)

	// Every word of this question is in every turn. Leaving them all out
	// would search for nothing, so they are kept.
	got := readTurns(t, e, "conv-1", "the project", 200)
	if got.TextFound == 0 {
		t.Error("the words search found nothing, want it to keep what it had")
	}
}

func TestAWordNoRecordHoldsGivesUpItsPlace(t *testing.T) {
	s := lexemeStore(t, WithQueryTerms(1))
	e := spread(t, s)

	// Nothing holds "quokka", so a search over words gains nothing by keeping
	// it. The place goes to a word that matches something.
	got := readTurns(t, e, "conv-1", "quokka project", 200)
	if got.TextFound == 0 {
		t.Error("the words search found nothing, want it to keep the word that matches")
	}
}

func TestSelectivityAppliesToFactsToo(t *testing.T) {
	s := lexemeStore(t, WithQueryTerms(1))
	var got []store.RecordRef
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		got, err = tx.SearchText(ctx, store.RecallFilter{
			Types: []store.RecordType{store.RecordFact},
		}, "anything at all", nil, 10)
		return err
	}); err != nil {
		t.Fatalf("SearchText() = %v", err)
	}
	if len(got) != 0 {
		t.Errorf("SearchText() = %v over a store with no facts", got)
	}
}
