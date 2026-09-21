package postgres

import (
	"github.com/partite-ai/mnemonic/store"
	"github.com/partite-ai/mnemonic/store/postgres/models"
)

// timeWindow turns the stretch of time a recall names into the one a query
// reads.
func timeWindow(w store.TimeWindow) models.TimeWindow {
	return models.TimeWindow{From: stampOf(w.From), Before: stampOf(w.Before)}
}

// chunkFilter states what a search of chunks must hold, as modelg writes it
// into a query. A chunk holds neither a time nor a tag of its own, so the query
// joins the document it came from and this reads both from that document.
func chunkFilter(f store.RecallFilter) models.ChunkFilter {
	return models.ChunkFilter{
		Table: "d", TimeWindow: timeWindow(f.TimeWindow), Tags: modelMatches(f.Tags),
	}
}

// modelMatches returns the tag matches of a recall as a filter holds them.
func modelMatches(matches []store.TagMatch) []models.TagMatch {
	if len(matches) == 0 {
		return nil
	}
	out := make([]models.TagMatch, len(matches))
	for i, m := range matches {
		out[i] = models.TagMatch{Key: m.Key, Values: m.Values}
	}
	return out
}
