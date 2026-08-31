package recall

import (
	"math"
	"testing"
)

// about reports whether two scores are the same number, allowing for the way
// binary floating point adds.
func about(got, want float64) bool { return math.Abs(got-want) < 1e-9 }

// ran is a search that reached a chunk and put it at a place.
func ran(at int) Rank { return Rank{At: at, Ran: true} }

func TestKComesFromTheDepthOfTheRead(t *testing.T) {
	span := func(depth int) float64 {
		top := Score(Ranks{Depth: depth, Text: ran(1)})
		last := Score(Ranks{Depth: depth, Text: ran(depth)})
		return top / last
	}
	// The top of a full list is worth about the same against the bottom of it,
	// whether the read was shallow or deep. The 60 that reciprocal rank fusion
	// is usually written with cannot hold that: it leaves a read at a depth of
	// twenty nearly flat.
	for _, depth := range []int{10, 40, 200} {
		if got := span(depth); got < 2.4 || got > 3.1 {
			t.Errorf("a read at a depth of %d puts its top at %.2f times its bottom, want about 3",
				depth, got)
		}
	}
}

func TestAShortListIsWeighedAgainstTheDepthAndNotItsOwnLength(t *testing.T) {
	// A read at a depth of 100. The search over words filled its list, and the
	// similarity floor let four records through to the search over meaning.
	// Both searches ran over both chunks here.
	const depth = 100
	near := Ranks{Depth: depth, Meaning: ran(4), Text: ran(0)}
	middling := Ranks{Depth: depth, Text: ran(52), Meaning: ran(0)}

	// The last of four records that were near enough is an excellent match. A
	// K from the length of each list would make it the bottom of a list of
	// four and score it like the middle of the list of words.
	if Score(near) <= Score(middling) {
		t.Errorf("the fourth of four near records scores %v and the fifty-second of a hundred %v,"+
			" want the near record higher", Score(near), Score(middling))
	}
}

func TestRecencyLiftsAMatchByHowNearTheHeadItIs(t *testing.T) {
	// The same place in the same search, at three distances from the head. The
	// score says how well the record answers the query, and recency multiplies
	// it outside.
	turns := Boosts{Turn: 0.5}
	at := func(recent int) float64 {
		return Score(Ranks{Depth: 40, Text: ran(3)}) *
			turns.of(Candidate{Recent: recent})
	}
	head, near, far := at(1), at(4), at(0)
	if head <= near || near <= far {
		t.Errorf("the head scores %v, four turns back %v, and out of reach %v,"+
			" want the lift to fall away with the distance", head, near, far)
	}
	// Recency multiplies what a search found, so it lifts nothing that no
	// search returned.
	if got := Score(Ranks{}) * (Boosts{Turn: 0.5}).of(Candidate{Recent: 1}); got != 0 {
		t.Errorf("a chunk that no search returned scores %v at the head, want 0", got)
	}
}

func TestASearchThatDidNotRunGivesUpItsWeight(t *testing.T) {
	top := ran(1)

	// A chunk at the top of every search that ran scores one, whichever
	// searches those were.
	all := Score(Ranks{Depth: 20, Text: top, Meaning: top})
	noVector := Score(Ranks{Depth: 20, Text: top})
	if !about(all, 1) || !about(noVector, 1) {
		t.Errorf("top of everything = %v, and top of everything that ran = %v, want 1 and 1",
			all, noVector)
	}
}

func TestTheThreeAnswersOfASearchAreWorthDifferentAmounts(t *testing.T) {
	top := ran(1)
	// The search over meaning did not run at all; it ran and could not reach
	// this chunk, which holds no embedding; it ran, reached it, and left it
	// out. The first two are no evidence against the chunk and the last one
	// is.
	didNotRun := Score(Ranks{Depth: 20, Text: top})
	couldNotReach := Score(Ranks{Depth: 20, Text: top, Meaning: Rank{Ran: true, Absent: 0.5}})
	leftOut := Score(Ranks{Depth: 20, Text: top, Meaning: Rank{Ran: true}})

	if !(didNotRun > couldNotReach && couldNotReach > leftOut) {
		t.Errorf("a search that did not run scores %v, one that could not reach the chunk %v,"+
			" and one that left it out %v, want them in that order",
			didNotRun, couldNotReach, leftOut)
	}
	// The estimate stands in for the whole of what the search would have said,
	// so a chunk it could not reach is neither marked down nor passed over.
	if !about(couldNotReach, 0.75) {
		t.Errorf("a chunk the search could not reach scores %v, want the estimate at half"+
			" the weight of the search", couldNotReach)
	}
}

func TestAChunkThatNoSearchReturnedScoresNothing(t *testing.T) {
	if got := Score(Ranks{Depth: 20, Text: ran(0)}); got != 0 {
		t.Errorf("a chunk that the search did not return scores %v, want 0", got)
	}
	first, second := Score(Ranks{Depth: 20, Text: ran(1)}),
		Score(Ranks{Depth: 20, Text: ran(2)})
	if first <= second {
		t.Errorf("the first place scores %v and the second %v, want the first higher", first, second)
	}
}
