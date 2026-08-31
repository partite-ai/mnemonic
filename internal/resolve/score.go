package resolve

import (
	"math"
	"time"
)

// The constants of resolution. `entities.md` gives each one.
const (
	// ProbeFloor and CandidateCap bound what a store returns. Both are loose:
	// the database finds a wide set, and the gates below decide.
	ProbeFloor   = 0.15
	CandidateCap = 200

	// TrigramGate drops a candidate whose trigram similarity is below it. The
	// two string measures disagree most on short names, where name similarity
	// alone misfires.
	TrigramGate = 0.3

	// WordPairFloor is the name similarity at which two words pair.
	WordPairFloor = 0.6

	// The weights of the three terms of the score.
	NameWeight         = 0.5
	CoOccurrenceWeight = 0.3
	RecencyWeight      = 0.2

	// RecencyWindow is how near the last sighting of a candidate must be to
	// count. Outside it the term contributes nothing.
	RecencyWindow = 7 * 24 * time.Hour

	// MergeThreshold is the score at which a name resolves onto a candidate.
	// At or above it the name takes that entity, and below it the name becomes
	// a new one.
	MergeThreshold = 0.6

	// TogetherThreshold is the trigram similarity at which two names of one
	// call that found no candidate become one entity. It is lower than
	// MergeThreshold, because a name that does not exist yet has no
	// co-occurrence and no recency to weigh.
	TogetherThreshold = 0.5
)

// A Candidate is one entity that a name might resolve onto.
type Candidate struct {
	// ID names the entity in its store.
	ID int64

	// Name is the form the entity holds, and Trigrams is its trigram set.
	Name     string
	Trigrams map[string]bool

	// LastSeen is when a fact last named this entity.
	LastSeen time.Time

	// Beside holds, for each entity that this candidate has appeared beside,
	// how many entities that one has appeared beside. Resolution weighs a name
	// by one over the square root of that count.
	Beside map[int64]int64
}

// A Mention is one name of one fact, with the other names of that fact.
type Mention struct {
	// Name is the name to resolve.
	Name string

	// Beside are the entities of the other names of the same fact. A name that
	// has not resolved yet is absent.
	Beside []int64

	// At is the time of the fact.
	At time.Time
}

// WordGate reports whether every word of each name pairs with a word of the
// other. Two words pair when they are equal, when one is a prefix of the
// other, or when their name similarity reaches [WordPairFloor].
//
// It exists because similarity over a whole name lets one long shared word
// drown out a short word that differs: "John Smith" and "Jane Smith" share
// "Smith", and "john" against "jane" is 0.50.
func WordGate(a, b string) bool {
	x, y := Words(a), Words(b)
	if len(x) == 0 || len(y) == 0 {
		return false
	}
	return everyWordPairs(x, y) && everyWordPairs(y, x)
}

func everyWordPairs(from, to []string) bool {
	for _, w := range from {
		paired := false
		for _, other := range to {
			if pairs(w, other) {
				paired = true
				break
			}
		}
		if !paired {
			return false
		}
	}
	return true
}

// pairs reports whether two words pair. The prefix rule admits an
// abbreviation, so "corp" pairs with "corporation".
func pairs(a, b string) bool {
	if a == b {
		return true
	}
	if len(a) > len(b) {
		a, b = b, a
	}
	if len(a) > 0 && len(b) > len(a) && b[:len(a)] == a {
		return true
	}
	return NameSimilarity(a, b) >= WordPairFloor
}

// Score returns how well a candidate answers a mention, from zero to one. It
// returns zero for a candidate that a gate drops.
//
// A name whose trigram set equals the candidate's scores at the top and the
// rest does not run. Identical trigram sets mean the same words with different
// case, punctuation or decoration, such as "GPT-4" and "GPT 4".
func Score(m Mention, want map[string]bool, c Candidate) float64 {
	ok, same := admits(want, m.Name, c)
	if same {
		return 1
	}
	if !ok {
		return 0
	}
	return NameWeight*NameSimilarity(m.Name, c.Name) +
		CoOccurrenceWeight*coOccurrence(m, c) +
		RecencyWeight*recency(m.At, c.LastSeen)
}

// Admissible returns the candidates that the gates admit, which are the ones
// that can win.
//
// The gates read the two names and nothing else, and the co-occurrence term of
// the score reads the database. A caller therefore loads the counts of these
// candidates and not of the whole probe.
func Admissible(name string, candidates []Candidate) []Candidate {
	want := Trigrams(name)
	out := make([]Candidate, 0, len(candidates))
	for _, c := range candidates {
		if ok, _ := admits(want, name, c); ok {
			out = append(out, c)
		}
	}
	return out
}

// admits runs the two gates. It returns whether the candidate stands, and
// whether its trigram set equals the name's, which scores at the top.
func admits(want map[string]bool, name string, c Candidate) (ok, same bool) {
	similarity := TrigramSimilarity(want, c.Trigrams)
	if similarity == 1 {
		return true, true
	}
	return similarity >= TrigramGate && WordGate(name, c.Name), false
}

// Together reports whether two names of one call that found no candidate are
// one entity.
//
// Their trigram similarity must reach [TogetherThreshold], and the word gate
// must pass, as it must for a name and a candidate. Without the word gate one
// long shared word carries two names over the threshold: "John Smithson" and
// "Jane Smithson" are 0.56 by trigram similarity, and the same two names in
// two calls would stay two entities. Identical trigram sets are one entity, as
// they score at the top against a candidate.
func Together(a, b string) bool {
	similarity := TrigramSimilarity(Trigrams(a), Trigrams(b))
	if similarity == 1 {
		return true
	}
	return similarity >= TogetherThreshold && WordGate(a, b)
}

// coOccurrence is how far the other names of this fact overlap the names
// already seen beside the candidate.
//
// Each name counts by how selective it is: one over the square root of the
// count of distinct entities it has appeared beside. A name seen beside one
// other keeps its whole vote, and a name seen beside a hundred is worth 0.1.
//
// Only the sum on top is weighted. The count below is the plain number of
// names beside the mention, because dividing by the weights as well would
// remove the damping again wherever a hub name is the only name there.
func coOccurrence(m Mention, c Candidate) float64 {
	if len(m.Beside) == 0 {
		return 0
	}
	var sum float64
	for _, other := range m.Beside {
		degree, seen := c.Beside[other]
		if !seen {
			continue
		}
		if degree < 1 {
			degree = 1
		}
		sum += 1 / math.Sqrt(float64(degree))
	}
	return sum / float64(len(m.Beside))
}

// recency is how close the time of the fact is to the last time the candidate
// was seen. It applies inside [RecencyWindow] and contributes nothing outside
// it.
func recency(at, lastSeen time.Time) float64 {
	if at.IsZero() || lastSeen.IsZero() {
		return 0
	}
	apart := at.Sub(lastSeen)
	if apart < 0 {
		apart = -apart
	}
	if apart >= RecencyWindow {
		return 0
	}
	return 1 - float64(apart)/float64(RecencyWindow)
}

// Best returns the candidate that answers a mention best, and its score. It
// returns no candidate when none reaches [MergeThreshold].
//
// The comparison rounds first and it is inclusive. The weights are decimal
// fractions that binary floating point cannot hold exactly, so a score of
// exactly the threshold would otherwise fall on either side by the order the
// terms were added in.
func Best(m Mention, candidates []Candidate) (Candidate, float64, bool) {
	want := Trigrams(m.Name)
	var best Candidate
	var top float64
	for _, c := range candidates {
		if s := Score(m, want, c); s > top {
			best, top = c, s
		}
	}
	if math.Round(top*1e6)/1e6 >= MergeThreshold {
		return best, top, true
	}
	return Candidate{}, top, false
}
