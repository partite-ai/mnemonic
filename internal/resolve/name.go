// Package resolve holds entity resolution: the measures over names, the score,
// and the decision.
//
// It runs in the core for every store. A store finds candidates in the way its
// database does best and returns no score, so two stores that rank candidates
// differently still resolve a name onto the same entity.
package resolve

import (
	"strings"
	"unicode"
)

// sentinel pads each word of a name, so that a name of one or two characters
// still has trigrams and is found in the same way as any other.
const sentinel = '_'

// Normalize returns the display form of a name: runs of whitespace collapse
// and the ends are stripped. Case is left alone, because the name is shown.
func Normalize(name string) string {
	return strings.Join(strings.Fields(name), " ")
}

// Key returns the form that every comparison uses.
func Key(name string) string {
	return strings.ToLower(Normalize(name))
}

// Words splits a name on the characters that are not alphanumeric.
func Words(name string) []string {
	return strings.FieldsFunc(strings.ToLower(name), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// Padded returns the form that a trigram index holds: each word of the name
// with two leading and one trailing sentinel. The three-character windows of
// this form are the trigram set of the name.
func Padded(name string) string {
	words := Words(name)
	out := make([]string, len(words))
	for i, w := range words {
		out[i] = string(sentinel) + string(sentinel) + w + string(sentinel)
	}
	return strings.Join(out, " ")
}

// Trigrams returns the trigram set of a name. The name "cat" gives four:
// "__c", "_ca", "cat" and "at_".
func Trigrams(name string) map[string]bool {
	out := make(map[string]bool)
	for _, w := range Words(name) {
		padded := []rune(string(sentinel) + string(sentinel) + w + string(sentinel))
		for i := 0; i+3 <= len(padded); i++ {
			out[string(padded[i:i+3])] = true
		}
	}
	return out
}

// TrigramSimilarity is the size of the intersection of two trigram sets
// divided by the size of their union.
func TrigramSimilarity(a, b map[string]bool) float64 {
	if len(a) == 0 && len(b) == 0 {
		return 1
	}
	shared := 0
	for t := range a {
		if b[t] {
			shared++
		}
	}
	union := len(a) + len(b) - shared
	if union == 0 {
		return 0
	}
	return float64(shared) / float64(union)
}

// NameSimilarity is the Ratcliff/Obershelp ratio: twice the number of
// characters in the matched blocks, divided by the total length of the two
// names. Names are short, so it runs over the whole of each one.
func NameSimilarity(a, b string) float64 {
	x, y := []rune(strings.ToLower(a)), []rune(strings.ToLower(b))
	if len(x) == 0 && len(y) == 0 {
		return 1
	}
	total := len(x) + len(y)
	if total == 0 {
		return 0
	}
	return 2 * float64(matched(x, y)) / float64(total)
}

// matched counts the characters of the matching blocks of two strings. It
// takes the longest common block, then recurses on what is left of each side
// of it.
func matched(a, b []rune) int {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	atStart, bStart, size := longestCommon(a, b)
	if size == 0 {
		return 0
	}
	return size +
		matched(a[:atStart], b[:bStart]) +
		matched(a[atStart+size:], b[bStart+size:])
}

// longestCommon returns where the longest common block starts in each string,
// and how long it is.
func longestCommon(a, b []rune) (int, int, int) {
	// row holds, for each position of b, the length of the common run that
	// ends there. It is rebuilt for each character of a.
	row := make([]int, len(b)+1)
	bestA, bestB, best := 0, 0, 0
	for i := range a {
		next := make([]int, len(b)+1)
		for j := range b {
			if a[i] != b[j] {
				continue
			}
			next[j+1] = row[j] + 1
			if next[j+1] > best {
				best = next[j+1]
				bestA, bestB = i+1-best, j+1-best
			}
		}
		row = next
	}
	return bestA, bestB, best
}
