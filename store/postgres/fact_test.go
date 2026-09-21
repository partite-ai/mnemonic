package postgres

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/partite-ai/mnemonic/store"
)

// factPartition writes a document and returns the chunk to hang facts on, with
// the scope pass that produced them.
func factPartition(t *testing.T, s *Store) (store.ChunkID, store.ScopePass) {
	t.Helper()
	var chunk store.ChunkID
	var pass store.ScopePass
	var document store.DocumentID
	// A new partition has no scope, so the one these tests read is written
	// here: unsliced, over everything, tagging scope:all.
	pass = store.ScopePass{Scope: partitionWithScope(t, s, "tenant"), Value: allScopeValue}
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		id, err := tx.PutDocument(ctx, store.DocumentInput{Time: time.Now()})
		if err != nil {
			return err
		}
		document = id
		return tx.PutChunks(ctx, id, nil, func(yield func(store.ChunkInput) bool) {
			yield(store.ChunkInput{Text: "Bob moved to San Francisco in March.", Tokens: 12})
		})
	}); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if held := chunksOfDocument(t, s, document); len(held) > 0 {
		chunk = held[0].ID
	}
	return chunk, pass
}

func TestPutFactsWritesEveryPartOfAFact(t *testing.T) {
	s := open(t)
	chunk, pass := factPartition(t, s)
	observed := time.Date(2024, 3, 15, 12, 0, 0, 0, time.UTC)
	start := time.Date(2015, 3, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2015, 3, 31, 23, 59, 59, 0, time.UTC)

	var ids []store.FactID
	var bob store.EntityID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		made, err := tx.CreateEntities(ctx, []store.NewEntity{{Name: "Bob", Normalized: "bob"}})
		if err != nil {
			return err
		}
		bob = made[0]
		ids, err = putFacts(ctx, tx, chunk, pass.Scope, []store.FactInput{
			{
				Text:       "Bob moved to San Francisco | When: March 2015 | Who: Bob",
				Class:      store.ClassWorld,
				Origin:     store.OriginInferred,
				ObservedAt: observed,
				Period:     store.TimeRange{Start: start, End: end},
				Tags:       []store.Tag{{Key: allScopeKey, Value: allScopeValue}},
				Entities:   []store.EntityID{bob},
			},
			{
				Text:       "Bob lives in San Francisco",
				Class:      store.ClassWorld,
				Origin:     store.OriginInferred,
				ObservedAt: observed,
			},
		})
		return err
	}); err != nil {
		t.Fatalf("PutFacts() = %v", err)
	}
	if len(ids) != 2 {
		t.Fatalf("PutFacts() returned %d identities, want 2", len(ids))
	}

	var got []store.Fact
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		got, err = tx.Facts(ctx, ids)
		return err
	}); err != nil {
		t.Fatalf("Facts() = %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("read %d facts, want 2", len(got))
	}

	f := got[0]
	if f.Text != "Bob moved to San Francisco | When: March 2015 | Who: Bob" {
		t.Errorf("text = %q", f.Text)
	}
	if f.Class != store.ClassWorld || f.Origin != store.OriginInferred {
		t.Errorf("class = %q, origin = %q", f.Class, f.Origin)
	}
	if !f.ObservedAt.Equal(observed) {
		t.Errorf("observed at %v, want %v", f.ObservedAt, observed)
	}
	if !f.Period.Start.Equal(start) || !f.Period.End.Equal(end) {
		t.Errorf("period = %v..%v, want %v..%v", f.Period.Start, f.Period.End, start, end)
	}
	if f.Chunk != chunk || f.Scope != pass.Scope {
		t.Errorf("chunk = %d scope = %s, want %d and %s", f.Chunk, f.Scope, chunk, pass.Scope)
	}
	if !slices.Equal(f.Entities, []store.EntityID{bob}) {
		t.Errorf("entities = %v, want %v", f.Entities, []store.EntityID{bob})
	}
	if len(f.Tags) != 1 || f.Tags[0].Key != allScopeKey {
		t.Errorf("tags = %v, want the scope tag", f.Tags)
	}
}

func TestAFactWithNoPeriodReadsBackWithNone(t *testing.T) {
	s := open(t)
	chunk, pass := factPartition(t, s)

	var ids []store.FactID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		var err error
		ids, err = putFacts(ctx, tx, chunk, pass.Scope, []store.FactInput{{
			Text:       "Bob speaks Portuguese",
			Class:      store.ClassWorld,
			Origin:     store.OriginInferred,
			ObservedAt: time.Now(),
		}})
		return err
	}); err != nil {
		t.Fatalf("PutFacts() = %v", err)
	}
	var got []store.Fact
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		got, err = tx.Facts(ctx, ids)
		return err
	}); err != nil {
		t.Fatalf("Facts() = %v", err)
	}
	if !got[0].Period.Start.IsZero() || !got[0].Period.End.IsZero() {
		t.Errorf("period = %v, want none", got[0].Period)
	}
}

func TestOneNameGivesOneEntityHoweverOftenItIsCreated(t *testing.T) {
	s := open(t)
	var first, again []store.EntityID
	write := func(out *[]store.EntityID) {
		t.Helper()
		if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
			var err error
			*out, err = tx.CreateEntities(ctx, []store.NewEntity{{Name: "Bob", Normalized: "bob"}})
			return err
		}); err != nil {
			t.Fatalf("CreateEntities() = %v", err)
		}
	}
	write(&first)
	write(&again)
	if first[0] != again[0] {
		t.Errorf("one name made entities %d and %d, want one row", first[0], again[0])
	}

	var found []store.Entity
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		found, err = tx.EntitiesByName(ctx, []string{"bob"})
		return err
	}); err != nil {
		t.Fatalf("EntitiesByName() = %v", err)
	}
	if len(found) != 1 || found[0].ID != first[0] || found[0].Name != "Bob" {
		t.Errorf("EntitiesByName() = %v, want the one row that holds Bob", found)
	}
}

// The links of a fact count each entity and each pair one time for the fact.
func TestTheLinksOfAFactCountEachEntityAndEachPairOneTime(t *testing.T) {
	s := open(t)
	at := time.Date(2024, 3, 15, 12, 0, 0, 0, time.UTC)

	var ids []store.EntityID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		var err error
		if ids, err = tx.CreateEntities(ctx, []store.NewEntity{
			{Name: "Bob", Normalized: "bob"},
			{Name: "Emily", Normalized: "emily"},
			{Name: "Rome", Normalized: "rome"},
		}); err != nil {
			return err
		}
		// Bob is named twice on one fact, which counts one time.
		_, err = tx.PutFacts(ctx, store.Scope{}, []store.FactInput{
			{Text: "Bob met Emily", Class: store.ClassWorld, Origin: store.OriginStated,
				ObservedAt: at, Entities: []store.EntityID{ids[0], ids[1], ids[0]}},
			{Text: "Bob went to Rome", Class: store.ClassWorld, Origin: store.OriginStated,
				ObservedAt: at.Add(time.Hour), Entities: []store.EntityID{ids[0], ids[2]}},
		})
		return err
	}); err != nil {
		t.Fatalf("PutFacts() = %v", err)
	}

	var got []store.Entity
	var pairs map[store.EntityID]int64
	var degrees map[store.EntityID]int64
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		if got, err = tx.Entities(ctx, ids); err != nil {
			return err
		}
		if pairs, err = tx.CoOccurrences(ctx, ids[0], []store.EntityID{ids[1], ids[2]}); err != nil {
			return err
		}
		degrees, err = tx.Degrees(ctx, ids)
		return err
	}); err != nil {
		t.Fatalf("read: %v", err)
	}

	want := map[string]int64{"Bob": 2, "Emily": 1, "Rome": 1}
	for _, e := range got {
		if e.Mentions != want[e.Name] {
			t.Errorf("%s has %d mentions, want %d", e.Name, e.Mentions, want[e.Name])
		}
	}
	if pairs[ids[1]] != 1 || pairs[ids[2]] != 1 {
		t.Errorf("pairs of Bob = %v, want one each with Emily and Rome", pairs)
	}
	if degrees[ids[0]] != 2 {
		t.Errorf("Bob has degree %d, want 2", degrees[ids[0]])
	}
	if degrees[ids[1]] != 1 {
		t.Errorf("Emily has degree %d, want 1", degrees[ids[1]])
	}
}

func TestAPairCountsTheSameWhicheverOrderItIsNamedIn(t *testing.T) {
	s := open(t)
	at := time.Now()
	var ids []store.EntityID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		var err error
		if ids, err = tx.CreateEntities(ctx, []store.NewEntity{
			{Name: "Bob", Normalized: "bob"},
			{Name: "Emily", Normalized: "emily"},
		}); err != nil {
			return err
		}
		_, err = tx.PutFacts(ctx, store.Scope{}, []store.FactInput{
			{Text: "Bob met Emily", Class: store.ClassWorld, Origin: store.OriginStated,
				ObservedAt: at, Entities: []store.EntityID{ids[0], ids[1]}},
			{Text: "Emily met Bob", Class: store.ClassWorld, Origin: store.OriginStated,
				ObservedAt: at, Entities: []store.EntityID{ids[1], ids[0]}},
		})
		return err
	}); err != nil {
		t.Fatalf("PutFacts() = %v", err)
	}
	if got := count(t, s, "SELECT count(*) FROM entity_cooccurrences"); got != 1 {
		t.Errorf("%d rows for one pair, want 1", got)
	}
	if got := count(t, s, "SELECT count FROM entity_cooccurrences"); got != 2 {
		t.Errorf("the pair counts %d, want 2", got)
	}
}

func TestEntityCandidatesFindsNamesThatShareTrigrams(t *testing.T) {
	s := open(t)
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		_, err := tx.CreateEntities(ctx, []store.NewEntity{
			{Name: "Priya Raman", Normalized: "priya raman"},
			{Name: "Acme Corporation", Normalized: "acme corporation"},
			{Name: "Kubernetes", Normalized: "kubernetes"},
		})
		return err
	}); err != nil {
		t.Fatalf("CreateEntities() = %v", err)
	}

	find := func(name string) []string {
		t.Helper()
		var got []store.Entity
		if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
			var err error
			got, err = tx.EntityCandidates(ctx, name, 200)
			return err
		}); err != nil {
			t.Fatalf("EntityCandidates() = %v", err)
		}
		names := make([]string, len(got))
		for i, e := range got {
			names[i] = e.Name
		}
		return names
	}

	if got := find("Priya Ramen"); !slices.Contains(got, "Priya Raman") {
		t.Errorf("a near spelling found %v, want Priya Raman among them", got)
	}
	if got := find("Acme Corp"); !slices.Contains(got, "Acme Corporation") {
		t.Errorf("an abbreviation found %v, want Acme Corporation among them", got)
	}
	if got := find("Kubernetes"); !slices.Contains(got, "Kubernetes") {
		t.Errorf("an exact name found %v", got)
	}
	if got := find("zzzz"); len(got) != 0 {
		t.Errorf("a name that shares nothing found %v, want none", got)
	}
}

func TestAProbeStaysInsideItsPartition(t *testing.T) {
	s := open(t)
	for _, p := range []store.Partition{"one", "two"} {
		if err := s.Write(t.Context(), p, func(ctx context.Context, tx store.WriteTx) error {
			_, err := tx.CreateEntities(ctx, []store.NewEntity{
				{Name: "Priya Raman", Normalized: "priya raman"},
			})
			return err
		}); err != nil {
			t.Fatalf("CreateEntities() = %v", err)
		}
	}
	var got []store.Entity
	if err := s.Read(t.Context(), "one", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		got, err = tx.EntityCandidates(ctx, "Priya Raman", 200)
		return err
	}); err != nil {
		t.Fatalf("EntityCandidates() = %v", err)
	}
	if len(got) != 1 {
		t.Errorf("found %d entities, want the one of this partition", len(got))
	}
}

// putFacts writes the facts of one chunk for one scope, in the way that
// extraction does: each fact names the chunk it came from.
func putFacts(ctx context.Context, tx store.WriteTx, chunk store.ChunkID, scope store.ScopeID, in []store.FactInput) ([]store.FactID, error) {
	for i := range in {
		in[i].Chunk = chunk
	}
	return tx.PutFacts(ctx, scopeNamed(scope), in)
}

// scopeNamed is the scope for an ID, as a test declared it. A scope is a
// value now, and the store writes the tag it applies from that value.
func scopeNamed(id store.ScopeID) store.Scope {
	for _, s := range scopesOf("tenant") {
		if store.ScopeID(s.ID) == id {
			return store.Scope{
				ID:    id,
				Kind:  store.ScopeKind(s.Kind),
				Key:   s.Key,
				Value: s.Value,
				Match: s.Match,
			}
		}
	}
	return store.Scope{ID: id}
}

// Facts read together each hold their own entities, and an observation over
// them is indexed with the entities of every fact under it.
func TestFactsReadTogetherHoldTheirOwnEntities(t *testing.T) {
	s := open(t)
	chunk, pass := factPartition(t, s)
	var people []store.EntityID
	var ids []store.FactID
	var observation store.ObservationID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		var err error
		people, err = tx.CreateEntities(ctx, []store.NewEntity{
			{Name: "Bob", Normalized: "bob"},
			{Name: "Alice", Normalized: "alice"},
			{Name: "Lisbon", Normalized: "lisbon"},
		})
		if err != nil {
			return err
		}
		in := func(text string, entities ...store.EntityID) store.FactInput {
			return store.FactInput{
				Text: text, Class: store.ClassWorld, Origin: store.OriginStated,
				ObservedAt: time.Now(), Tags: []store.Tag{{Key: allTag.Key, Value: allTag.Value}}, Tokens: 4,
				Entities: entities,
			}
		}
		ids, err = putFacts(ctx, tx, chunk, pass.Scope, []store.FactInput{
			in("He moved there", people[0], people[2]),
			in("She stayed", people[1]),
			in("It rained"),
		})
		if err != nil {
			return err
		}
		observation, err = tx.CreateObservation(ctx, store.ObservationCreate{
			Scope: pass.Scope, ScopeTag: allTag, Class: store.ClassWorld,
			Topic: "moves", Text: "One moved and one stayed.", Facts: ids[:2], Tokens: 6,
		})
		return err
	}); err != nil {
		t.Fatalf("write the facts: %v", err)
	}

	var got []store.Fact
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		got, err = tx.Facts(ctx, ids)
		return err
	}); err != nil {
		t.Fatalf("Facts() = %v", err)
	}
	want := map[store.FactID][]store.EntityID{
		ids[0]: {people[0], people[2]},
		ids[1]: {people[1]},
		ids[2]: nil,
	}
	if len(got) != 3 {
		t.Fatalf("Facts() = %d facts, want 3", len(got))
	}
	for _, f := range got {
		if !slices.Equal(f.Entities, want[f.ID]) {
			t.Errorf("fact %d holds entities %v, want %v", f.ID, f.Entities, want[f.ID])
		}
	}

	row := count(t, s, `SELECT id FROM memory_search WHERE observation_id = $1`, int64(observation))
	for _, match := range []string{
		fmt.Sprintf("'e%d':B", people[1]),
		fmt.Sprintf("'e%d':B", people[2]),
		"'alice':A",
		"'lisbon':A",
	} {
		if n := count(t, s, `SELECT count(*) FROM memory_search WHERE (setweight(to_tsvector('mnemonic', body), 'A') || setweight(to_tsvector('mnemonic', links), 'B')) @@ CAST($1 AS tsquery) AND id = $2`, match, row); n != 1 {
			t.Errorf("the index of the observation does not match %q", match)
		}
	}
}

// Facts written together are each indexed with the names of the entities they
// link to, so a search over words finds a fact whose text does not say the
// name.
func TestFactsWrittenTogetherAreFoundByTheNamesOfTheirEntities(t *testing.T) {
	s := open(t)
	chunk, pass := factPartition(t, s)
	var ids []store.FactID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		people, err := tx.CreateEntities(ctx, []store.NewEntity{
			{Name: "Bob", Normalized: "bob"},
			{Name: "Alice", Normalized: "alice"},
			{Name: "Lisbon", Normalized: "lisbon"},
		})
		if err != nil {
			return err
		}
		in := func(text string, entities ...store.EntityID) store.FactInput {
			return store.FactInput{
				Text: text, Class: store.ClassWorld, Origin: store.OriginStated,
				ObservedAt: time.Now(), Tags: []store.Tag{{Key: allTag.Key, Value: allTag.Value}}, Tokens: 4,
				Entities: entities,
			}
		}
		ids, err = putFacts(ctx, tx, chunk, pass.Scope, []store.FactInput{
			in("He moved there", people[0], people[2]),
			in("She stayed", people[1]),
			in("It rained"),
		})
		return err
	}); err != nil {
		t.Fatalf("write the facts: %v", err)
	}

	for _, c := range []struct {
		search string
		want   []store.FactID
	}{
		{"Lisbon", ids[:1]},
		{"Alice", ids[1:2]},
		{"rained", ids[2:]},
	} {
		var got []store.FactID
		if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
			var search store.FactSearch
			search.Search = c.search
			held, err := tx.ListFacts(ctx, search)
			for _, f := range held.Records {
				got = append(got, f.ID)
			}
			return err
		}); err != nil {
			t.Fatalf("ListFacts() = %v", err)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("a search for %q found %v, want %v", c.search, got, c.want)
		}
	}
}

// One call marks every fact it names, and a fact that is merged already keeps
// the fact that replaced it first.
func TestMarkMergedMarksEachFactOneTime(t *testing.T) {
	s := open(t)
	facts, _ := consolidated(t, s, "Bob moved", "Bob moved to Lisbon", "Bob moved to Lisbon in March")
	merge := func(marks ...store.FactMerge) {
		t.Helper()
		if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
			return tx.MarkMerged(ctx, marks)
		}); err != nil {
			t.Fatalf("MarkMerged() = %v", err)
		}
	}

	merge(
		store.FactMerge{Fact: facts[0], Into: facts[2], Reason: "the fuller one"},
		store.FactMerge{Fact: facts[1], Into: facts[2], Reason: "the fuller one"},
	)
	merge(store.FactMerge{Fact: facts[0], Into: facts[1], Reason: "a second call"})

	for _, id := range facts[:2] {
		if state, into := factState(t, s, id); state != store.FactMerged || into != facts[2] {
			t.Errorf("fact %d is %s into %d, want merged into %d", id, state, into, facts[2])
		}
	}
	if state, _ := factState(t, s, facts[2]); state != store.FactActive {
		t.Errorf("the fact that replaces the others is %s, want active", state)
	}
}
