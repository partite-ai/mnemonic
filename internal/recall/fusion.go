package recall

import (
	"cmp"
	"math"
	"slices"
	"time"

	"github.com/partite-ai/mnemonic/store"
)

// The searches that find records. Each one weighs the same in the fusion.
type arm int

const (
	armText arm = iota
	armMeaning
	arms
)

// sortRanked puts the best score first, and settles a tie by identity so that
// one set of candidates gives one order.
func sortRanked(in []ranked) {
	slices.SortFunc(in, func(a, b ranked) int {
		if c := cmp.Compare(b.Score, a.Score); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Ref.Type, b.Ref.Type); c != 0 {
			return c
		}
		return cmp.Compare(a.Ref.ID, b.Ref.ID)
	})
}

// a fusion gathers what each arm found and merges them.
//
// Reciprocal rank fusion works on the position of a record inside each arm and
// not on the number each arm produced, so nothing has to bring a distance, a
// text score and a date difference onto one scale.
type fusion struct {
	// at holds, for each record, what each arm said about it: where the arm
	// put it, whether the arm ran, and what the arm contributes for the record
	// when it did not return it.
	at    map[store.RecordRef]*[arms]Rank
	order []store.RecordRef
	found [arms]int

	// scores is what each arm measured about each record it returned, on the
	// scale of that arm. Nothing ranks by it: the merge reads the places, and
	// a caller reads this to see what the searches measured.
	scores map[store.RecordRef]*[arms]float64

	// depth is how many records each arm was asked for, which is what a place
	// is read against. [Spread] takes the K of the fusion from it.
	depth int
}

func newFusion(depth int) *fusion {
	return &fusion{
		at:     make(map[store.RecordRef]*[arms]Rank),
		scores: make(map[store.RecordRef]*[arms]float64),
		depth:  depth,
	}
}

// addFound keeps what one arm returned, in its order, with what that arm
// measured about each record.
func (f *fusion) addFound(a arm, found []store.Found) {
	refs := make([]store.RecordRef, len(found))
	for i, held := range found {
		refs[i] = held.Ref
		measured, seen := f.scores[held.Ref]
		if !seen {
			measured = &[arms]float64{}
			f.scores[held.Ref] = measured
		}
		measured[a] = held.Score
	}
	f.add(a, refs)
}

// scoresOf returns what each arm measured about one record, and zero for an
// arm that did not return it.
func (f *fusion) scoresOf(ref store.RecordRef) (text, meaning float64) {
	measured, seen := f.scores[ref]
	if !seen {
		return 0, 0
	}
	return measured[armText], measured[armMeaning]
}

// see keeps a record, in the order it was first seen, and returns what the arms
// have said about it.
func (f *fusion) see(ref store.RecordRef) *[arms]Rank {
	places, seen := f.at[ref]
	if !seen {
		places = &[arms]Rank{}
		f.at[ref] = places
		f.order = append(f.order, ref)
	}
	return places
}

// add records what one arm returned, in its order.
func (f *fusion) add(a arm, refs []store.RecordRef) {
	f.found[a] = len(refs)
	for i, ref := range refs {
		places := f.see(ref)
		if places[a].At == 0 {
			places[a] = Rank{At: i + 1, Ran: true}
		}
	}
}

// ran marks an arm as one that could speak about every record the arms have
// reached, so that a record it did not return is marked down rather than
// passed over.
func (f *fusion) ran(a arm) {
	for _, ref := range f.order {
		f.at[ref][a].Ran = true
	}
}

// ranksOf returns what each arm said about one record.
func (f *fusion) ranksOf(ref store.RecordRef) Ranks {
	places, seen := f.at[ref]
	if !seen {
		return Ranks{}
	}
	return Ranks{Text: places[armText], Meaning: places[armMeaning], Depth: f.depth}
}

// seeds returns what the arms have found so far.
func (f *fusion) seeds() []store.RecordRef {
	return f.order
}

// seedsOf returns what one arm found, in the order that arm put them in.
//
// The graph reads the seeds of the arm that searched by meaning, and of no
// other arm. The graph multiplies whatever it starts from: every seed reaches
// the facts that share an entity with it. A match on words can be incidental,
// and a word that two facts share is a thin reason to reach everything either
// of them names. A match on meaning is about the subject of the query, so what
// it reaches is about that subject too.
func (f *fusion) seedsOf(a arm) []store.RecordRef {
	out := make([]store.RecordRef, 0, len(f.order))
	for _, ref := range f.order {
		if f.at[ref][a].At > 0 {
			out = append(out, ref)
		}
	}
	slices.SortFunc(out, func(x, y store.RecordRef) int {
		return f.at[x][a].At - f.at[y][a].At
	})
	return out
}

// A ranked record is one record and what the fusion made of it.
type ranked struct {
	Ref   store.RecordRef
	Score float64
}

// rank merges the arms into one order, best first. [Score] gives the number,
// and the boosts that each caller adds stay outside it.
func (f *fusion) rank() []ranked {
	out := make([]ranked, 0, len(f.order))
	for _, ref := range f.order {
		out = append(out, ranked{Ref: ref, Score: Score(f.ranksOf(ref))})
	}
	// The order is by score, and by identity where two records tie, so one set
	// of candidates gives one order.
	sortRanked(out)
	return out
}

// interleave merges the arms by giving each of them a place in turn: the first
// result of each arm, then the second of each, and so on. A record that two
// arms returned takes the higher of its two places, and it appears one time.
//
// This is the fusion that consolidation reads. The observation it looks for is
// the one that is nearly the same as a fact, and a record like that stands at
// the top of one arm and is absent from the others. Reciprocal rank fusion
// rewards agreement between arms, so it scores that record low and can push it
// out of the budget. Here the top of every arm is returned.
func (f *fusion) interleave() []ranked {
	lists := make([][]store.RecordRef, arms)
	for a := range arms {
		lists[a] = f.seedsOf(a)
	}
	seen := make(map[store.RecordRef]bool, len(f.order))
	out := make([]ranked, 0, len(f.order))
	for round := 0; ; round++ {
		reached := false
		for a := range arms {
			if round >= len(lists[a]) {
				continue
			}
			reached = true
			ref := lists[a][round]
			if seen[ref] {
				continue
			}
			seen[ref] = true
			out = append(out, ranked{Ref: ref, Score: 1 / float64(len(out)+1)})
		}
		if !reached {
			return out
		}
	}
}

// relevance spreads the position of a record in the fused list across 0.1 to
// 1.0. The boosts multiply a relevance between zero and one, and the fusion
// score is a small number with uneven spacing, so the position serves better
// than the score that produced it.
func relevance(at, of int) float64 {
	if of <= 1 {
		return 1
	}
	return 1 - 0.9*float64(at)/float64(of-1)
}

// Boosts are what a recall multiplies a score by, beside what the searches
// said about the record.
//
// None of them is anything a search read, so each says something the merge
// could not. They multiply and do not add, so each one changes a score in
// proportion to what the searches made of it. An added bonus would let a recent
// record of low relevance pass an old record of high relevance. A zero weight
// leaves its boost out.
type Boosts struct {
	// Recency lifts a record by how recently its content was said, and Origin
	// by whether a participant stated it or extraction concluded it. Each is
	// the half-width of a multiplier around one: 0.10 reaches from 0.9 to 1.1.
	Recency float64
	Origin  float64

	// Turn lifts a record by how near the head of its conversation it sits.
	// The lift falls away as one over the distance back, so the newest turn
	// takes all of it and a turn five back takes a fifth.
	Turn float64
}

// DefaultBoosts lifts a record by how recently its content was said and by
// whether a participant stated it. The two together reach about a sixth up and
// an eighth down, which reorders records of similar relevance and cannot lift a
// weak match above a strong one.
func DefaultBoosts() Boosts { return Boosts{Recency: 0.10, Origin: 0.05} }

// of is what these boosts multiply the score of one candidate by.
func (b Boosts) of(c Candidate) float64 {
	out := 1.0
	if b.Recency > 0 {
		out *= spread(recencyOf(c.Said), b.Recency)
	}
	if b.Origin > 0 {
		out *= spread(originOf(c.Origin), b.Origin)
	}
	if b.Turn > 0 {
		out *= nearer(c.Recent, b.Turn)
	}
	return out
}

// nearer is what the turn boost multiplies a score by. A record that a recall
// did not look back far enough to reach is left as it is, and so is one that
// belongs to no conversation.
func nearer(recent int, weight float64) float64 {
	if recent < 1 {
		return 1
	}
	return 1 + weight/float64(recent)
}

// spread turns a value between zero and one into a multiplier that reaches
// from 1-width to 1+width. A value of 0.5 gives exactly one, so a record that
// says nothing about a boost is unmoved by it.
func spread(v, width float64) float64 {
	return 1 + width*2*(v-0.5)
}

// recencyOf counts from when the content was said. A record with no date takes
// 0.5, which leaves it unmoved.
func recencyOf(at time.Time) float64 {
	if at.IsZero() {
		return 0.5
	}
	days := time.Since(at).Hours() / 24
	return math.Max(0.1, math.Min(1, 1-days/365))
}

// originOf puts a stated claim at the top of its range and an inferred one at
// the bottom, so a claim a participant asked mnemonic to remember comes back
// ahead of an equal claim that extraction concluded.
func originOf(o store.Origin) float64 {
	switch o {
	case store.OriginStated:
		return 1
	case store.OriginInferred:
		return 0
	default:
		return 0.5
	}
}

// expect is what the search over meaning contributes for a record it could not
// reach, because that record holds no embedding.
//
// The estimate is what a comparable record was worth. A record that cannot be
// reached got into the recall through the search over words, so the question is
// what the search over meaning said about the records that got in the same way:
// how often it returned one of them at all, times what a record it returns is
// worth on average.
//
// Both halves are measured for the query at hand and neither is a constant.
// When the two searches return the same records the estimate rises towards what
// the search over words said, and when they agree on nothing it falls to
// nothing.
func (f *fusion) expect() float64 {
	text, meaning := f.found[armText], f.found[armMeaning]
	if text == 0 || meaning == 0 {
		return 0
	}
	both := 0
	for _, ref := range f.order {
		r := f.at[ref]
		if r[armText].At > 0 && r[armMeaning].At > 0 {
			both++
		}
	}
	reaches := float64(both) / float64(text)

	// What a position in that list is worth, averaged over the whole of it.
	k := Spread(f.depth)
	worth := 0.0
	for at := 1; at <= meaning; at++ {
		worth += (k + 1) / (k + float64(at))
	}
	return reaches * worth / float64(meaning)
}

// The nearest few state what the query is about, and a walk from those reaches
// the records that state the same subject.
const graphSeeds = 20

// graphSeedsOf returns the records the search over words reads the entities of:
// the nearest by meaning, of one kind, and no more than [graphSeeds] of them.
//
// A recall that returns facts seeds from facts. A fact names the entities of
// one claim, and an observation names the entities of every fact under it, so
// an observation seed reaches much further than the claim that matched. A
// recall that returns observations alone has no fact to seed from and takes the
// observations, which reach the graph through the facts under them.
//
// The search by meaning reads the entities of those records in the query that
// finds them, so the seeds cost no read of their own.
func graphSeedsOf(filter store.RecallFilter) store.GraphSeeds {
	kind := store.RecordFact
	if !searches(filter, store.RecordFact) {
		kind = store.RecordObservation
	}
	return store.GraphSeeds{Kind: kind, Count: graphSeeds}
}

// searches reports whether a filter takes a kind of record. An empty filter
// takes every kind.
func searches(f store.RecallFilter, t store.RecordType) bool {
	if len(f.Types) == 0 {
		return true
	}
	return slices.Contains(f.Types, t)
}
