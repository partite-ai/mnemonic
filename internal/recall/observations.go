package recall

import (
	"context"

	"github.com/partite-ai/mnemonic/store"
	"github.com/partite-ai/mnemonic/trace"
)

// ObservationSearch returns the search for the observations of one scope tag
// and class that a text matches. The vector is the one the store holds of the
// text, and an empty one matches the text over words alone.
//
// It is what consolidation reads to decide which observations a fact is put in
// front of, and it differs from a search an application makes in two ways. The
// arms are taken in turn rather than merged by rank: the observation it looks
// for is the one that is nearly the same as the text, and a record like that
// stands at the top of one arm and is absent from the others. And an
// observation under a single fact is returned like any other, because an
// observation opens under one fact and a call that could not read it would open
// a second observation for the same topic.
//
// An observation has one class, so a match in the other class does not count.
func ObservationSearch(words string, vector store.Embedding, tag store.Tag, class store.Class) Query {
	return Query{
		Words:  words,
		Vector: vector,
		Filter: store.RecallFilter{
			Types: []store.RecordType{store.RecordObservation},
			Tags:  []store.TagMatch{store.MatchTag(tag.Key, tag.Value)},
			Class: class,
		},
		Interleave: true,
	}
}

// Observations returns the observations that a search of [ObservationSearch]
// found, in the order the arms put them in, as many as a budget of tokens holds.
//
// It packs the budget from the rank attributes of the hits and reads nothing,
// so a caller reads the rows of only the observations it returns.
func (e *Engine) Observations(ctx context.Context, found Search, budget int) []store.ObservationID {
	cands := make([]Candidate, len(found.Hits))
	for i, hit := range found.Hits {
		cands[i] = Candidate{
			Ranks:  hit.Ranks,
			Score:  hit.Score,
			Said:   hit.Attributes.Said,
			Tokens: hit.Attributes.Tokens,
		}
	}
	kept, _, _ := e.Pack(ctx, cands, budget, DefaultBoosts(), false)
	out := make([]store.ObservationID, 0, len(kept))
	for _, k := range kept {
		out = append(out, store.ObservationID(found.Hits[k.At].Ref.ID))
	}
	trace.Add(ctx, "observations", len(out))
	return out
}
