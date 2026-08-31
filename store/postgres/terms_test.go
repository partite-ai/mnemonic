package postgres

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/partite-ai/mnemonic"
	"github.com/partite-ai/mnemonic/store"
)

// frequencies writes turns so that each word is in a known share of them:
// "every" in all twenty, "half" in ten, "rare" in two, "one" in one.
func frequencies(t *testing.T, s *Store) {
	t.Helper()
	e := newEngine(t, s)
	for i := range 20 {
		text := "every"
		if i < 10 {
			text += " half"
		}
		if i < 2 {
			text += " rare"
		}
		if i < 1 {
			text += " one"
		}
		if _, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{
			Conversation: "conv-1", Sequence: int64(i),
		}, strings.NewReader(text)); err != nil {
			t.Fatalf("Ingest() = %v", err)
		}
	}
	analyze(t, s)
}

// withCommonFloor sets how many records the index holds before a search leaves
// out a word for being common. The stores of these tests hold a few records.
func withCommonFloor(n int) Option {
	return func(o *options) { o.commonFloor = n }
}

// chosen returns the terms a search asks for, given a query.
func chosen(t *testing.T, s *Store, query string) []string {
	t.Helper()
	var out []string
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		c := tx.(*readTx).conn
		var err error
		out, err = c.selective(ctx, query)
		return err
	}); err != nil {
		t.Fatalf("selective() = %v", err)
	}
	return out
}

func TestBothFiltersKeepTheOrderOfTheQuery(t *testing.T) {
	// Two terms of four survive, and they come back in the order the query
	// wrote them and not in the order of how rare they are.
	s := lexemeStore(t, WithCommonTerms(0.4), WithQueryTerms(2), withCommonFloor(0))
	frequencies(t, s)

	got := chosen(t, s, "every one half rare")
	want := []string{"one", "rare"}
	if !slices.Equal(got, want) {
		t.Errorf("selective() = %v, want %v: the rarest two, in the order they were written", got, want)
	}
}

func TestTheCommonFilterRunsBeforeTheCap(t *testing.T) {
	// "every" is in every record and goes first, so the cap of two chooses
	// between the three that are left rather than counting it.
	s := lexemeStore(t, WithCommonTerms(0.4), WithQueryTerms(2), withCommonFloor(0))
	frequencies(t, s)

	got := chosen(t, s, "every half rare one")
	if slices.Contains(got, "every") {
		t.Errorf("selective() = %v, want the word every record holds left out", got)
	}
	want := []string{"rare", "one"}
	if !slices.Equal(got, want) {
		t.Errorf("selective() = %v, want %v", got, want)
	}
}

func TestEachFilterRunsOnItsOwn(t *testing.T) {
	for _, c := range []struct {
		name  string
		opts  []Option
		query string
		want  []string
	}{
		{
			// Twenty records, so a share of 0.4 admits a term in eight of
			// them. "every" is in twenty and "half" in ten, so both go.
			name:  "no cap, so the common filter alone",
			opts:  []Option{WithCommonTerms(0.4), WithQueryTerms(0), withCommonFloor(0)},
			query: "every half rare one",
			want:  []string{"rare", "one"},
		},
		{
			// Every term is admitted, and the cap takes the two rarest.
			name:  "no common filter, so the cap alone",
			opts:  []Option{WithCommonTerms(1), WithQueryTerms(2)},
			query: "every half rare one",
			want:  []string{"rare", "one"},
		},
		{
			name:  "neither, so every term",
			opts:  []Option{WithCommonTerms(1), WithQueryTerms(0)},
			query: "every half rare one",
			want:  []string{"every", "half", "rare", "one"},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := lexemeStore(t, c.opts...)
			frequencies(t, s)
			if got := chosen(t, s, c.query); !slices.Equal(got, c.want) {
				t.Errorf("selective() = %v, want %v", got, c.want)
			}
		})
	}
}

func TestAQueryOfCommonWordsAloneKeepsThemAll(t *testing.T) {
	s := lexemeStore(t, WithCommonTerms(0.4), WithQueryTerms(16), withCommonFloor(0))
	frequencies(t, s)

	got := chosen(t, s, "every half")
	want := []string{"every", "half"}
	if !slices.Equal(got, want) {
		t.Errorf("selective() = %v, want %v: a search for something beats one for nothing", got, want)
	}
}

func TestTheCapCountsTermsAndNotWords(t *testing.T) {
	s := lexemeStore(t, WithCommonTerms(1), WithQueryTerms(3))
	frequencies(t, s)

	// The same word written twice is one term, so it takes one place.
	got := chosen(t, s, "one one rare half every")
	if len(got) != 3 {
		t.Errorf("selective() = %v, want three terms", got)
	}
	if fmt.Sprint(got) != fmt.Sprint([]string{"one", "rare", "half"}) {
		t.Errorf("selective() = %v, want the three rarest in written order", got)
	}
}
