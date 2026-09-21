package postgres

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/partite-ai/mnemonic/store"
)

// factFixture writes three facts with entities, tags, periods and a cause.
func factFixture(t *testing.T, s *Store) (map[string]store.FactID, map[string]store.EntityID) {
	t.Helper()
	chunk, pass := factPartition(t, s)
	ids := make(map[string]store.FactID)
	ents := make(map[string]store.EntityID)
	march := time.Date(2015, 3, 1, 0, 0, 0, 0, time.UTC)

	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		made, err := tx.CreateEntities(ctx, []store.NewEntity{
			{Name: "Bob", Normalized: "bob"},
			{Name: "Lisbon", Normalized: "lisbon"},
			{Name: "Kubernetes", Normalized: "kubernetes"},
		})
		if err != nil {
			return err
		}
		ents["Bob"], ents["Lisbon"], ents["Kubernetes"] = made[0], made[1], made[2]

		written, err := putFacts(ctx, tx, chunk, pass.Scope, []store.FactInput{
			{
				Text: "Bob moved to Lisbon", Class: store.ClassWorld,
				ObservedAt: march, Period: store.TimeRange{Start: march, End: march.AddDate(0, 1, 0)},
				Entities: []store.EntityID{made[0], made[1]},
				Tags:     []store.Tag{{Key: "user", Value: "bob"}},
			},
			{
				Text: "Bob took a job in Lisbon", Class: store.ClassWorld,
				ObservedAt: march,
				Entities:   []store.EntityID{made[0], made[1]},
				Tags:       []store.Tag{{Key: "user", Value: "bob"}},
			},
			{
				Text: "The agent upgraded Kubernetes", Class: store.ClassExperience,
				ObservedAt: march,
				Entities:   []store.EntityID{made[2]},
				Tags:       []store.Tag{{Key: "team", Value: "eng"}},
			},
		})
		if err != nil {
			return err
		}
		ids["moved"], ids["job"], ids["upgraded"] = written[0], written[1], written[2]
		return nil
	}); err != nil {
		t.Fatalf("fixture: %v", err)
	}
	return ids, ents
}

// seededSearch runs a search over words with the entities of the seeds, and
// returns what it found, best first. The entities go in the same match as the
// words, so one order holds both.
func seededSearch(t *testing.T, s *Store, query string, seeds []store.RecordRef) []store.RecordRef {
	t.Helper()
	var got []store.RecordRef
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		entities, err := seedEntities(ctx, tx, seeds)
		if err != nil {
			return err
		}
		got, err = refsOf(tx.SearchText(ctx, store.RecallFilter{}, query, entities, 20))
		return err
	}); err != nil {
		t.Fatalf("search: %v", err)
	}
	return got
}

// seedEntities returns the entities that facts link to, each one time, which is
// what a search by meaning returns for fact seeds.
func seedEntities(ctx context.Context, tx store.ReadTx, seeds []store.RecordRef) ([]store.EntityID, error) {
	var ids []store.FactID
	for _, r := range seeds {
		ids = append(ids, store.FactID(r.ID))
	}
	facts, err := tx.Facts(ctx, ids)
	if err != nil {
		return nil, err
	}
	var out []store.EntityID
	seen := make(map[store.EntityID]bool)
	for _, f := range facts {
		for _, e := range f.Entities {
			if !seen[e] {
				seen[e] = true
				out = append(out, e)
			}
		}
	}
	return out, nil
}

// refsOf reads the records one search returned, without what it measured.
func refsOf(found []store.Found, err error) ([]store.RecordRef, error) {
	out := make([]store.RecordRef, len(found))
	for i, held := range found {
		out[i] = held.Ref
	}
	return out, err
}

// nearestRefs runs a search by meaning with no seeds and returns what it found.
func nearestRefs(ctx context.Context, tx store.ReadTx, f store.RecallFilter, e store.Embedding, limit int) ([]store.RecordRef, error) {
	near, _, err := tx.SearchEmbedding(ctx, f, e, limit, store.GraphSeeds{})
	return refsOf(near, err)
}

func search(t *testing.T, s *Store, fn func(context.Context, store.ReadTx) ([]store.RecordRef, error)) []store.RecordRef {
	t.Helper()
	var got []store.RecordRef
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		got, err = fn(ctx, tx)
		return err
	}); err != nil {
		t.Fatalf("search: %v", err)
	}
	return got
}

func holds(refs []store.RecordRef, id store.FactID) bool {
	for _, r := range refs {
		if r.Type == store.RecordFact && r.ID == int64(id) {
			return true
		}
	}
	return false
}

func TestTheTextArmFindsAFactByItsEntity(t *testing.T) {
	s := open(t)
	ids, _ := factFixture(t, s)
	got := search(t, s, func(ctx context.Context, tx store.ReadTx) ([]store.RecordRef, error) {
		return refsOf(tx.SearchText(ctx, store.RecallFilter{Types: []store.RecordType{store.RecordFact}}, "Lisbon", nil, 10))
	})
	if !holds(got, ids["moved"]) || !holds(got, ids["job"]) {
		t.Errorf("a search for Lisbon found %v, want both facts that name it", got)
	}
	if holds(got, ids["upgraded"]) {
		t.Error("a search for Lisbon found the Kubernetes fact")
	}
}

func TestTheTextArmNarrowsByClassAndTag(t *testing.T) {
	s := open(t)
	ids, _ := factFixture(t, s)

	experience := search(t, s, func(ctx context.Context, tx store.ReadTx) ([]store.RecordRef, error) {
		return refsOf(tx.SearchText(ctx, store.RecallFilter{Types: []store.RecordType{store.RecordFact}, Class: store.ClassExperience}, "Bob Kubernetes Lisbon", nil, 10))
	})
	if !holds(experience, ids["upgraded"]) || holds(experience, ids["moved"]) {
		t.Errorf("a search for experience found %v, want the agent's own fact alone", experience)
	}

	tagged := search(t, s, func(ctx context.Context, tx store.ReadTx) ([]store.RecordRef, error) {
		return refsOf(tx.SearchText(ctx, store.RecallFilter{Types: []store.RecordType{store.RecordFact}, Tags: []store.TagMatch{store.MatchTag("team", "eng")}}, "Bob Kubernetes Lisbon", nil, 10))
	})
	if !holds(tagged, ids["upgraded"]) || holds(tagged, ids["moved"]) {
		t.Errorf("a search for team:eng found %v, want the fact that carries it", tagged)
	}
}

// A record that shares an entity with the seeds is returned by the search over
// words, even where it holds none of the words of the query. The entities of a
// record state what it is about, and the words state what it says.
func TestASearchReachesAFactThatSharesAnEntityWithTheSeeds(t *testing.T) {
	s := open(t)
	ids, _ := factFixture(t, s)
	seed := []store.RecordRef{{Type: store.RecordFact, ID: int64(ids["moved"])}}
	got := seededSearch(t, s, "Lisbon", seed)
	if !holds(got, ids["job"]) {
		t.Errorf("the search found %v, want the fact that shares Bob and Lisbon", got)
	}
	if holds(got, ids["upgraded"]) {
		t.Error("the search reached a fact that shares no entity and holds none of the words")
	}
}

func TestAChunkIsAbsentFromTheSearchOverEntities(t *testing.T) {
	s := open(t)
	factFixture(t, s)
	// A chunk links to no entity, so the seeds reach none.
	got := search(t, s, func(ctx context.Context, tx store.ReadTx) ([]store.RecordRef, error) {
		return refsOf(tx.SearchText(ctx, store.RecallFilter{Types: []store.RecordType{store.RecordChunk}}, "nothing in any body", []store.EntityID{1}, 10))
	})
	if len(got) != 0 {
		t.Errorf("the search over entities returned %v for a chunk search, want none", got)
	}
}

func TestRecordsReadsFactsWithTheirTagsAndEntities(t *testing.T) {
	s := open(t)
	ids, ents := factFixture(t, s)
	var set store.RecordSet
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		set, err = tx.Records(ctx, []store.RecordRef{{Type: store.RecordFact, ID: int64(ids["moved"])}})
		return err
	}); err != nil {
		t.Fatalf("Records() = %v", err)
	}
	if len(set.Facts) != 1 {
		t.Fatalf("read %d facts, want 1", len(set.Facts))
	}
	f := set.Facts[0]
	if f.Text != "Bob moved to Lisbon" {
		t.Errorf("text = %q", f.Text)
	}
	if len(f.Tags) != 1 || f.Tags[0].Value != "bob" {
		t.Errorf("tags = %v, want the one it carries", f.Tags)
	}
	if len(f.Entities) != 2 || f.Entities[0] != ents["Bob"] {
		t.Errorf("entities = %v, want Bob and Lisbon", f.Entities)
	}
}

// A record that shares two of the seeds' subjects is about them more than one
// that shares a single subject, and it comes back first.
func TestASearchOrdersByHowManySubjectsAreShared(t *testing.T) {
	s := open(t)
	chunk, pass := factPartition(t, s)
	var seed, two, one store.FactID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		made, err := tx.CreateEntities(ctx, []store.NewEntity{
			{Name: "Bob", Normalized: "bob"},
			{Name: "Lisbon", Normalized: "lisbon"},
			{Name: "Figma", Normalized: "figma"},
		})
		if err != nil {
			return err
		}
		written, err := putFacts(ctx, tx, chunk, pass.Scope, []store.FactInput{
			{Text: "the seed", ObservedAt: time.Now(), Entities: []store.EntityID{made[0], made[1]}},
			{Text: "shares one", ObservedAt: time.Now(), Entities: []store.EntityID{made[0], made[2]}},
			{Text: "shares two", ObservedAt: time.Now(), Entities: []store.EntityID{made[0], made[1]}},
		})
		if err != nil {
			return err
		}
		seed, one, two = written[0], written[1], written[2]
		return nil
	}); err != nil {
		t.Fatalf("PutFacts() = %v", err)
	}

	got := seededSearch(t, s, "nothing in any body",
		[]store.RecordRef{{Type: store.RecordFact, ID: int64(seed)}})
	if !holds(got, two) || !holds(got, one) {
		t.Fatalf("the search found %v, want both facts", got)
	}
	if place(got, two) > place(got, one) {
		t.Errorf("the search found %v, want the fact that shares two subjects before the one "+
			"that shares one", got)
	}
}

// place returns where a reference sits in a result, or -1.
func place(in []store.RecordRef, id store.FactID) int {
	for i, r := range in {
		if r.Type == store.RecordFact && r.ID == int64(id) {
			return i
		}
	}
	return -1
}

// An entity that names more facts than the fanout says nothing about which of
// them answers a query, so it is not a seed and reaches none of them.
// An entity that nearly every fact names says little about which of them
// answers a query, and a rare one says a great deal. The graph weighs each
// shared entity by how many facts name it, so the fact that shares the rare
// entity scores far above the ones that share the common one alone.
func TestACommonEntityScoresFarBelowARareOne(t *testing.T) {
	const hub = 30
	s := open(t)
	chunk, pass := factPartition(t, s)
	var seed store.FactID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		made, err := tx.CreateEntities(ctx, []store.NewEntity{
			{Name: "user", Normalized: "user"},
			{Name: "the anchor", Normalized: "the anchor"},
		})
		if err != nil {
			return err
		}
		// Every fact names the hub. The seed and one other fact name the rare
		// entity as well.
		in := make([]store.FactInput, 0, hub)
		for i := range hub {
			held := []store.EntityID{made[0]}
			if i < 2 {
				held = append(held, made[1])
			}
			in = append(in, store.FactInput{
				Text: fmt.Sprintf("fact %d about the user", i), ObservedAt: time.Now(),
				Entities: held,
			})
		}
		written, err := putFacts(ctx, tx, chunk, pass.Scope, in)
		if err != nil {
			return err
		}
		seed = written[0]
		return nil
	}); err != nil {
		t.Fatalf("PutFacts() = %v", err)
	}

	got := seededSearch(t, s, "nothing in any body",
		[]store.RecordRef{{Type: store.RecordFact, ID: int64(seed)}})
	if len(got) < 2 {
		t.Fatalf("the search reached %d facts, want the ones that share the rare entity", len(got))
	}
	// The rare entity is on the seed and on one other fact. That other fact
	// comes back before the ones that share the hub alone.
	var rare, common int
	for i, r := range got {
		if r.ID == int64(seed) {
			continue
		}
		if rare == 0 {
			rare = i
			continue
		}
		common = i
		break
	}
	if !(rare < common) {
		t.Errorf("the search returned %v, want the fact that shares the rare entity before "+
			"the ones that share the common one", got)
	}
}

// The search follows the entities of the seeds and never the links between
// facts. A link states what one fact is to another, and what that is worth to
// a recall is unsettled.
func TestASearchFollowsEntitiesAndNotLinks(t *testing.T) {
	s := open(t)
	chunk, pass := factPartition(t, s)
	var seed, linkedOnly, oneEntity, twoEntities store.FactID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		made, err := tx.CreateEntities(ctx, []store.NewEntity{
			{Name: "Bob", Normalized: "bob"},
			{Name: "Lisbon", Normalized: "lisbon"},
			{Name: "Figma", Normalized: "figma"},
		})
		if err != nil {
			return err
		}
		bob, lisbon, figma := made[0], made[1], made[2]
		written, err := putFacts(ctx, tx, chunk, pass.Scope, []store.FactInput{
			{Text: "the seed", ObservedAt: time.Now(), Entities: []store.EntityID{bob, lisbon}},
			{Text: "one entity", ObservedAt: time.Now(), Entities: []store.EntityID{bob}},
			{Text: "two entities", ObservedAt: time.Now(), Entities: []store.EntityID{bob, lisbon}},
			{Text: "linked to the seed", ObservedAt: time.Now(), Entities: []store.EntityID{figma}},
		})
		if err != nil {
			return err
		}
		seed, oneEntity, twoEntities, linkedOnly = written[0], written[1], written[2], written[3]
		return nil
	}); err != nil {
		t.Fatalf("PutFacts() = %v", err)
	}

	got := seededSearch(t, s, "nothing in any body",
		[]store.RecordRef{{Type: store.RecordFact, ID: int64(seed)}})
	if holds(got, linkedOnly) {
		t.Errorf("the search found %v, want no fact that shares no entity with the seed", got)
	}
	if !holds(got, twoEntities) || !holds(got, oneEntity) {
		t.Errorf("the search found %v, want both facts that share an entity", got)
	}
	if place(got, twoEntities) > place(got, oneEntity) {
		t.Errorf("the search found %v, want the fact of two shared subjects first", got)
	}
}
