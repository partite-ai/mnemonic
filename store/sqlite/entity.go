package sqlite

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/partite-ai/mnemonic/internal/resolve"

	"github.com/partite-ai/mnemonic/store"
	"github.com/partite-ai/mnemonic/store/sqlite/models"
)

// entityFrom turns a row into an entity.
func entityFrom(r *models.Entity) store.Entity {
	return store.Entity{
		ID:             store.EntityID(r.ID),
		Name:           r.Name,
		NormalizedName: r.NormalizedName,
		Mentions:       r.Mentions,
		FirstSeen:      r.FirstSeen,
		LastSeen:       r.LastSeen,
	}
}

// entitiesByName returns the entities whose normalized name matches one of
// those given.
func (c *conn) entitiesByName(ctx context.Context, normalized []string) ([]store.Entity, error) {
	if len(normalized) == 0 {
		return nil, nil
	}
	pid, err := c.partitionID(ctx)
	if err != nil || pid == 0 {
		return nil, err
	}
	names := make([]any, len(normalized))
	for i, n := range normalized {
		names[i] = n
	}
	rows, err := c.q.entity.SelectEntitiesByName(ctx, pid, names)
	if err != nil {
		return nil, fmt.Errorf("read entities by name: %w", err)
	}
	out := make([]store.Entity, len(rows))
	for i, r := range rows {
		out[i] = entityFrom(r)
	}
	return out, nil
}

// entities returns the entities named, in the order they were named, and omits
// an identity it does not find.
//
// The query returns its rows in whatever order the database reads them. A
// search names the entities best first, and that order is what a caller of the
// search reads, so the rows are put back in it here.
func (c *conn) entities(ctx context.Context, ids []store.EntityID) ([]store.Entity, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	pid, err := c.partitionID(ctx)
	if err != nil || pid == 0 {
		return nil, err
	}
	rows, err := c.q.entity.SelectEntities(ctx, pid, inValues(ids))
	if err != nil {
		return nil, fmt.Errorf("read entities: %w", err)
	}
	byID := make(map[store.EntityID]*models.Entity, len(rows))
	for _, r := range rows {
		byID[store.EntityID(r.ID)] = r
	}
	out := make([]store.Entity, 0, len(rows))
	for _, id := range ids {
		if r, ok := byID[id]; ok {
			out = append(out, entityFrom(r))
			// An identity named twice is returned one time.
			delete(byID, id)
		}
	}
	return out, nil
}

// createEntities writes entities for names that resolved onto none, and
// returns their identities in the order the names were given.
//
// A name that another call wrote first takes the row that is there, so two
// processes that resolve one name onto no entity still produce one row.
func (c *conn) createEntities(ctx context.Context, names []store.NewEntity) ([]store.EntityID, error) {
	if len(names) == 0 {
		return nil, nil
	}
	pid, err := c.requirePartition(ctx)
	if err != nil {
		return nil, err
	}
	now := stamp(time.Now())
	out := make([]store.EntityID, len(names))
	for i, n := range names {
		row, err := c.q.entity.InsertEntity(ctx, &models.EntityCreateParams{
			PartitionID:    pid,
			Name:           n.Name,
			NormalizedName: n.Normalized,
			FirstSeen:      now,
			LastSeen:       now,
		})
		if err != nil {
			return nil, fmt.Errorf("write entity: %w", err)
		}
		out[i] = store.EntityID(row.ID)
	}
	return out, nil
}

// distinct returns the identities given, with each one kept one time and in
// the order it first appeared. A name that a model gave twice counts one time.
func distinct(ids []store.EntityID) []store.EntityID {
	seen := make(map[store.EntityID]struct{}, len(ids))
	out := make([]store.EntityID, 0, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

// coOccurrences returns how many facts link to of and to each entity in with.
func (c *conn) coOccurrences(ctx context.Context, of store.EntityID, with []store.EntityID) (map[store.EntityID]int64, error) {
	if len(with) == 0 {
		return nil, nil
	}
	pid, err := c.partitionID(ctx)
	if err != nil || pid == 0 {
		return nil, err
	}
	rows, err := c.q.entity.SelectCoOccurrences(ctx, pid, int64(of), inValues(with))
	if err != nil {
		return nil, fmt.Errorf("read the pairs of an entity: %w", err)
	}
	out := make(map[store.EntityID]int64, len(rows))
	for _, r := range rows {
		other := r.Lower
		if other == int64(of) {
			other = r.Higher
		}
		out[store.EntityID(other)] = r.Count
	}
	return out, nil
}

// degrees returns the count of distinct entities that each entity shares a fact
// with.
func (c *conn) degrees(ctx context.Context, ids []store.EntityID) (map[store.EntityID]int64, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	pid, err := c.partitionID(ctx)
	if err != nil || pid == 0 {
		return nil, err
	}
	rows, err := c.q.entity.SelectDegrees(ctx, pid, inValues(ids))
	if err != nil {
		return nil, fmt.Errorf("read the degrees of entities: %w", err)
	}
	out := make(map[store.EntityID]int64, len(rows))
	for _, r := range rows {
		out[store.EntityID(r.ID)] = r.Degree
	}
	return out, nil
}

// entityCandidates returns entities whose names share trigrams with the name,
// best first by the measure that FTS5 has.
//
// It applies no threshold that the core depends on and returns no score. The
// core computes the similarity of every candidate itself, so two stores that
// rank candidates differently still resolve a name onto the same entity.
func (c *conn) entityCandidates(ctx context.Context, name string, limit int) ([]store.Entity, error) {
	pid, err := c.partitionID(ctx)
	if err != nil || pid == 0 {
		return nil, err
	}
	query := trigramQuery(name)
	if query == "" {
		return nil, nil
	}
	found, err := c.q.entity.SearchEntityText(ctx, query, pid, int64(limit))
	if err != nil {
		return nil, fmt.Errorf("probe for entities: %w", err)
	}
	ids := make([]store.EntityID, 0, len(found))
	for _, id := range found {
		ids = append(ids, store.EntityID(id))
	}
	return c.entities(ctx, ids)
}

// searchEntities returns entities that match a query by name, best first. It
// serves an application looking for an entity to name in a written fact.
func (c *conn) searchEntities(ctx context.Context, query string, limit int) ([]store.Entity, error) {
	return c.entityCandidates(ctx, query, limit)
}

// trigramQuery turns a name into an FTS5 query over trigrams. Each trigram is
// one quoted term, and a row matches when it holds any of them.
//
// FTS5 with the trigram tokenizer needs a term of three characters at least,
// so the padded form is what makes a name of one character findable.
func trigramQuery(name string) string {
	seen := make(map[string]bool)
	var terms []string
	for t := range resolve.Trigrams(name) {
		if seen[t] {
			continue
		}
		seen[t] = true
		terms = append(terms, `"`+strings.ReplaceAll(t, `"`, `""`)+`"`)
	}
	slices.Sort(terms)
	return strings.Join(terms, " OR ")
}
