package mnemonic

import (
	"cmp"
	"slices"

	"github.com/partite-ai/mnemonic/internal/recall"
	"github.com/partite-ai/mnemonic/store"
)

// candidates turns what the arms found into what the packing weighs, in the
// same order. It reads the rank attributes of each hit and no row: the events
// of an observation add to what it costs, and the facts they state are the
// facts it covers.
func candidates(hits []recall.Hit, timelines map[store.ObservationID][]store.TimelineEntry, recent map[store.ChunkID]int) []recall.Candidate {
	cands := make([]recall.Candidate, len(hits))
	for i, hit := range hits {
		c := recall.Candidate{
			Ranks:  hit.Ranks,
			Score:  hit.Score,
			Recent: turnBack(recent, hit.Ref),
			Said:   hit.Attributes.Said,
			Origin: hit.Attributes.Origin,
			Tokens: hit.Attributes.Tokens,
		}
		switch hit.Ref.Type {
		case store.RecordFact:
			c.Fact = store.FactID(hit.Ref.ID)
		case store.RecordObservation:
			for _, entry := range timelines[store.ObservationID(hit.Ref.ID)] {
				c.Tokens += entry.Tokens
				c.Covers = append(c.Covers, entry.Fact)
			}
		}
		cands[i] = c
	}
	return cands
}

// scored puts what the packing decided back on the records it decided about.
// A record whose row the read did not return is left out.
func scored(weighed []recall.Weighed, hits []recall.Hit, cands []recall.Candidate, rows map[store.RecordRef]Memory) []Scored[Memory] {
	if len(weighed) == 0 {
		return nil
	}
	out := make([]Scored[Memory], 0, len(weighed))
	for _, w := range weighed {
		m, ok := rows[hits[w.At].Ref]
		if !ok {
			continue
		}
		m.Tokens = w.Tokens
		out = append(out, Scored[Memory]{
			Record: m, Score: w.Score, Tokens: w.Tokens,
			Ranks: ranksOf(cands[w.At].Ranks, cands[w.At].Recent),
			Scores: Scores{
				Text:    hits[w.At].TextScore,
				Meaning: hits[w.At].MeaningScore,
			},
		})
	}
	return out
}

// ranksOf returns where the searches put a record, and how far back from the
// head of its conversation it sits.
func ranksOf(r recall.Ranks, recent int) Ranks {
	return Ranks{Text: r.Text.At, Meaning: r.Meaning.At, Recent: recent}
}

// sortRecords puts the records in the order the caller asked for. The budget
// was filled by score, so this changes which record is read first and never
// which records come back.
func sortRecords(rs []Scored[Memory], by Sort) {
	switch by {
	case SortSequence:
		slices.SortStableFunc(rs, func(a, b Scored[Memory]) int {
			return cmp.Or(
				cmp.Compare(a.Record.Sequence, b.Record.Sequence),
				cmp.Compare(a.Record.Index, b.Record.Index))
		})
	case SortDate:
		slices.SortStableFunc(rs, func(a, b Scored[Memory]) int {
			return a.Record.At.Compare(b.Record.At)
		})
	}
}

// memories turns the rows a store returned into memories, by reference.
func memories(set store.RecordSet) map[store.RecordRef]Memory {
	out := make(map[store.RecordRef]Memory,
		len(set.Chunks)+len(set.Facts)+len(set.Observations))
	for _, c := range set.Chunks {
		ref := store.RecordRef{Type: store.RecordChunk, ID: int64(c.ID)}
		out[ref] = Memory{
			Ref: refOf(ref), Text: c.Text, At: c.Time, Tokens: c.Tokens,
			Tags: tagsOf(c.Tags), Document: DocumentID(c.Document),
			Index: c.Index, Sequence: c.Sequence, Speaker: speakerOf(c.Speaker),
		}
	}
	for _, f := range set.Facts {
		ref := store.RecordRef{Type: store.RecordFact, ID: int64(f.ID)}
		out[ref] = Memory{
			Ref: refOf(ref), Text: f.Text, At: f.ObservedAt, Period: rangeOf(f.Period),
			Class: Class(f.Class), Origin: Origin(f.Origin), Tags: tagsOf(f.Tags),
			Chunk: ChunkID(f.Chunk), Tokens: f.Tokens,
		}
	}
	for _, o := range set.Observations {
		ref := store.RecordRef{Type: store.RecordObservation, ID: int64(o.ID)}
		// An observation carries the day the newest content under it was said,
		// which is the day a fact of that content carries. The day
		// consolidation wrote the text says how old the writing is and nothing
		// about how old what it states is, so a recency that read it would put
		// every observation ahead of every fact.
		at := o.SaidAt
		if at.IsZero() {
			at = o.UpdatedAt
		}
		out[ref] = Memory{
			Ref: refOf(ref), Topic: o.Topic, Text: o.Text, At: at, Period: rangeOf(o.Period),
			Class: Class(o.Class), Tags: tagsOf([]store.Tag{o.ScopeTag}),
			Facts: idsOf[FactID](o.Facts), Tokens: o.Tokens,
		}
	}
	return out
}

// withTimelines puts the events of each observation on its memory, and adds
// what they cost to what the memory costs.
//
// A caller that asked for the events pays for them out of the same budget as
// the text: the events are part of what the observation says, and a budget that
// counted the text alone would return more observations than it can hold.
func withTimelines(rows map[store.RecordRef]Memory, timelines map[store.ObservationID][]store.TimelineEntry) map[store.RecordRef]Memory {
	for id, entries := range timelines {
		ref := store.RecordRef{Type: store.RecordObservation, ID: int64(id)}
		m, ok := rows[ref]
		if !ok {
			continue
		}
		m.Timeline = sliceOf(entries, timelineEntryOf)
		for _, e := range entries {
			m.Tokens += e.Tokens
		}
		rows[ref] = m
	}
	return rows
}

// tagsOf turns the tags of a store record into the ones an application reads.
func tagsOf(in []store.Tag) []Tag {
	if len(in) == 0 {
		return nil
	}
	out := make([]Tag, len(in))
	for i, t := range in {
		out[i] = Tag{Key: t.Key, Value: t.Value}
	}
	return out
}

// speakerOf turns the speaker a store holds into what a caller reads.
func speakerOf(s *store.Speaker) *Speaker {
	if s == nil {
		return nil
	}
	return &Speaker{Name: s.Name, Role: SpeakerRole(s.Role)}
}
