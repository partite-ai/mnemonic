package recall

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/partite-ai/mnemonic/store"
)

// A Candidate is one record that a recall weighs, in the order the arms put
// them in.
//
// It holds what the weighing and the packing read and nothing else. The text of
// a record, and everything an application reads on it, stay with the engine:
// this decides which records come back and in what order.
type Candidate struct {
	// Ranks is what each arm said about this record, and Score is what the
	// merge weighed it at. The boosts below multiply that score.
	Ranks Ranks
	Score float64

	// Said is the day the content of the record was said. A zero Said is
	// unmoved by recency.
	Said time.Time

	// Origin is who the claim came from: a participant who stated it, or
	// extraction that concluded it.
	Origin store.Origin

	// Recent is how far back this record sits from the head of its
	// conversation, counting the newest turn as one. It is zero for a record
	// further back than the recall looked, and for one that belongs to no
	// conversation.
	Recent int

	// Tokens is what the record costs against the budget.
	Tokens int

	// Fact is set when the record is a fact, and Covers are the facts that the
	// timeline of this record states word for word. A record that states a fact
	// takes the place of it: the fact gives its room back when it is already
	// packed, and is passed over when it is not.
	Fact   store.FactID
	Covers []store.FactID
}

// A Weighed is one candidate with what the recall made of it. At is where the
// candidate sits in the set that was given, so the engine reads back the record
// it built the candidate from.
type Weighed struct {
	At     int
	Score  float64
	Tokens int
}

// Pack weighs the candidates and fills a budget from the best of them.
//
// A record that does not fit in what remains is skipped and the packing
// continues, so one long record does not cost the shorter ones ranked behind
// it, the best of them included. When no record fits at all, the best one is
// taken whole, because a recall that returns nothing reads the same as one that
// found nothing.
//
// left holds what was weighed and not taken, and it is empty unless dropped is
// set.
func (e *Engine) Pack(ctx context.Context, cands []Candidate, budget int, b Boosts, dropped bool) (kept, left []Weighed, spent int) {
	weighed := e.weigh(cands, b)
	room := budget

	// out holds what the packing has taken, gone marks the entries that a
	// record later took the place of, and live counts what remains.
	var out []Weighed
	var gone []bool
	live := 0

	// at is where a fact sits in out, and covered are the facts that the
	// timeline of a record in the result already states.
	at := make(map[store.FactID]int)
	covered := make(map[store.FactID]bool)

	for i, scored := range weighed {
		c := cands[scored.At]

		// The facts that the timeline of this record states give their room
		// back when it is taken, so the fit is tested against that room as
		// well. Without this a record is passed over for the room held by the
		// very facts it would replace.
		refund := 0
		for _, fact := range c.Covers {
			if j, held := at[fact]; held && !gone[j] {
				refund += out[j].Tokens
			}
		}

		if (c.Fact != 0 && covered[c.Fact]) || scored.Tokens > room+refund {
			if dropped {
				left = append(left, scored)
			}
			continue
		}
		out = append(out, scored)
		gone = append(gone, false)
		live++
		room -= scored.Tokens
		spent += scored.Tokens
		if c.Fact != 0 {
			at[c.Fact] = len(out) - 1
		}

		// The timeline of this record states each of these facts word for
		// word, so the ones that are already packed give their room back and
		// the ones further down are passed over. A recall that asked for no
		// timeline reads no entry here, and every fact competes on its score.
		for _, fact := range c.Covers {
			covered[fact] = true
			j, held := at[fact]
			if !held || gone[j] {
				continue
			}
			gone[j] = true
			live--
			room += out[j].Tokens
			spent -= out[j].Tokens
			if dropped {
				left = append(left, out[j])
			}
		}
		if room <= 0 {
			// Nothing below this fits, and a caller that asked for the dropped
			// records wants to see what it passed over.
			if dropped {
				left = append(left, weighed[i+1:]...)
			}
			break
		}
	}

	// Nothing fit, so nothing was taken and nothing was covered. The best
	// record comes back whole, and it was the first that was passed over.
	if live == 0 && len(weighed) > 0 {
		best := weighed[0]
		out = append(out, best)
		gone = append(gone, false)
		live++
		spent += best.Tokens
		if dropped {
			left = left[1:]
		}
	}

	kept = make([]Weighed, 0, live)
	for i, s := range out {
		if !gone[i] {
			kept = append(kept, s)
		}
	}
	return kept, left, spent
}

// weigh scores every candidate and puts the best first.
//
// The boosts multiply what the merge said, so this order is the one the budget
// is filled in. A boost that ran after the budget was filled would change what
// a caller reads on each record and nothing about which records it holds.
func (e *Engine) weigh(cands []Candidate, b Boosts) []Weighed {
	out := make([]Weighed, 0, len(cands))
	for i, c := range cands {
		out = append(out, Weighed{
			At:     i,
			Score:  c.Score * b.of(c),
			Tokens: c.Tokens,
		})
	}
	// The best first, and the order the arms gave settles a tie, so that one
	// set of candidates gives one order.
	slices.SortStableFunc(out, func(a, b Weighed) int {
		if c := cmp.Compare(b.Score, a.Score); c != 0 {
			return c
		}
		return cmp.Compare(a.At, b.At)
	})
	return out
}
