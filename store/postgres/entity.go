package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/partite-ai/mnemonic/store"
	"github.com/partite-ai/mnemonic/store/postgres/models"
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
	rows, err := c.q.entity.SelectEntitiesByName(ctx, pid, inStrings(normalized))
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
	var written, normalized models.Names
	for _, n := range names {
		written = append(written, n.Name)
		normalized = append(normalized, n.Normalized)
	}
	rows, err := c.q.entity.InsertEntities(ctx, pid, written, normalized, 0, now, now)
	if err != nil {
		return nil, fmt.Errorf("write entity: %w", err)
	}
	// The statement writes one row for each distinct normalized name, and the
	// normalized name is what a name is read back by.
	byName := make(map[string]store.EntityID, len(rows))
	for _, r := range rows {
		byName[r.NormalizedName] = store.EntityID(r.ID)
	}
	out := make([]store.EntityID, len(names))
	for i, n := range names {
		id, held := byName[n.Normalized]
		if !held {
			return nil, fmt.Errorf("write entity: %q came back from no row", n.Normalized)
		}
		out[i] = id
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
// best first by the measure that pg_trgm has.
//
// It applies no threshold that the core depends on and returns no score. The
// core computes the similarity of every candidate itself, so two stores that
// rank candidates differently still resolve a name onto the same entity. The
// floor the connection sets is loose, and [WithEntityFloor] moves it.
func (c *conn) entityCandidates(ctx context.Context, name string, limit int) ([]store.Entity, error) {
	pid, err := c.partitionID(ctx)
	if err != nil || pid == 0 {
		return nil, err
	}
	if name == "" || limit < 1 {
		return nil, nil
	}
	// The statement returns the rows in the order the probe scores them, which
	// is the order a caller reads, so nothing is put back in order here.
	rows, err := c.q.entity.SearchEntityText(ctx, name, pid, int64(limit))
	if err != nil {
		return nil, fmt.Errorf("probe for entities: %w", err)
	}
	out := make([]store.Entity, len(rows))
	for i, r := range rows {
		out[i] = entityFrom(r)
	}
	return out, nil
}

// searchEntities returns entities that match a query by name, best first. It
// serves an application looking for an entity to name in a written fact.
func (c *conn) searchEntities(ctx context.Context, query string, limit int) ([]store.Entity, error) {
	return c.entityCandidates(ctx, query, limit)
}
