package sqlite

import (
	"strconv"
	"strings"

	"github.com/partite-ai/mnemonic/store"
	"github.com/partite-ai/mnemonic/store/sqlite/models"
)

// entityMatch writes the query that reads the entities column: any one of the
// entities given.
//
// The disjunction is written inside the column filter. A filter binds to the
// phrase that follows it and no further, so a list written beside it would
// read the entities column for the first identity and every column for the
// rest, and a record whose text holds "e7" would match the identity 7.
func entityMatch(ids []int64) string {
	var b strings.Builder
	b.WriteString("{entities}:(")
	for i, id := range ids {
		if i > 0 {
			b.WriteString(" OR ")
		}
		b.WriteByte('e')
		b.WriteString(strconv.FormatInt(id, 10))
	}
	b.WriteByte(')')
	return b.String()
}

// timeWindow turns the stretch of time a recall names into the one a query
// reads.
func timeWindow(w store.TimeWindow) models.TimeWindow {
	return models.TimeWindow{From: stampOf(w.From), Before: stampOf(w.Before)}
}

// chunkFilter states what a search of chunks must hold, as modelg writes it
// into a query. A chunk holds neither a time nor a tag of its own, so the query
// joins the document it came from and this reads both from that document.
func chunkFilter(f store.RecallFilter) models.ChunkFilter {
	out := models.ChunkFilter{Table: "d", TimeWindow: timeWindow(f.TimeWindow)}
	for _, t := range f.Tags {
		out.Tags = append(out.Tags, models.FactTag{Key: t.Key, Value: t.Value})
	}
	return out
}

// modelTags returns tags as a filter holds them.
func modelTags(tags []store.Tag) []models.Tag {
	if len(tags) == 0 {
		return nil
	}
	out := make([]models.Tag, len(tags))
	for i, t := range tags {
		out[i] = models.Tag{Key: t.Key, Value: t.Value}
	}
	return out
}
