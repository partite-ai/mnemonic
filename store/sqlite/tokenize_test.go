package sqlite

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/partite-ai/mnemonic"
	"github.com/partite-ai/mnemonic/store"
)

// indexed returns the terms that the index wrote for a text, which is what
// tokenize must produce.
func indexed(t *testing.T, s *Store, text string) []string {
	t.Helper()
	e := newEngine(t, s)
	if _, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{},
		strings.NewReader(text)); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	var out []string
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		for row, err := range tx.(*readTx).conn.Query(ctx,
			`SELECT term FROM memory_fts_vocab WHERE col = 'body' ORDER BY term`) {
			if err != nil {
				return err
			}
			var term string
			if err := row.Scan(&term); err != nil {
				return err
			}
			out = append(out, term)
		}
		return nil
	}); err != nil {
		t.Fatalf("read the vocabulary: %v", err)
	}
	return out
}

// TestTokenizeWritesWhatTheIndexWrites is the property that matters: a query
// looks up the vocabulary by term, so it must produce the terms the index put
// there.
func TestTokenizeWritesWhatTheIndexWrites(t *testing.T) {
	for _, text := range []string{
		"Café RÉSUMÉ naïve",
		"I can't deploy on Render",
		"rock'n'roll and Kubernetes_v2",
		"Bob's meeting is at six o'clock",
		"ÜBER die Straße",
		"3.14 and 42",
		"łódź Øresund",
	} {
		t.Run(text, func(t *testing.T) {
			s := open(t)
			wrote := indexed(t, s, text)
			got := queryTermsOf(t, s, text)
			// The vocabulary also holds the partition and the conversation,
			// which the index keeps in columns of their own, so the property
			// is that every term of the query is one the index wrote.
			for _, term := range got {
				if !slices.Contains(wrote, term) {
					t.Errorf("the query asks for %q from %q, and the index wrote %v",
						term, text, wrote)
				}
			}
			if len(got) == 0 {
				t.Errorf("%q gave no terms", text)
			}
		})
	}
}

// queryTermsOf returns the terms a search asks for, given a text.
func queryTermsOf(t *testing.T, s *Store, text string) []string {
	t.Helper()
	var out []string
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		out, err = tx.(*readTx).conn.queryWords(text)
		return err
	}); err != nil {
		t.Fatalf("queryWords() = %v", err)
	}
	return out
}

func TestTheTokenizerIsSafeForConcurrentSearches(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	conversation(t, e, "conv-1", "Café Kubernetes deploy", "ÜBER the Straße", "rock'n'roll")

	var wg sync.WaitGroup
	for i := range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			text := []string{"Café", "Kubernetes ÜBER", "can't deploy the Straße"}[i%3]
			got := queryTermsOf(t, s, text)
			if len(got) == 0 {
				t.Errorf("%q gave no terms", text)
			}
		}()
	}
	wg.Wait()
}

func TestTheTokenizerFoldsTheSameWayTheIndexDoes(t *testing.T) {
	s := open(t)
	// The letters the index folds, checked against what a query asks for.
	for _, c := range []struct{ in, want string }{
		{"Café", "cafe"}, {"RÉSUMÉ", "resume"}, {"naïve", "naive"},
		{"ÜBER", "uber"}, {"łódź", "łodz"}, {"Øresund", "øresund"},
		{"Straße", "straße"},
	} {
		got := queryTermsOf(t, s, c.in)
		if len(got) != 1 || got[0] != c.want {
			t.Errorf("%q gave %v, want [%q]", c.in, got, c.want)
		}
	}
}

func TestTheQueryKeepsTheOrderItWasWrittenIn(t *testing.T) {
	s := open(t)
	// The index lists its terms in its own order, and the offset it gives each
	// one is the order of the text. A tie between two words held by the same
	// number of records breaks by which came first, so the order has to hold.
	got := queryTermsOf(t, s, "zebra apple Café apple mango")
	want := []string{"zebra", "apple", "cafe", "mango"}
	if !slices.Equal(got, want) {
		t.Errorf("queryWords() = %v, want %v", got, want)
	}
}

func TestTheQueryOrderDoesNotChangeBetweenRuns(t *testing.T) {
	s := open(t)
	const text = "the quick brown fox jumps over the lazy dog near Zürich"
	first := queryTermsOf(t, s, text)
	for range 20 {
		if got := queryTermsOf(t, s, text); !slices.Equal(got, first) {
			t.Fatalf("queryWords() = %v, and gave %v before", got, first)
		}
	}
}
