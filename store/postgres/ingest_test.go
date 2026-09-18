package postgres

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/partite-ai/mnemonic"
	"github.com/partite-ai/mnemonic/provider/model"
	"github.com/partite-ai/optional"

	"github.com/partite-ai/mnemonic/store"
)

// The tag that the unsliced scope of newEngine applies to what it produces.
const (
	allScopeKey   = "scope"
	allScopeValue = "all"
)

// newEngine returns an engine over the store that takes no work. Nothing
// claims work yet, so the tests here write the queue and read it back.
//
// It creates the tenant partition and the one unsliced scope that most tests
// here read, which takes every document and tags what it produces scope:all.
func newEngine(t *testing.T, s *Store, opts ...mnemonic.Option) *mnemonic.Engine {
	t.Helper()
	e, err := mnemonic.New(s, append(opts, mnemonic.WithoutWork())...)
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	t.Cleanup(func() { e.Close(false) })
	prepare(t, e)
	return e
}

// newBareEngine returns an engine over a store that holds no partition, for a
// test that reads or writes the partitions itself.
func newBareEngine(t *testing.T, s *Store, opts ...mnemonic.Option) *mnemonic.Engine {
	t.Helper()
	e, err := mnemonic.New(s, append(opts, mnemonic.WithoutWork())...)
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	t.Cleanup(func() { e.Close(false) })
	return e
}

// prepare creates the tenant partition and its unsliced scope on an engine that
// a test built for itself. It passes over what is there already, so a test that
// builds a second engine over one store calls it too.
func prepare(t *testing.T, e *mnemonic.Engine) {
	t.Helper()
	prepareIn(t, e, "tenant")
}

// prepareIn does the same for the partition named.
func prepareIn(t *testing.T, e *mnemonic.Engine, p mnemonic.Partition) {
	t.Helper()
	err := e.CreatePartition(t.Context(), p)
	if err != nil && !errors.Is(err, mnemonic.ErrPartitionExists) {
		t.Fatalf("CreatePartition(%q) = %v", p, err)
	}
	_, err = e.CreateScope(t.Context(), p, mnemonic.ScopeCreateInput{
		Name:  "All",
		Kind:  mnemonic.ScopeUnsliced,
		Key:   allScopeKey,
		Value: allScopeValue,
	})
	if err != nil && !errors.Is(err, mnemonic.ErrDuplicateScopeKey) {
		t.Fatalf("CreateScope() = %v", err)
	}
}

// count runs a query that returns one number.
func count(t *testing.T, s *Store, query string, args ...any) int64 {
	t.Helper()
	var n int64
	err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		for row, err := range tx.(*readTx).conn.Query(ctx, query, args...) {
			if err != nil {
				return err
			}
			if err := row.Scan(&n); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("query %q: %v", query, err)
	}
	return n
}

func TestIngestWritesThroughToSQLite(t *testing.T) {
	s := open(t)
	m := newEngine(t, s)

	id, err := m.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{
		ExternalID: "turn-1",
		Tags:       []mnemonic.Tag{{Key: "user", Value: "bob"}},
	}, strings.NewReader("Bob moved to San Francisco in March."))
	if err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	if id == 0 {
		t.Error("Ingest() returned no identity")
	}

	if got := count(t, s, `SELECT count(*) FROM documents WHERE external_id = 'turn-1'`); got != 1 {
		t.Errorf("documents = %d, want 1", got)
	}
	if got := count(t, s, `SELECT count(*) FROM document_tags`); got != 1 {
		t.Errorf("document tags = %d, want 1", got)
	}
	if got := count(t, s, `SELECT count(*) FROM chunks`); got != 1 {
		t.Errorf("chunks = %d, want 1", got)
	}
	// The unsliced scope leaves the chunk waiting for extraction, and the
	// default indexing asks for an embedding.
	if got := count(t, s, `SELECT count(*) FROM pending_extraction`); got != 1 {
		t.Errorf("chunks that wait for extraction = %d, want 1", got)
	}
	if got := count(t, s, `SELECT count(*) FROM jobs WHERE type = 'embed'`); got != 1 {
		t.Errorf("embedding jobs = %d, want 1", got)
	}
	// Extraction is planned when a process asks for work, so the ingest writes
	// no job for it.
	if got := count(t, s, `SELECT count(*) FROM jobs`); got != 1 {
		t.Errorf("jobs = %d, want the embedding alone", got)
	}
	// A match reads the index itself.
	if got := count(t, s, `SELECT count(*) FROM memory_search
		WHERE (setweight(to_tsvector('mnemonic', body), 'A') || setweight(to_tsvector('mnemonic', links), 'B')) @@ to_tsquery('simple', '''francisco'':A') AND kind = 'chunk'`); got != 1 {
		t.Errorf("chunks found by text = %d, want 1", got)
	}
}

func TestIngestOfALongDocumentWritesTheWorkOfEachChunk(t *testing.T) {
	s := open(t)
	m := newEngine(t, s, mnemonic.WithChunkBudget(30))
	if _, err := m.CreateScope(t.Context(), "tenant", mnemonic.ScopeCreateInput{Key: "user", Name: "The user"}); err != nil {
		t.Fatalf("CreateScope() = %v", err)
	}

	if _, err := m.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{
		Tags: []mnemonic.Tag{{Key: "user", Value: "bob"}},
	}, strings.NewReader(strings.Repeat("word ", 100))); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	chunks := count(t, s, `SELECT count(*) FROM chunks`)
	if chunks < 5 {
		t.Fatalf("chunks = %d, want several", chunks)
	}
	if got := count(t, s, `SELECT count(DISTINCT j.subject_id) FROM jobs j
		JOIN chunks c ON c.id = j.subject_id
		WHERE j.type = 'embed' AND j.subject_type = 'chunk'`); got != chunks {
		t.Errorf("chunks with an embedding job = %d, want %d", got, chunks)
	}
	if got := count(t, s, `SELECT count(*) FROM jobs`); got != chunks {
		t.Errorf("jobs = %d, want %d: one embedding for each chunk", got, chunks)
	}
	// Every chunk waits for the unsliced scope and for the user scope.
	if got := count(t, s, `SELECT count(*) FROM pending_extraction p
		JOIN chunks c ON c.id = p.chunk_id`); got != 2*chunks {
		t.Errorf("rows that wait for extraction = %d, want %d: one for each chunk and scope", got, 2*chunks)
	}
}

// Ingest puts each chunk in the pending set one time for each enabled scope
// that selects the document: the unsliced scope, and every scope whose key a tag
// of the document holds, however many values the tags give that key. A key
// that declares no scope and a scope that is off select nothing.
func TestIngestPutsAChunkInThePendingSetForEachScopeThatSelectsIt(t *testing.T) {
	s := open(t)
	m := newEngine(t, s)
	scopes := make(map[string]mnemonic.ScopeID)
	for _, key := range []string{"user", "team", "project"} {
		made, err := m.CreateScope(t.Context(), "tenant", mnemonic.ScopeCreateInput{Key: key, Name: key})
		if err != nil {
			t.Fatalf("CreateScope() = %v", err)
		}
		scopes[key] = made.ID
	}
	switchScope(t, m, scopes["project"], false)
	all := allScope(t, m).ID

	waiting := func(tags ...mnemonic.Tag) []int64 {
		t.Helper()
		id, err := m.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{Tags: tags}, strings.NewReader("hello"))
		if err != nil {
			t.Fatalf("Ingest() = %v", err)
		}
		var out []int64
		if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
			for row, err := range tx.(*readTx).conn.Query(ctx, `SELECT p.scope_id FROM pending_extraction p
				JOIN chunks c ON c.id = p.chunk_id WHERE c.document_id = $1 ORDER BY p.scope_id`, int64(id)) {
				if err != nil {
					return err
				}
				var scope int64
				if err := row.Scan(&scope); err != nil {
					return err
				}
				out = append(out, scope)
			}
			return nil
		}); err != nil {
			t.Fatalf("read the pending set: %v", err)
		}
		return out
	}

	got := waiting(
		mnemonic.Tag{Key: "user", Value: "bob"},
		mnemonic.Tag{Key: "team", Value: "engineering"},
		mnemonic.Tag{Key: "team", Value: "ui"},
		mnemonic.Tag{Key: "manager", Value: "jim"},
		mnemonic.Tag{Key: "project", Value: "atlas"},
	)
	want := []int64{int64(all), int64(scopes["user"]), int64(scopes["team"])}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("the chunk waits for the scopes %v, want %v", got, want)
	}

	switchScope(t, m, all, false)
	if got := waiting(mnemonic.Tag{Key: "manager", Value: "jim"}); len(got) != 0 {
		t.Errorf("a chunk that no enabled scope selects waits for %v, want nothing", got)
	}
}

func TestIngestRefusesADuplicateExternalID(t *testing.T) {
	s := open(t)
	m := newEngine(t, s)
	doc := mnemonic.DocumentInput{ExternalID: "turn-1"}

	if _, err := m.Ingest(t.Context(), "tenant", doc, strings.NewReader("hello")); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	_, err := m.Ingest(t.Context(), "tenant", doc, strings.NewReader("hello again"))
	if !errors.Is(err, mnemonic.ErrDuplicateExternalID) {
		t.Errorf("Ingest() = %v, want ErrDuplicateExternalID", err)
	}
	if got := count(t, s, `SELECT count(*) FROM documents`); got != 1 {
		t.Errorf("documents = %d, want 1: the second ingest rolled back", got)
	}
}

func TestDocumentsWithoutAnExternalIDDoNotCollide(t *testing.T) {
	s := open(t)
	m := newEngine(t, s)
	for range 3 {
		if _, err := m.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{}, strings.NewReader("hello")); err != nil {
			t.Fatalf("Ingest() = %v", err)
		}
	}
	if got := count(t, s, `SELECT count(*) FROM documents`); got != 3 {
		t.Errorf("documents = %d, want 3", got)
	}
}

func TestIndexNoneKeepsChunksOutOfTheIndexAndStillExtracts(t *testing.T) {
	s := open(t)
	m := newEngine(t, s)

	if _, err := m.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{
		Indexing: mnemonic.IndexNone,
	}, strings.NewReader("Bob moved to San Francisco in March.")); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM chunks WHERE NOT indexed`); got != 1 {
		t.Errorf("unindexed chunks = %d, want 1", got)
	}
	if got := count(t, s, `SELECT count(*) FROM memory_search
		WHERE (setweight(to_tsvector('mnemonic', body), 'A') || setweight(to_tsvector('mnemonic', links), 'B')) @@ to_tsquery('simple', '''francisco'':A')`); got != 0 {
		t.Errorf("chunks found by text = %d, want none", got)
	}
	if got := count(t, s, `SELECT count(*) FROM jobs WHERE type = 'embed'`); got != 0 {
		t.Errorf("embedding jobs = %d, want none", got)
	}
	if got := count(t, s, `SELECT count(*) FROM pending_extraction`); got != 1 {
		t.Errorf("%d chunks wait for extraction, want 1", got)
	}
}

func TestAbsentValuesReachTheColumnsAsNull(t *testing.T) {
	s := open(t)
	m := newEngine(t, s)

	// No external identity and no speaker.
	if _, err := m.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{},
		strings.NewReader("hello")); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	for _, column := range []string{"external_id", "speaker_name", "speaker_role"} {
		if got := count(t, s, `SELECT count(*) FROM documents WHERE `+column+` IS NULL`); got != 1 {
			t.Errorf("documents with a null %s = %d, want 1", column, got)
		}
	}
	for _, column := range []string{"last_failed_at", "claimed_by"} {
		if got := count(t, s, `SELECT count(*) FROM jobs WHERE `+column+` IS NOT NULL`); got != 0 {
			t.Errorf("jobs with a %s = %d, want none", column, got)
		}
	}
}

func TestAValueThatIsGivenReachesItsColumn(t *testing.T) {
	s := open(t)
	m := newEngine(t, s)

	if _, err := m.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{
		ExternalID: "turn-1",
		Speaker:    &mnemonic.Speaker{Name: "Bob", Role: mnemonic.SpeakerExternal},
	}, strings.NewReader("hello")); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM documents
		WHERE external_id = 'turn-1' AND speaker_name = 'Bob' AND speaker_role = 'external'`); got != 1 {
		t.Errorf("documents = %d, want the one that was written", got)
	}
}

func TestEveryPartitionHoldsAGlobalScope(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	if _, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{},
		strings.NewReader("Bob moved to San Francisco.")); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	if got := count(t, s, "SELECT count(*) FROM scopes WHERE key = $1", allScopeKey); got != 1 {
		t.Errorf("%d unsliced scopes, want 1", got)
	}
	if got := count(t, s, "SELECT count(*) FROM pending_extraction"); got != 1 {
		t.Errorf("%d chunks wait for extraction, want the one in the unsliced scope", got)
	}
}

func TestUpdateScopeKeepsTheKeyAndTheBackfill(t *testing.T) {
	s := open(t)
	want := store.Scope{
		Key:                    "user",
		Name:                   "The user",
		ExtractionInstructions: "note the deadlines",
		Labels: []store.Label{{
			Key:         "topic",
			Description: "what the claim is about",
			Multiple:    true,
			Values: []store.LabelValue{
				{Value: "work", Description: "the job of the user"},
				{Value: "home"},
			},
		}},
	}

	var id store.ScopeID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		if err := tx.CreatePartition(ctx); err != nil {
			return err
		}
		var err error
		id, err = tx.CreateScope(ctx, want)
		return err
	}); err != nil {
		t.Fatalf("CreateScope() = %v", err)
	}

	update := func(u store.ScopeUpdate) {
		t.Helper()
		if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
			return tx.UpdateScope(ctx, id, u)
		}); err != nil {
			t.Fatalf("UpdateScope() = %v", err)
		}
	}

	read := func() store.Scope {
		t.Helper()
		var got store.Scope
		if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
			all, err := tx.Scopes(ctx)
			if err != nil {
				return err
			}
			for _, sc := range all {
				if sc.Key == "user" {
					got = sc
				}
			}
			return nil
		}); err != nil {
			t.Fatalf("Scopes() = %v", err)
		}
		return got
	}

	got := read()
	if got.ID != id {
		t.Errorf("read scope %d, want the %d that CreateScope assigned", got.ID, id)
	}
	if got.CreatedAt.IsZero() || got.UpdatedAt.IsZero() {
		t.Errorf("the scope was written at %v and changed at %v, want both",
			got.CreatedAt, got.UpdatedAt)
	}
	if !reflect.DeepEqual(got.Labels, want.Labels) {
		t.Errorf("labels = %#v, want %#v", got.Labels, want.Labels)
	}
	if got.ExtractionInstructions != want.ExtractionInstructions {
		t.Errorf("instructions = %q, want %q", got.ExtractionInstructions, want.ExtractionInstructions)
	}

	// An update writes what it sets and keeps the identity and the key.
	update(store.ScopeUpdate{
		Labels:                 optional.Of[[]store.Label](nil),
		ExtractionInstructions: optional.Of("note the owners"),
	})
	if got = read(); got.ID != id {
		t.Errorf("scope took identity %d on an update, want %d", got.ID, id)
	}
	if got.Key != "user" {
		t.Errorf("key = %q, want the one the scope was created with", got.Key)
	}
	if got.Labels != nil {
		t.Errorf("labels = %#v, want the vocabulary removed", got.Labels)
	}
	if got.ExtractionInstructions != "note the owners" {
		t.Errorf("instructions = %q, want the replacement", got.ExtractionInstructions)
	}
}

// byUsage answers each usage type with the model a test gave it. An engine
// takes one model provider, so a test that drives both layers names both models
// here, and a usage type with no model reads as an engine that cannot run that
// work.
type byUsage struct{ extract, consolidate model.Model }

func (b byUsage) Model(_ context.Context, s model.Selection) (model.Model, error) {
	if s.UsageType == model.UsageTypeConsolidation {
		return b.consolidate, nil
	}
	return b.extract, nil
}

// extractsWith and consolidatesWith give an engine a model provider that
// answers one layer, and withModels one that answers both.
func extractsWith(m model.Model) mnemonic.Option {
	return mnemonic.WithModelProvider(byUsage{extract: m})
}

func consolidatesWith(m model.Model) mnemonic.Option {
	return mnemonic.WithModelProvider(byUsage{consolidate: m})
}

func withModels(extract, consolidate model.Model) mnemonic.Option {
	return mnemonic.WithModelProvider(byUsage{extract: extract, consolidate: consolidate})
}
