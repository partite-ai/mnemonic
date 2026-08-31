package recall

// A Rank is where one record stood in one of the searches that a recall ran.
type Rank struct {
	// At is the place of the record in that search, counting from one. Zero
	// means the search did not return this record.
	At int

	// Ran is false when the search did not run at all. A search that did not
	// run takes no part in a score.
	Ran bool

	// Absent is what the search contributes for this record when it ran and
	// did not return it.
	//
	// It is zero for a record the search reached and put below everything it
	// returned. A search over vectors reaches only the records that hold an
	// embedding, so a chunk still waiting for its embedding work is one it
	// could not have ranked, and for that chunk Absent is an estimate of what
	// the search would have said.
	Absent float64
}

// Ranks is what every search of one recall said about one record.
type Ranks struct {
	// Text is the search over the words of the query, and Meaning the search
	// over what the query means.
	Text    Rank
	Meaning Rank

	// Depth is how many records the recall asked each search for. Both
	// searches are asked for the same number, and a place is read against it.
	Depth int
}

// weightText and weightMeaning are what each search is worth against the other.
// A search that did not run gives its weight to the one that did.
const (
	weightText    = 0.5
	weightMeaning = 0.5
)

// Spread is the K that one recall takes.
//
// Half the depth of the recall leaves the top of a full list worth about three
// times its bottom, whatever that depth. That ratio is the point: a place means
// something only against the number of records that were asked for, so holding
// the ratio steady is what lets a recall at a depth of twenty and a recall at a
// depth of two hundred weigh a place the same way.
//
// One K covers both searches, because a recall asks both of them for the same
// number. A search that comes back short returned what it had, and its last
// record scores as the place it holds and not as the bottom of a list.
func Spread(depth int) float64 { return max(float64(depth)/2, 1) }

// Score turns what the searches said about one record into one number. When a
// recall cannot keep every record, it keeps the ones that score highest.
//
// The rule is reciprocal rank fusion: each search contributes (K+1)/(K+At),
// which is one for a record at the top of that search, and the contributions
// are added under the weights above. Fusing positions rather than scores is
// what lets a text match and a distance between vectors be added at all,
// neither having a scale in common with the other.
//
// K comes from [Ranks.Depth], through [Spread]. The 60 that reciprocal rank
// fusion is usually written with suits lists of thousands, and against a recall
// that asked for twenty it leaves the top worth only a third more than the
// bottom.
//
// A record at the top of every search that ran scores one, and a record that no
// search returned scores zero, whichever searches those were. A score is worth
// comparing between two records of one recall, and not between two recalls.
//
// The boosts stay outside. A recall of a conversation lifts a record by how
// near the head it sits, and a recall across a partition lifts one by how
// recently its content was said and by who stated it. Each caller multiplies
// what this returns by what it knows.
func Score(s Ranks) float64 {
	// One K for the recall, and not one for each search. Both searches were
	// asked for the same number of records, so a place means the same thing in
	// either of them.
	k := Spread(s.Depth)
	sum, weight := 0.0, 0.0
	add := func(part float64, r Rank) {
		if !r.Ran {
			return
		}
		weight += part
		if r.At > 0 {
			// A record at the top of a search is worth the whole of that
			// search's weight.
			sum += part * (k + 1) / (k + float64(r.At))
			return
		}
		sum += part * r.Absent
	}
	add(weightText, s.Text)
	add(weightMeaning, s.Meaning)
	if weight == 0 {
		return 0
	}
	return sum / weight
}
