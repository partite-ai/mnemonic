package mnemonic

import (
	"context"
	"time"

	"github.com/partite-ai/mnemonic/store"
)

// An Entity is a thing that facts, observations and conclusions are about: a
// person, a team, a project, a place.
//
// An entity is global to its partition, so Bob is one entity whatever scope
// observed him. Entities hold no edges of their own. Two entities are related
// through the facts that name them both.
//
// An entity whose last fact is removed is removed, so no read returns an entity
// that no fact names.
type Entity struct {
	ID EntityID

	// Name is the entity as mnemonic shows it.
	Name string

	// Mentions is the count of facts that link to this entity. A fact written
	// into several scopes is one fact in each.
	Mentions int64

	// FirstSeen and LastSeen are the earliest and the latest times of the
	// facts that linked to this entity. They widen as facts link to it, and
	// they do not narrow when some of those facts are removed.
	FirstSeen time.Time
	LastSeen  time.Time
}

// Entity returns one entity of a partition, and [ErrNotFound] when the
// partition holds no such entity.
//
// Resolution is the only thing that writes entities. An application reads one
// and searches for one, and it creates, changes and removes none.
func (e *Engine) Entity(ctx context.Context, p Partition, id EntityID) (Entity, error) {
	var out Entity
	err := e.store.Read(ctx, store.Partition(p), func(ctx context.Context, tx store.ReadTx) error {
		held, err := tx.Entities(ctx, []store.EntityID{store.EntityID(id)})
		if err != nil {
			return err
		}
		if len(held) == 0 {
			return store.ErrNotFound
		}
		out = entityOf(held[0])
		return nil
	})
	return out, translate(err)
}

// SearchEntities returns up to limit entities of a partition whose name
// matches the query, best first.
//
// It is how an application finds the entity to name in a [WrittenFact]: it
// searches for the name a participant used, shows what the partition holds,
// and writes the fact against the identity it chose. A fact that names an
// entity by its identity resolves nothing, so the fact links to the entity the
// application meant.
//
// The match is over the name, and the store decides what near enough is. A
// query that matches no name returns no entity.
func (e *Engine) SearchEntities(ctx context.Context, p Partition, query string, limit int) ([]Entity, error) {
	if limit <= 0 {
		return nil, nil
	}
	var out []Entity
	err := e.store.Read(ctx, store.Partition(p), func(ctx context.Context, tx store.ReadTx) error {
		held, err := tx.SearchEntities(ctx, query, limit)
		out = sliceOf(held, entityOf)
		return err
	})
	return out, translate(err)
}

// entityOf turns an entity the store holds into what a caller reads.
func entityOf(e store.Entity) Entity {
	return Entity{
		ID:        EntityID(e.ID),
		Name:      e.Name,
		Mentions:  e.Mentions,
		FirstSeen: e.FirstSeen,
		LastSeen:  e.LastSeen,
	}
}
