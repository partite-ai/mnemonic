package postgres

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/partite-ai/mnemonic"
	"github.com/partite-ai/mnemonic/internal/extract"
	"github.com/partite-ai/mnemonic/store"
)

// pair writes two entities and a fact that links to both, so the first has
// co-occurred with the second and each has a degree of one.
func pair(t *testing.T, s *Store, a, b string) []store.EntityID {
	t.Helper()
	var ids []store.EntityID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		var err error
		if ids, err = tx.CreateEntities(ctx, []store.NewEntity{
			{Name: a, Normalized: a},
			{Name: b, Normalized: b},
		}); err != nil {
			return err
		}
		_, err = linkFacts(ctx, tx, ids)
		return err
	}); err != nil {
		t.Fatalf("write the entities: %v", err)
	}
	return ids
}

// linkFacts writes one fact for each set of entities given, and the fact links
// to those entities. It returns the identities of the facts.
func linkFacts(ctx context.Context, tx store.WriteTx, sets ...[]store.EntityID) ([]store.FactID, error) {
	in := make([]store.FactInput, len(sets))
	for i, ids := range sets {
		in[i] = store.FactInput{
			Text: "a claim", Class: store.ClassWorld, Origin: store.OriginStated,
			ObservedAt: time.Now().UTC(), Entities: ids,
		}
	}
	return tx.PutFacts(ctx, 0, in)
}

func TestCoOccurrenceResolvesANameThatSimilarityLeavesShort(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	ids := pair(t, s, "acme corporation", "priya raman")
	acme := ids[0]

	// "Acme Corp" scores 0.56 against "acme corporation" on name similarity
	// and recency, which is under the merge threshold. The other name of the
	// fact is Priya Raman, who has appeared beside Acme, and that term carries
	// it over.
	if err := e.WriteFact(t.Context(), "tenant", mnemonic.WrittenFact{
		Text:     "Acme Corp renewed the contract",
		Class:    mnemonic.ClassWorld,
		Entities: []string{"Acme Corp", "Priya Raman"},
	}); err != nil {
		t.Fatalf("WriteFact() = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM entities`); got != 2 {
		t.Errorf("%d entities, want the two that were there: the name resolved onto none", got)
	}
	if got := count(t, s,
		`SELECT count(*) FROM fact_entities WHERE entity_id = $1`, int64(acme)); got == 0 {
		t.Error("the fact links to no Acme, want the entity the other name reached")
	}
}

func TestANameWithNothingBesideItResolvesOnSimilarityAlone(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	pair(t, s, "acme corporation", "priya raman")

	// The same name, with no other name on the fact. Nothing co-occurs, so the
	// score stays under the threshold and the name becomes an entity.
	if err := e.WriteFact(t.Context(), "tenant", mnemonic.WrittenFact{
		Text:     "Acme Corp renewed the contract",
		Class:    mnemonic.ClassWorld,
		Entities: []string{"Acme Corp"},
	}); err != nil {
		t.Fatalf("WriteFact() = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM entities`); got != 3 {
		t.Errorf("%d entities, want the third that the name created", got)
	}
	if got := count(t, s,
		`SELECT count(*) FROM entities WHERE normalized_name = 'acme corp'`); got != 1 {
		t.Error("no entity holds the name that resolved onto none")
	}
}

func TestOneNameInTwoFactsCanResolveOntoTwoEntities(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	ids := pair(t, s, "acme corporation", "priya raman")

	// One write, two facts, one name in both. The fact that names Priya as
	// well reaches the entity that Priya has appeared beside, and the other
	// creates a row.
	for _, names := range [][]string{{"Acme Corp", "Priya Raman"}, {"Acme Corp"}} {
		if err := e.WriteFact(t.Context(), "tenant", mnemonic.WrittenFact{
			Text:     "Acme Corp renewed the contract",
			Class:    mnemonic.ClassWorld,
			Entities: names,
		}); err != nil {
			t.Fatalf("WriteFact() = %v", err)
		}
	}
	if got := count(t, s, `SELECT count(*) FROM entities`); got != 3 {
		t.Errorf("%d entities, want the two that were there and the one that was created", got)
	}
	if got := count(t, s,
		`SELECT count(*) FROM fact_entities WHERE entity_id = $1`, int64(ids[0])); got == 0 {
		t.Error("the fact that named Priya reaches no Acme")
	}
}

// A label is a value of a controlled vocabulary, so it links to the entity of
// its exact name. In a vocabulary that holds health and healthcare, a fact
// labelled healthcare links to an entity of healthcare, and not to the entity
// of health that the name would resolve onto.
func TestALabelLinksToTheEntityOfItsExactName(t *testing.T) {
	s := open(t)
	newEngine(t, s)

	var health store.EntityID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		ids, err := tx.CreateEntities(ctx, []store.NewEntity{
			{Name: "topic:health", Normalized: "topic:health"},
		})
		if err == nil {
			health = ids[0]
		}
		return err
	}); err != nil {
		t.Fatalf("CreateEntities() = %v", err)
	}

	var got [][]store.EntityID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		var err error
		got, err = extract.ResolveEntities(ctx, tx, []extract.EntityRefs{
			{Labels: []string{"topic:healthcare"}},
			{Labels: []string{"topic:health"}},
			// A name of the call that is the name of a label matches the
			// entity of that label, and writes no second one.
			{Names: []string{"topic:healthy"}, Labels: []string{"topic:healthy"}},
			// A label that a second fact of the call holds links to the entity
			// the first one made, and writes no second one.
			{Labels: []string{"topic:healthcare"}},
		}, time.Now().UTC())
		return err
	}); err != nil {
		t.Fatalf("ResolveEntities() = %v", err)
	}

	named := func(name string) store.EntityID {
		t.Helper()
		ids := numbers(t, s, "SELECT id FROM entities WHERE normalized_name = '"+name+"'")
		if len(ids) != 1 {
			t.Fatalf("%d entities named %s, want 1", len(ids), name)
		}
		return store.EntityID(ids[0])
	}
	if want := []store.EntityID{named("topic:healthcare")}; !slices.Equal(got[0], want) {
		t.Errorf("the fact labelled healthcare links to %v, want the entity of healthcare %v", got[0], want)
	}
	if want := []store.EntityID{health}; !slices.Equal(got[1], want) {
		t.Errorf("the fact labelled health links to %v, want the entity that was there %v", got[1], want)
	}
	if want := []store.EntityID{named("topic:healthy")}; !slices.Equal(got[2], want) {
		t.Errorf("the fact that names and labels healthy links to %v, want one entity %v", got[2], want)
	}
	if !slices.Equal(got[3], got[0]) {
		t.Errorf("the second fact labelled healthcare links to %v, want the entity of the first %v", got[3], got[0])
	}
	if n := count(t, s, `SELECT count(*) FROM entities`); n != 3 {
		t.Errorf("%d entities, want health and the two labels that were created", n)
	}
}

// The counts of the graph follow the facts that link to an entity. Removing a
// fact lowers them, a pair that no fact holds any more is gone, and an entity
// that no fact links to is gone as well, from the table and from a search.
func TestRemovingAFactLowersTheGraphAndRemovesAnEntityNoFactNames(t *testing.T) {
	s := open(t)
	newEngine(t, s)

	var bob, emily, rome store.EntityID
	var facts []store.FactID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		made, err := tx.CreateEntities(ctx, []store.NewEntity{
			{Name: "Bob", Normalized: "bob"},
			{Name: "Emily", Normalized: "emily"},
			{Name: "Rome", Normalized: "rome"},
		})
		if err != nil {
			return err
		}
		bob, emily, rome = made[0], made[1], made[2]
		facts, err = linkFacts(ctx, tx,
			[]store.EntityID{bob, emily},
			[]store.EntityID{bob, rome},
			[]store.EntityID{bob, emily},
		)
		return err
	}); err != nil {
		t.Fatalf("write the graph: %v", err)
	}
	remove := func(id store.FactID) {
		t.Helper()
		if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
			return tx.DeleteFacts(ctx, []store.FactID{id})
		}); err != nil {
			t.Fatalf("DeleteFacts() = %v", err)
		}
	}
	mentions := func(id store.EntityID) int64 {
		t.Helper()
		return count(t, s, `SELECT mentions FROM entities WHERE id = $1`, int64(id))
	}
	pairCount := func(a, b store.EntityID) int64 {
		t.Helper()
		return count(t, s, `SELECT coalesce(sum(count), 0) FROM entity_cooccurrences
			WHERE lower = $1 AND higher = $2`, int64(min(a, b)), int64(max(a, b)))
	}

	remove(facts[0])
	if got := mentions(bob); got != 2 {
		t.Errorf("Bob counts %d mentions after one of three facts went, want 2", got)
	}
	if got := pairCount(bob, emily); got != 1 {
		t.Errorf("Bob and Emily count %d facts, want the one that is left", got)
	}

	remove(facts[2])
	if got := count(t, s, `SELECT count(*) FROM entities WHERE id = $1`, int64(emily)); got != 0 {
		t.Error("Emily is still an entity, want her gone with the last fact that named her")
	}
	if got := count(t, s, `SELECT count(*) FROM entities WHERE id = $1`, int64(emily)); got != 0 {
		t.Error("the name index still holds Emily")
	}
	if got := count(t, s, `SELECT count(*) FROM entity_cooccurrences
		WHERE lower = $1 OR higher = $2`, int64(emily), int64(emily)); got != 0 {
		t.Errorf("%d pairs hold Emily, want none", got)
	}
	var degrees map[store.EntityID]int64
	var found []store.Entity
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		if degrees, err = tx.Degrees(ctx, []store.EntityID{bob}); err != nil {
			return err
		}
		found, err = tx.SearchEntities(ctx, "Emily", 10)
		return err
	}); err != nil {
		t.Fatalf("read the graph: %v", err)
	}
	if degrees[bob] != 1 {
		t.Errorf("Bob has degree %d, want the one entity he still shares a fact with", degrees[bob])
	}
	for _, e := range found {
		if e.ID == emily {
			t.Errorf("SearchEntities() returned Emily, want no entity that no fact names")
		}
	}
	if got := mentions(bob); got != 1 {
		t.Errorf("Bob counts %d mentions, want the one fact that is left", got)
	}
}

// A pair that no fact holds any more carries no name over the threshold. Acme
// and Priya shared a fact that is gone, and each is still named by a fact of
// its own, so "Acme Corp" beside Priya scores on name similarity and recency
// alone and becomes an entity of its own. With the pair still there, the same
// write resolves onto Acme: see TestCoOccurrenceResolvesANameThatSimilarityLeavesShort.
func TestAPairOfARemovedFactResolvesNoName(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)

	var acme store.EntityID
	var shared store.FactID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		made, err := tx.CreateEntities(ctx, []store.NewEntity{
			{Name: "acme corporation", Normalized: "acme corporation"},
			{Name: "priya raman", Normalized: "priya raman"},
		})
		if err != nil {
			return err
		}
		acme = made[0]
		facts, err := linkFacts(ctx, tx, made, made[:1], made[1:])
		if err != nil {
			return err
		}
		shared = facts[0]
		return nil
	}); err != nil {
		t.Fatalf("write the graph: %v", err)
	}
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		return tx.DeleteFacts(ctx, []store.FactID{shared})
	}); err != nil {
		t.Fatalf("DeleteFacts() = %v", err)
	}

	if err := e.WriteFact(t.Context(), "tenant", mnemonic.WrittenFact{
		Text:     "Acme Corp renewed the contract",
		Class:    mnemonic.ClassWorld,
		Entities: []string{"Acme Corp", "Priya Raman"},
	}); err != nil {
		t.Fatalf("WriteFact() = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM entities WHERE normalized_name = 'acme corp'`); got != 1 {
		t.Error("no entity holds Acme Corp, want the name to resolve onto none")
	}
	if got := count(t, s, `SELECT mentions FROM entities WHERE id = $1`, int64(acme)); got != 1 {
		t.Errorf("Acme Corporation counts %d mentions, want only its own fact", got)
	}
}

// A search returns the entities best first, as the index ranked them, and not
// in the order they were written. An entity written first whose name holds the
// query as one word of several ranks below the entity whose name is the query.
func TestSearchEntitiesReturnsTheBestMatchFirst(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		_, err := tx.CreateEntities(ctx, []store.NewEntity{
			{Name: "Bobbi Jo Fitzgerald", Normalized: "bobbi jo fitzgerald"},
			{Name: "Bob", Normalized: "bob"},
		})
		return err
	}); err != nil {
		t.Fatalf("CreateEntities() = %v", err)
	}

	found, err := e.SearchEntities(t.Context(), "tenant", "Bob", 10)
	if err != nil {
		t.Fatalf("SearchEntities() = %v", err)
	}
	if len(found) == 0 || found[0].Name != "Bob" {
		names := make([]string, len(found))
		for i, f := range found {
			names[i] = f.Name
		}
		t.Errorf("SearchEntities() = %v, want Bob first", names)
	}
}

func TestEntityReadsOneAndReportsAnIdentityThatIsNotThere(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	ids := pair(t, s, "acme corporation", "priya raman")

	got, err := e.Entity(t.Context(), "tenant", mnemonic.EntityID(ids[0]))
	if err != nil {
		t.Fatalf("Entity() = %v", err)
	}
	if got.Name != "acme corporation" || got.Mentions != 1 {
		t.Errorf("Entity() = %+v, want the entity that one fact named", got)
	}
	if got.FirstSeen.IsZero() || got.LastSeen.IsZero() {
		t.Errorf("Entity() = %+v, want the times a mention set", got)
	}
	if _, err := e.Entity(t.Context(), "tenant", mnemonic.EntityID(ids[1]+1000)); !errors.Is(err, mnemonic.ErrNotFound) {
		t.Errorf("an identity that is not there returned %v, want ErrNotFound", err)
	}
	if _, err := e.Entity(t.Context(), "other", mnemonic.EntityID(ids[0])); !errors.Is(err, mnemonic.ErrNotFound) {
		t.Errorf("an entity of another partition returned %v, want ErrNotFound", err)
	}
}

func TestSearchEntitiesFindsANameToWriteAFactAgainst(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	pair(t, s, "acme corporation", "priya raman")

	got, err := e.SearchEntities(t.Context(), "tenant", "Acme Corp", 10)
	if err != nil {
		t.Fatalf("SearchEntities() = %v", err)
	}
	if len(got) != 1 || got[0].Name != "acme corporation" {
		t.Errorf("SearchEntities() = %v, want Acme Corporation", got)
	}
	none, err := e.SearchEntities(t.Context(), "tenant", "zzzz", 10)
	if err != nil {
		t.Fatalf("SearchEntities() = %v", err)
	}
	if len(none) != 0 {
		t.Errorf("a query that matches no name returned %v", none)
	}
	if got, err := e.SearchEntities(t.Context(), "tenant", "Acme Corp", 0); err != nil || got != nil {
		t.Errorf("a limit of none returned %v, %v", got, err)
	}
}

func TestAWrittenFactCountsTheEntitiesItNames(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	at := time.Now().UTC()

	// Two facts, in two writes, that name the same two things. Each fact
	// counts one time.
	for range 2 {
		if err := e.WriteFact(t.Context(), "tenant", mnemonic.WrittenFact{
			Text:       "Priya Raman leads the Acme Corporation account",
			Class:      mnemonic.ClassWorld,
			ObservedAt: at,
			Entities:   []string{"Priya Raman", "Acme Corporation"},
		}); err != nil {
			t.Fatalf("WriteFact() = %v", err)
		}
	}

	if got := count(t, s, `SELECT count(*) FROM entities`); got != 2 {
		t.Errorf("%d entities, want the two the facts named", got)
	}
	if got := count(t, s, `SELECT min(mentions) FROM entities`); got != 2 {
		t.Errorf("an entity counts %d mentions, want the two facts that named it", got)
	}
	if got := count(t, s, `SELECT count FROM entity_cooccurrences`); got != 2 {
		t.Errorf("the pair counts %d, want the two facts that named both", got)
	}
	var found []store.Entity
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		found, err = tx.EntitiesByName(ctx, []string{"priya raman"})
		return err
	}); err != nil {
		t.Fatalf("EntitiesByName() = %v", err)
	}
	if len(found) != 1 || !found[0].FirstSeen.Equal(at) {
		t.Errorf("the entity was first seen %v, want the time of the fact %v", found, at)
	}
}

// An identity an application names is written into the entity graph as it is,
// so WriteFact refuses one that is not an entity of the partition. Writing it
// would raise the mentions of another partition's entity and pair it with this
// partition's entities, which that partition's next resolution reads back.
func TestWriteFactRefusesAnEntityOfAnotherPartition(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	ctx := t.Context()

	// A written fact needs a scope to hold it, and a new partition holds none.
	for _, p := range []mnemonic.Partition{"alice", "bravo"} {
		if err := e.CreatePartition(ctx, p); err != nil {
			t.Fatalf("CreatePartition(%q) = %v", p, err)
		}
		if _, err := e.CreateScope(ctx, p, mnemonic.ScopeCreateInput{
			Name: "All", Kind: mnemonic.ScopeUnsliced,
			Key: allScopeKey, Value: allScopeValue,
		}); err != nil {
			t.Fatalf("CreateScope(%q) = %v", p, err)
		}
	}

	write := func(p mnemonic.Partition, f mnemonic.WrittenFact) error {
		f.Class = mnemonic.ClassWorld
		return e.WriteFact(ctx, p, f)
	}
	if err := write("alice", mnemonic.WrittenFact{
		Text: "Alice ships on Friday", Entities: []string{"Alice"},
	}); err != nil {
		t.Fatalf("WriteFact() in alice = %v", err)
	}
	if err := write("bravo", mnemonic.WrittenFact{
		Text: "Bravo ships on Monday", Entities: []string{"Bravo"},
	}); err != nil {
		t.Fatalf("WriteFact() in bravo = %v", err)
	}
	alice := numbers(t, s, `SELECT e.id FROM entities e JOIN partitions p ON p.id = e.partition_id
		WHERE p.key = 'alice' AND e.normalized_name = 'alice'`)
	if len(alice) != 1 {
		t.Fatalf("%d entities named alice in alice, want one", len(alice))
	}
	mentions := `SELECT mentions FROM entities WHERE id = $1`
	before := count(t, s, mentions, alice[0])
	pairs := count(t, s, `SELECT count(*) FROM entity_cooccurrences`)
	facts := count(t, s, `SELECT count(*) FROM facts`)

	// Bravo names alice's entity by identity, beside a name of its own.
	err := write("bravo", mnemonic.WrittenFact{
		Text:      "Bravo met Alice",
		Entities:  []string{"Bravo"},
		EntityIDs: []mnemonic.EntityID{mnemonic.EntityID(store.EntityID(alice[0]))},
	})
	if !errors.Is(err, mnemonic.ErrNotFound) {
		t.Fatalf("WriteFact() with an entity of another partition = %v, want ErrNotFound", err)
	}
	if got := count(t, s, mentions, alice[0]); got != before {
		t.Errorf("alice's entity counts %d mentions, want the %d it had", got, before)
	}
	if got := count(t, s, `SELECT count(*) FROM entity_cooccurrences`); got != pairs {
		t.Errorf("%d co-occurring pairs, want the %d there were", got, pairs)
	}
	if got := count(t, s, `SELECT count(*) FROM facts`); got != facts {
		t.Errorf("%d facts, want the %d there were: the write is refused whole", got, facts)
	}

	// The same identity is accepted in its own partition, and named twice.
	if err := write("alice", mnemonic.WrittenFact{
		Text:      "Alice shipped",
		EntityIDs: []mnemonic.EntityID{mnemonic.EntityID(store.EntityID(alice[0])), mnemonic.EntityID(store.EntityID(alice[0]))},
	}); err != nil {
		t.Errorf("WriteFact() with an entity of its own partition = %v, want nil", err)
	}
}

// A link counts the entity and the pairs it forms, and neither the count nor
// the reads of the graph name a partition. A caller of the store that links a
// fact to another partition's entity is refused before anything is written.
func TestPutFactsRefusesAnEntityOfAnotherPartition(t *testing.T) {
	s := open(t)
	ctx := t.Context()

	entityIn := func(p store.Partition, name string) store.EntityID {
		var id store.EntityID
		if err := s.Write(ctx, p, func(ctx context.Context, tx store.WriteTx) error {
			if err := tx.CreatePartition(ctx); err != nil {
				return err
			}
			made, err := tx.CreateEntities(ctx, []store.NewEntity{{Name: name, Normalized: name}})
			if err != nil {
				return err
			}
			id = made[0]
			return nil
		}); err != nil {
			t.Fatalf("create %s in %s: %v", name, p, err)
		}
		return id
	}
	alice := entityIn("alice", "alice")
	bravo := entityIn("bravo", "bravo")
	mentions := `SELECT mentions FROM entities WHERE id = $1`

	err := s.Write(ctx, "bravo", func(ctx context.Context, tx store.WriteTx) error {
		_, err := linkFacts(ctx, tx, []store.EntityID{bravo, alice})
		return err
	})
	if !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("PutFacts() with an entity of another partition = %v, want ErrNotFound", err)
	}
	if got := count(t, s, mentions, int64(alice)); got != 0 {
		t.Errorf("alice's entity counts %d mentions, want none", got)
	}
	if got := count(t, s, `SELECT count(*) FROM facts`); got != 0 {
		t.Errorf("%d facts, want none: the write is refused whole", got)
	}
	if got := count(t, s, `SELECT count(*) FROM entity_cooccurrences`); got != 0 {
		t.Errorf("%d co-occurring pairs, want none", got)
	}

	// A fact that links to the partition's own entities is written.
	if err := s.Write(ctx, "bravo", func(ctx context.Context, tx store.WriteTx) error {
		_, err := linkFacts(ctx, tx, []store.EntityID{bravo})
		return err
	}); err != nil {
		t.Errorf("PutFacts() with an entity of its own partition = %v, want nil", err)
	}
	if got := count(t, s, mentions, int64(bravo)); got != 1 {
		t.Errorf("bravo's entity counts %d mentions, want the one fact", got)
	}
}

// The graph reads check the entities they start from against the partition.
// A pair holds two entities of one partition, so the entities an entity of
// this partition is paired with are of this partition as well.
func TestTheEntityGraphReadsNothingOfAnotherPartition(t *testing.T) {
	s := open(t)
	ctx := t.Context()

	var alice, ada store.EntityID
	if err := s.Write(ctx, "alice", func(ctx context.Context, tx store.WriteTx) error {
		if err := tx.CreatePartition(ctx); err != nil {
			return err
		}
		made, err := tx.CreateEntities(ctx, []store.NewEntity{
			{Name: "alice", Normalized: "alice"},
			{Name: "ada", Normalized: "ada"},
		})
		if err != nil {
			return err
		}
		alice, ada = made[0], made[1]
		_, err = linkFacts(ctx, tx, []store.EntityID{alice, ada})
		return err
	}); err != nil {
		t.Fatalf("write the graph of alice: %v", err)
	}
	if err := s.Write(ctx, "bravo", func(ctx context.Context, tx store.WriteTx) error {
		return tx.CreatePartition(ctx)
	}); err != nil {
		t.Fatalf("create bravo: %v", err)
	}

	read := func(p store.Partition) (degrees, pairs map[store.EntityID]int64) {
		t.Helper()
		if err := s.Read(ctx, p, func(ctx context.Context, tx store.ReadTx) error {
			var err error
			if degrees, err = tx.Degrees(ctx, []store.EntityID{alice, ada}); err != nil {
				return err
			}
			pairs, err = tx.CoOccurrences(ctx, alice, []store.EntityID{ada})
			return err
		}); err != nil {
			t.Fatalf("read the graph in %s: %v", p, err)
		}
		return degrees, pairs
	}

	if degrees, pairs := read("bravo"); len(degrees) != 0 || len(pairs) != 0 {
		t.Errorf("bravo read degrees %v and pairs %v of alice's entities, want none", degrees, pairs)
	}
	degrees, pairs := read("alice")
	if degrees[alice] != 1 || degrees[ada] != 1 {
		t.Errorf("alice read degrees %v, want one for each of its two entities", degrees)
	}
	if pairs[ada] != 1 {
		t.Errorf("alice read pairs %v, want the one between its entities", pairs)
	}
}
