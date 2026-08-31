package sqlite

import (
	"context"
	"encoding/hex"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/partite-ai/mnemonic/store"
	"github.com/partite-ai/mnemonic/store/sqlite/models"
)

// recentChunks returns the chunks of the last turns of a conversation that a
// filter allows, without their text.
func (c *conn) recentChunks(ctx context.Context, id store.ConversationID, turns int, f store.RecallFilter) ([]store.ChunkCost, error) {
	if turns < 1 {
		// Every turn there is. SQLite reads a negative limit as no limit.
		turns = -1
	}
	pid, err := c.partitionID(ctx)
	if err != nil || pid == 0 {
		return nil, err
	}
	rows, err := c.q.sourceChunk.SelectRecentChunkCosts(ctx, pid, string(id), int64(turns), chunkFilter(f))
	if err != nil {
		return nil, fmt.Errorf("read the last turns of a conversation: %w", err)
	}
	return chunkCostRows(rows), nil
}

// rankAttributes returns what a recall ranks each record named by, in one
// statement over every kind.
func (c *conn) rankAttributes(ctx context.Context, refs []store.RecordRef, f store.EmbeddingFormat) ([]store.RankAttributes, error) {
	if len(refs) == 0 {
		return nil, nil
	}
	pid, err := c.partitionID(ctx)
	if err != nil || pid == 0 {
		return nil, err
	}
	pairs := make([][2]any, len(refs))
	for i, r := range refs {
		pairs[i] = [2]any{string(r.Type), r.ID}
	}
	held, err := jsonText(pairs)
	if err != nil {
		return nil, err
	}
	rows, err := c.q.memorySearch.SelectRankAttributes(ctx, held, f.Model, int64(f.Dimensions), pid)
	if err != nil {
		return nil, fmt.Errorf("read what a recall ranks records by: %w", err)
	}
	out := make([]store.RankAttributes, len(rows))
	for i, r := range rows {
		out[i] = store.RankAttributes{
			Ref:      store.RecordRef{Type: store.RecordType(r.SubjectType), ID: r.SubjectID},
			Tokens:   int(r.Tokens),
			Said:     value(r.Said),
			Origin:   store.Origin(r.Origin),
			Embedded: r.Embedded != 0,
		}
	}
	return out, nil
}

func chunkCostRows(rows []*models.ChunkCost) []store.ChunkCost {
	out := make([]store.ChunkCost, len(rows))
	for i, r := range rows {
		out[i] = store.ChunkCost{
			ID:       store.ChunkID(r.ID),
			Document: store.DocumentID(r.DocumentID),
			Index:    int(r.Idx),
			Sequence: r.Sequence,
			Tokens:   int(r.Tokens),
		}
	}
	return out
}

// searchText finds the records whose text matches a query, best first. Every
// kind the recall asks for is ranked in one order, from one index, so a chunk
// and a fact compete for a place.
func (c *conn) searchText(ctx context.Context, f store.RecallFilter, query string, entities []store.EntityID, limit int) ([]store.RecordRef, error) {
	return c.searchMemoryText(ctx, f, query, entities, limit)
}

// partitionToken and conversationToken write a partition and a conversation as
// one token each. A conversation key is whatever the application chose, so it
// goes in as hex, which the tokenizer cannot split.
func partitionToken(pid int64) string { return "p" + strconv.FormatInt(pid, 10) }

func conversationToken(c store.ConversationID) string {
	return hex.EncodeToString([]byte(c))
}

// searchEmbedding finds the records whose meaning is nearest an embedding, and
// the entities of the seeds among them.
//
// Every kind the recall asks for comes back in one order. A distance is a
// distance whatever kind of record it belongs to, because the vectors of one
// format sit in one space, so the kinds are merged rather than put one after
// the other, and a chunk and a fact compete for a place.
//
// The search of the kind of the seeds reads the entities of its first rows in
// the query that finds them. The merge keeps the order of each kind, so the
// first seeds.Count records of that kind in the merged order are those rows.
func (c *conn) searchEmbedding(ctx context.Context, f store.RecallFilter, e store.Embedding, limit int, seeds store.GraphSeeds) ([]store.RecordRef, []store.EntityID, error) {
	if len(e.Vector) == 0 {
		return nil, nil, nil
	}
	var kinds [][]candidate
	for _, t := range []store.RecordType{store.RecordChunk, store.RecordFact, store.RecordObservation} {
		if !wants(f, t) {
			continue
		}
		count := 0
		if t == seeds.Kind {
			count = seeds.Count
		}
		found, err := c.nearest(ctx, f, e, t, limit, count)
		if err != nil {
			return nil, nil, err
		}
		kinds = append(kinds, found)
	}
	// The nearest wins, so the order rises with similarity and falls with
	// distance.
	order := ranked(false, limit, kinds...)
	refs := make([]store.RecordRef, len(order))
	var entities []store.EntityID
	seen := make(map[store.EntityID]bool)
	taken := 0
	for i, held := range order {
		refs[i] = held.ref
		if held.ref.Type != seeds.Kind || taken >= seeds.Count {
			continue
		}
		taken++
		for _, id := range held.entities {
			if !seen[id] {
				seen[id] = true
				entities = append(entities, id)
			}
		}
	}
	return refs, entities, nil
}

// nearest returns the records of one type that are nearest the embedding, with
// the distance of each, and the entities of the first seeds of them.
//
// Every part of the filter is in the query, so the rows it returns are the
// nearest of the records the filter allows. A search that names scope tags
// reads the range of the key of each one, in the one query.
func (c *conn) nearest(ctx context.Context, f store.RecallFilter, e store.Embedding, kind store.RecordType, limit, seeds int) ([]candidate, error) {
	pid, err := c.partitionID(ctx)
	if err != nil || pid == 0 {
		return nil, err
	}
	rows, err := c.q.embedding.SearchEmbeddings(ctx, encodeVector(e.Vector), pid, string(kind),
		e.Format.Model, int64(len(e.Vector)), embeddingFilter(f, kind), int64(limit), int64(seeds))
	if err != nil {
		return nil, fmt.Errorf("search by meaning: %w", err)
	}
	out := make([]candidate, 0, len(rows))
	for _, r := range rows {
		if similarity(r.Distance) < f.MinSimilarity {
			// The rows come nearest first, so nothing after this one reaches
			// the threshold either.
			break
		}
		held, err := entityList(r.Entities)
		if err != nil {
			return nil, err
		}
		out = append(out, candidate{
			ref:      store.RecordRef{Type: kind, ID: r.SubjectID},
			score:    r.Distance,
			entities: held,
		})
	}
	return out, nil
}

// entityList reads the identities of entities that a query joined by commas.
func entityList(joined string) ([]store.EntityID, error) {
	if joined == "" {
		return nil, nil
	}
	parts := strings.Split(joined, ",")
	out := make([]store.EntityID, len(parts))
	for i, p := range parts {
		id, err := strconv.ParseInt(p, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("read the entities of a record: %w", err)
		}
		out[i] = store.EntityID(id)
	}
	return out, nil
}

// embeddingFilter returns the filter of the search of one kind of record. A
// fact and an observation narrow to the scope tags the recall names, and every
// scope where it names none.
//
// A chunk has no scope, and a search of chunks reads the conversation it names
// instead, which its rows hold as their scope value.
func embeddingFilter(f store.RecallFilter, kind store.RecordType) models.EmbeddingFilter {
	out := models.EmbeddingFilter{
		Table: "e", Kind: kind, MinFacts: f.MinFacts,
		TimeWindow: timeWindow(f.TimeWindow),
		Tags:       modelTags(f.Tags),
	}
	if kind == store.RecordChunk {
		if f.Conversation != "" {
			out.Scopes = []models.Tag{{Value: string(f.Conversation)}}
		}
		return out
	}
	out.Class = string(f.Class)
	seen := make(map[store.Tag]bool, len(f.ScopeTags))
	for _, t := range f.ScopeTags {
		if !seen[t] {
			seen[t] = true
			out.Scopes = append(out.Scopes, models.Tag{Key: t.Key, Value: t.Value})
		}
	}
	return out
}

// similarity turns the distance that the vector table returns into a cosine
// similarity.
//
// The table compares vectors by the cosine of the angle between them, and it
// returns the distance, which is one minus that cosine. Nothing here depends on
// the length of a vector, so an embedder that returns vectors of any length is
// measured correctly.
func similarity(distance float64) float64 {
	return math.Max(-1, math.Min(1, 1-distance))
}

// wants reports whether a filter takes a kind of record. An empty filter takes
// every kind.
func wants(f store.RecallFilter, t store.RecordType) bool {
	if len(f.Types) == 0 {
		return true
	}
	for _, want := range f.Types {
		if want == t {
			return true
		}
	}
	return false
}

// ftsQuery turns what a person typed into something FTS5 will read.
//
// A word goes through what the index put it through: a contraction becomes the
// word that carries its meaning, an apostrophe goes, and a stopword goes with
// it. What is left is quoted, so punctuation that FTS5 treats as syntax never
// reaches it.
//
// A query holding no word that the index holds matches nothing.
// queryWords returns the words of a query, in the form the indexes hold them,
// each one time and in the order the query was written.
func (c *conn) queryWords(query string) ([]string, error) {
	return c.tok.terms(query)
}

// matchAny returns the FTS5 query that matches a record holding any of the
// words.
func matchAny(words []string) string {
	quoted := make([]string, len(words))
	for i, w := range words {
		quoted[i] = `"` + w + `"`
	}
	return strings.Join(quoted, " OR ")
}
