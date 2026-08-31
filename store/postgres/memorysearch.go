package postgres

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mnemonic/store"
	"github.com/partite-ai/mnemonic/store/postgres/models"
)

// searchMemoryText returns the records that match the query text, best first:
// chunks, facts and observations in one order.
//
// The kinds share one index, so one score orders them all and the score of one
// kind compares with the score of another. A search over two indexes returns
// two orders, and putting one after the other would rank every record of the
// second kind below every record of the first.
//
// The partition, the kinds the recall asks for and the conversation of a chunk
// are columns of the index. The class, the tags and the time are conditions on
// the row.
func (c *conn) searchMemoryText(ctx context.Context, f store.RecallFilter, query string, entities []store.EntityID, limit int) ([]store.RecordRef, error) {
	kinds := memoryKinds(f)
	if len(kinds) == 0 {
		return nil, nil
	}
	pid, err := c.partitionID(ctx)
	if err != nil || pid == 0 {
		return nil, err
	}
	kept, err := c.selective(ctx, query)
	if err != nil {
		return nil, err
	}
	conversation := optional.Nil[string]()
	if f.Conversation != "" {
		conversation = optional.Of(string(f.Conversation))
	}

	var found []*models.MemoryHit
	if c.textSearchMethod == PgTextSearch {
		found, err = c.searchMemoryExtension(ctx, f, kept, entities, pid, kinds, conversation, limit)
	} else {
		// The entities go in the same query as the words, so one score holds
		// both. A record that links to one of them and holds none of the words
		// is returned, low: the entity tokens carry a tenth of the weight of
		// the text. A query that holds no word the index holds still matches
		// the records that link to one of the entities.
		parts := make([]string, 0, 2)
		if words := matchAny(kept, weightBody); words != "" {
			parts = append(parts, words)
		}
		if len(entities) > 0 {
			parts = append(parts, entityMatch(entities))
		}
		if len(parts) == 0 {
			return nil, nil
		}
		found, err = c.q.memorySearch.SearchMemoryText(ctx, strings.Join(parts, " | "), pid,
			inStrings(kinds), conversation, memoryFilter(f, "s"), int64(limit))
	}
	if err != nil {
		return nil, fmt.Errorf("search the records that hold a claim: %w", err)
	}
	out := make([]store.RecordRef, 0, len(found))
	for _, hit := range found {
		out = append(out, store.RecordRef{Type: store.RecordType(hit.Kind), ID: hit.RecordID})
	}
	return out, nil
}

// The weights of the one index over the records a recall searches by their
// words. A record holds its text at weightBody and one token for each entity it
// links to at weightEntity, and a search asks for a term at one of them: a
// query for the entity 7 asks for e7 at weightEntity, so a record whose text
// holds the word "e7" is no match for it.
const (
	weightBody   = "A"
	weightEntity = "B"
)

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

// writeMemoryText writes the terms of one row of the index, in place of the
// ones it held. The index keeps no copy of the text, which is in the table of
// the record already.
func (c *conn) writeMemoryText(ctx context.Context, row int64, kind store.RecordType, body, entities string) error {
	if err := c.q.memorySearch.WriteMemoryText(ctx, row, body, entities); err != nil {
		return fmt.Errorf("index a %s: %w", kind, err)
	}
	return nil
}

// memorySearchFor turns the text of a search of a list into the condition that
// a record of the search index matches it. It reports false where the search
// holds no word that the index can match, which is a search that matches
// nothing rather than a search that matches all.
//
// It reads the words of a record and not the entities it links to, whichever
// way the store searches: a list is asked about what a record says.
func (c *conn) memorySearchFor(ctx context.Context, text string) (models.MemoryMatch, bool, error) {
	match := models.MemoryMatch{Table: "ms", UsePgTextSearch: c.textSearchMethod == PgTextSearch}
	if text == "" {
		return match, true, nil
	}
	words, err := c.queryWords(ctx, text)
	if err != nil {
		return match, false, err
	}
	if len(words) == 0 {
		return match, false, nil
	}
	if c.textSearchMethod == PgTextSearch {
		match.Query = optional.Of(strings.Join(words, " "))
	} else {
		match.Query = optional.Of(matchAny(words, weightBody))
	}
	return match, true, nil
}

// searchFor turns the text of a search into the query that an index of whole
// records reads, which holds its terms at no weight.
func (c *conn) searchFor(ctx context.Context, text string) (optional.Optional[string], bool, error) {
	return c.searchQuery(ctx, text, "")
}

// searchQuery turns the text of a search into a query over the terms of an
// index, asking for each term at one weight. It reports false where the search
// holds no word the index can match, which is a search that matches nothing
// rather than a search that matches all.
func (c *conn) searchQuery(ctx context.Context, text, weight string) (optional.Optional[string], bool, error) {
	if text == "" {
		return optional.Nil[string](), true, nil
	}
	words, err := c.queryWords(ctx, text)
	if err != nil {
		return optional.Nil[string](), false, err
	}
	if len(words) == 0 {
		return optional.Nil[string](), false, nil
	}
	return optional.Of(matchAny(words, weight)), true, nil
}

// matchAny returns the query that matches a record holding any of the terms, at
// the weight given. An empty weight matches a term at any weight.
func matchAny(terms []string, weight string) string {
	if len(terms) == 0 {
		return ""
	}
	held := make([]string, len(terms))
	for i, t := range terms {
		held[i] = lexeme(t, weight)
	}
	return strings.Join(held, " | ")
}

// entityMatch returns the query that matches a record linking to any of the
// entities given. The tokens are asked for at the weight that holds them, so a
// record whose text holds the word "e7" is no match for the entity 7.
func entityMatch(ids []store.EntityID) string {
	held := make([]string, len(ids))
	for i, id := range ids {
		held[i] = lexeme(entityToken(id), weightEntity)
	}
	return strings.Join(held, " | ")
}

// searchMemoryExtension returns the records that match the query, best first, as two
// searches whose scores are added.
//
// One search reads the index over what a record says, the other the index over
// what it links to, and each returns its own best. A record that either
// returned is kept, so a record that holds no word of the query enters where it
// links to an entity the search by meaning put first. The links of a record are
// worth a fraction of its words, which is what linkWeight holds.
func (c *conn) searchMemoryExtension(ctx context.Context, f store.RecallFilter, words []string,
	entities []store.EntityID, pid int64, kinds []string,
	conversation optional.Optional[string], limit int,
) ([]*models.MemoryHit, error) {
	body, links := strings.Join(words, " "), entityTokens(entities)
	if body == "" && links == "" {
		return nil, nil
	}
	// A query of no terms matches no record, so a search that asks about one of
	// the two alone still reads the other index and takes nothing from it.
	return c.q.memorySearch.SearchMemoryBM25(ctx, body, string(bodyTextIndex), pid, inStrings(kinds),
		conversation, memoryFilter(f, "s"), int64(limit), links, string(linksTextIndex), c.linkWeight)
}

// entityToken is the token that the index holds for one entity.
func entityToken(id store.EntityID) string {
	return "e" + strconv.FormatInt(int64(id), 10)
}

// entityTokens writes one token for each entity, which is what the index holds
// for a record at the weight of an entity. An entity that several facts of an
// observation name is written one time for each of them: an observation whose
// facts return to one subject is more about it than one that names it once.
func entityTokens(ids []store.EntityID) string {
	if len(ids) == 0 {
		return ""
	}
	held := make([]string, len(ids))
	for i, id := range ids {
		held[i] = entityToken(id)
	}
	return strings.Join(held, " ")
}

// lexeme writes one term of a query: quoted, so that punctuation the term holds
// is never read as syntax, and labelled with the weight it is asked for.
func lexeme(term, weight string) string {
	held := strings.ReplaceAll(term, `\`, `\\`)
	held = strings.ReplaceAll(held, "'", "''")
	if weight == "" {
		return "'" + held + "'"
	}
	return "'" + held + "':" + weight
}

// queryWords returns the terms of a query, in the form the indexes hold them,
// each one time and in the order the query was written.
//
// The database splits the text, with the configuration that wrote the indexes,
// so a term it gives is a term an index holds. A table of the same rules
// written here would be a copy of what PostgreSQL does, correct until that
// configuration changes.
// searchConfig is the text search configuration that the index a search reads
// was written with. A store searching with pg_textsearch reads the one that
// drops the English stopwords, so the terms of a query are the terms that
// index holds.
func (c *conn) searchConfig() string {
	if c.textSearchMethod == PgTextSearch {
		return englishTextConfig
	}
	return textConfig
}

func (c *conn) queryWords(ctx context.Context, query string) ([]string, error) {
	if query == "" {
		return nil, nil
	}
	terms, err := c.q.chunk.SelectQueryTerms(ctx, c.searchConfig(), query)
	if err != nil {
		return nil, fmt.Errorf("split a query into terms: %w", err)
	}
	return terms, nil
}

// A candidate is one record that a search of an arm found, with the number that
// search put it in order by.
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

// inStrings returns text values as the set that a query matches against.
func inStrings[T ~string](values []T) models.Names { return models.NamesOf(values) }
