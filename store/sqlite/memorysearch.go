package sqlite

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mnemonic/store"
	"github.com/partite-ai/mnemonic/store/sqlite/models"
)

// searchMemoryText returns the records that match the query text, best first:
// chunks, facts and observations in one order.
//
// The kinds share one index, so BM25 reads one set of statistics and the score
// of one kind compares with the score of another. A search over two indexes
// returns two orders, and putting one after the other would rank every record
// of the second kind below every record of the first.
//
// The partition, the kinds the recall asks for and the conversation of a chunk
// go in the MATCH, because each is a column of the index. The class, the tags
// and the time are conditions on the row.
func (c *conn) searchMemoryText(ctx context.Context, f store.RecallFilter, query string, entities []store.EntityID, limit int) ([]store.RecordRef, error) {
	kinds := memoryKinds(f)
	if len(kinds) == 0 {
		return nil, nil
	}
	pid, err := c.partitionID(ctx)
	if err != nil || pid == 0 {
		return nil, err
	}
	asked, err := c.queryWords(query)
	if err != nil {
		return nil, err
	}
	kept, err := c.selective(ctx, asked)
	if err != nil {
		return nil, err
	}
	// The entities go in the same match as the words, so one score holds
	// both. A record that links to one of them and holds none of the words is
	// returned, low: the entities column carries a tenth of the weight of the
	// body. A query that holds no word the index holds still matches the
	// records that link to one of the entities.
	var held string
	if words := matchAny(kept); words != "" {
		held = "body:(" + words + ")"
	}
	if len(entities) > 0 {
		ids := make([]int64, len(entities))
		for i, id := range entities {
			ids[i] = int64(id)
		}
		if held == "" {
			held = entityMatch(ids)
		} else {
			held = "(" + held + " OR " + entityMatch(ids) + ")"
		}
	}
	if held == "" {
		return nil, nil
	}
	match := "partition:" + partitionToken(pid) + " AND (" + held + ") AND " + kindMatch(kinds, f.Conversation)
	found, err := c.q.memorySearch.SearchMemoryText(ctx, match, pid,
		memoryFilter(f, "s"), int64(limit))
	if err != nil {
		return nil, fmt.Errorf("search the records that hold a claim: %w", err)
	}
	out := make([]store.RecordRef, 0, len(found))
	for _, hit := range found {
		out = append(out, store.RecordRef{Type: store.RecordType(hit.Kind), ID: hit.RecordID})
	}
	return out, nil
}

// memoryKinds returns the kinds of record the recall asks for, as the index
// holds them.
func memoryKinds(f store.RecallFilter) []string {
	var out []string
	for _, kind := range []store.RecordType{store.RecordChunk, store.RecordFact, store.RecordObservation} {
		if wants(f, kind) {
			out = append(out, string(kind))
		}
	}
	return out
}

// kindMatch returns the part of a MATCH that narrows to the kinds given. A
// conversation narrows the chunks and no other kind, so a recall of one
// conversation still reads every fact and observation.
func kindMatch(kinds []string, conversation store.ConversationID) string {
	if conversation == "" {
		return "kind:(" + strings.Join(kinds, " OR ") + ")"
	}
	var parts []string
	var claims []string
	for _, k := range kinds {
		if k == string(store.RecordChunk) {
			parts = append(parts, "(kind:chunk AND conversation:"+conversationToken(conversation)+")")
			continue
		}
		claims = append(claims, k)
	}
	if len(claims) > 0 {
		parts = append(parts, "kind:("+strings.Join(claims, " OR ")+")")
	}
	return "(" + strings.Join(parts, " OR ") + ")"
}

// writeMemoryText writes the tokens of one row of the index, in place of the
// ones it held. The index keeps no copy of the text, which is in the table of
// the record already.
func (c *conn) writeMemoryText(ctx context.Context, row int64, kind store.RecordType, pid int64, body, entities string) error {
	if err := c.q.memorySearch.WriteMemoryText(ctx, row, body, entities, string(kind),
		partitionToken(pid)); err != nil {
		return fmt.Errorf("index a %s: %w", kind, err)
	}
	return nil
}

// memorySearchFor turns the text of a search of a list into the match that the
// index reads over the body of a record. It reports false when the search holds
// no word that the index can match.
func (c *conn) memorySearchFor(ctx context.Context, text string) (optional.Optional[string], bool, error) {
	search, ok, err := c.searchFor(ctx, text)
	if err != nil || !ok || !search.HasValue() {
		return search, ok, err
	}
	return optional.Of("body:(" + search.Value() + ")"), true, nil
}

// A candidate is one record that a search of an arm found, with the number that
// search put it in order by.
// entityTokens writes one token for each entity, which is what the entities
// column of the index holds. An entity that several facts of an observation
// name is written one time for each of them: an observation whose facts return
// to one subject is more about it than one that names it once.
func entityTokens(ids []store.EntityID) string {
	if len(ids) == 0 {
		return ""
	}
	var b strings.Builder
	for i, id := range ids {
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteByte('e')
		b.WriteString(strconv.FormatInt(int64(id), 10))
	}
	return b.String()
}

type candidate struct {
	ref   store.RecordRef
	score float64

	// entities are the entities the record links to, where the search read
	// them: for a seed of a search by meaning.
	entities []store.EntityID
}

// candidates names the records that one search found, with their scores.
func candidates(kind store.RecordType, rows []*models.ScoredID) []candidate {
	out := make([]candidate, len(rows))
	for i, r := range rows {
		out[i] = candidate{
			ref:   store.RecordRef{Type: kind, ID: r.RecordID},
			score: r.Score,
		}
	}
	return out
}

// merged puts what two searches of one arm found into one order, and cuts it to
// the depth the arm was asked for.
//
// The two searches measure one thing, so their numbers compare. Putting one
// list after the other would rank every record of the second below every record
// of the first, whatever either of them scored.
//
// rising states which way to read the number: a score, where the highest wins,
// or a distance, where the nearest wins.
func merged(rising bool, limit int, sets ...[]candidate) []store.RecordRef {
	all := ranked(rising, limit, sets...)
	out := make([]store.RecordRef, len(all))
	for i, c := range all {
		out[i] = c.ref
	}
	return out
}

// ranked is merged, and returns the candidates rather than their references.
func ranked(rising bool, limit int, sets ...[]candidate) []candidate {
	var all []candidate
	for _, set := range sets {
		all = append(all, set...)
	}
	slices.SortStableFunc(all, func(a, b candidate) int {
		if rising {
			return cmp.Compare(b.score, a.score)
		}
		return cmp.Compare(a.score, b.score)
	})
	if limit > 0 && len(all) > limit {
		all = all[:limit]
	}
	return all
}

// memoryFilter states what a search over the merged index must hold, as modelg
// writes it into a query. The table is the alias the query gives the index.
//
// The state reaches the rows of facts and no other row, because an observation
// holds no state.
func memoryFilter(f store.RecallFilter, table string) models.MemoryFilter {
	out := models.MemoryFilter{
		Table:      table,
		Class:      string(f.Class),
		FactState:  string(store.FactActive),
		MinFacts:   f.MinFacts,
		TimeWindow: timeWindow(f.TimeWindow),
		ScopeTags:  modelTags(f.ScopeTags),
	}
	for _, t := range f.Tags {
		out.Tags = append(out.Tags, models.Tag{Key: t.Key, Value: t.Value})
	}
	return out
}
