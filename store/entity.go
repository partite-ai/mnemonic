package store

import (
	"context"
	"time"
)

// An Entity is a thing that facts, observations and conclusions are about: a
// person, a team, a project, a place.
//
// An entity is global to its partition, so Bob is one entity whatever scope
// observed him. Entities hold no edges of their own. Two entities are related
// through the facts that name them both.
//
// Resolution is the only thing that creates entities. An application can read
// one and search for one, and it cannot create, change or delete one.
//
// The store keeps the counts of an entity in step with the facts that link to
// it: a link that is written raises them, and a link that is removed lowers
// them. An entity whose last link is removed is removed, so no read returns an
// entity that no fact names.
type Entity struct {
	ID EntityID

	// Name is the entity as mnemonic shows it.
	Name string

	// NormalizedName is the form every comparison uses.
	NormalizedName string

	// Mentions is the count of facts that link to this entity. A fact written
	// into several scopes is one fact in each.
	Mentions int64

	// FirstSeen and LastSeen are the earliest and the latest times of the
	// facts that linked to this entity. They widen as facts link to it, and
	// they do not narrow when some of those facts are removed.
	FirstSeen time.Time
	LastSeen  time.Time
}

// An EntityReader reads entities and the counts that entity resolution scores
// with.
//
// Resolution calls no model. It normalizes a name, probes for candidates,
// scores them, and either takes the best or creates a row. The score feeds a
// rank in one recall arm, so a name resolved to the wrong entity costs some
// quality and nothing more.
type EntityReader interface {
	// Entities returns the entities named, and omits an identity it does not
	// find.
	Entities(ctx context.Context, ids []EntityID) ([]Entity, error)

	// EntitiesByName returns the entities whose normalized name matches one of
	// those given, compared without case. Resolution tries this exact match
	// first, and it needs no index beyond the one that makes that form
	// unique.
	EntitiesByName(ctx context.Context, normalized []string) ([]Entity, error)

	// EntityCandidates returns up to limit entities whose name is similar to
	// the name given, best first by whatever measure the store has.
	//
	// The store applies no threshold that mnemonic depends on and returns no
	// score. Mnemonic computes the similarity of every candidate itself, so two
	// providers that rank candidates differently still resolve a name the same
	// way. A loose floor in the database is fine; a strict one drops candidates
	// that would have won.
	EntityCandidates(ctx context.Context, name string, limit int) ([]Entity, error)

	// SearchEntities returns up to limit entities that match a query by name,
	// best first. It serves an application looking for an entity to name in a
	// written fact.
	SearchEntities(ctx context.Context, query string, limit int) ([]Entity, error)

	// CoOccurrences returns how many facts link to `of` and to each entity in
	// `with`. It omits an entity that shares no fact with `of`.
	CoOccurrences(ctx context.Context, of EntityID, with []EntityID) (map[EntityID]int64, error)

	// Degrees returns the count of distinct entities that each entity shares a
	// fact with.
	Degrees(ctx context.Context, ids []EntityID) (map[EntityID]int64, error)
}

// An EntityWriter creates entities. The links of a fact are written with the
// fact, and the counts of an entity follow them.
type EntityWriter interface {
	// CreateEntities writes entities for names that resolved onto none, and
	// returns their identities in the order the names were given.
	//
	// An entity is written before the fact that links to it, in the same
	// transaction. An entity that no fact links to when that transaction
	// commits stays until a fact links to it and that link is removed.
	CreateEntities(ctx context.Context, names []NewEntity) ([]EntityID, error)
}

// A NewEntity is an entity to create.
type NewEntity struct {
	// Name is the form mnemonic shows, which is the normalized name as
	// resolution wrote it.
	Name string

	// Normalized is the form every comparison uses.
	Normalized string
}
