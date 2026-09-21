package postgres

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/partite-ai/mnemonic"
	"github.com/partite-ai/mnemonic/provider/model"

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
// It declares the one unsliced scope that most tests here read, which takes
// every document and tags what it produces scope:all.
func newEngine(t *testing.T, s *Store, opts ...mnemonic.Option) *mnemonic.Engine {
	t.Helper()
	e, err := mnemonic.New(s, opts...)
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	t.Cleanup(func() { e.Close(false) })
	prepare(t)
	return e
}

// newBareEngine returns an engine over a store that declares no scope, for a
// test that declares the scopes it wants itself.
func newBareEngine(t *testing.T, s *Store, opts ...mnemonic.Option) *mnemonic.Engine {
	t.Helper()
	e, err := mnemonic.New(s, opts...)
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	t.Cleanup(func() { e.Close(false) })
	return e
}

// prepare declares the unsliced scope of the tenant partition that most tests
// here read. It writes nothing: a scope is a value the application holds.
func prepare(t *testing.T) {
	t.Helper()
	prepareIn(t, "tenant")
}

// prepareIn does the same for the partition named.
func prepareIn(t *testing.T, p mnemonic.Partition) {
	t.Helper()
	declareScope(t, p, mnemonic.Scope{
		Kind:  mnemonic.ScopeUnsliced,
		Key:   allScopeKey,
		Value: allScopeValue,
	})
}

// The scopes a test declares, by partition. A scope is not stored: the
// application holds its scopes and passes them to every call that takes one, so
// a test holds them here.
//
// It is reset by each test that opens a store, and read by the helpers that
// plan work and run it.
var (
	declaredMu sync.Mutex
	declared   = map[mnemonic.Partition][]mnemonic.Scope{}
	nextScope  int64
)

// declareScope adds a scope to what a partition holds, giving it an identity
// where it has none. The identity is the application's to choose.
func declareScope(t *testing.T, p mnemonic.Partition, s mnemonic.Scope) mnemonic.Scope {
	t.Helper()
	declaredMu.Lock()
	defer declaredMu.Unlock()
	if s.ID == "" {
		nextScope++
		s.ID = mnemonic.ScopeID(strconv.FormatInt(nextScope, 10))
	}
	for _, held := range declared[p] {
		if held.Key == s.Key && held.Value == s.Value {
			return held
		}
	}
	declared[p] = append(declared[p], s)
	return s
}

// scopesOf is what a partition holds.
func scopesOf(p mnemonic.Partition) []mnemonic.Scope {
	declaredMu.Lock()
	defer declaredMu.Unlock()
	return append([]mnemonic.Scope(nil), declared[p]...)
}

// forgetScopes empties what every partition holds. A test that opens a store
// starts from nothing.
func forgetScopes() {
	declaredMu.Lock()
	defer declaredMu.Unlock()
	declared = map[mnemonic.Partition][]mnemonic.Scope{}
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
	// A planning run leaves the chunk waiting for the unsliced scope, and the
	// default indexing asks for an embedding.
	if err := m.PlanExtract(t.Context(), "tenant", scopesOf("tenant")); err != nil {
		t.Fatalf("PlanExtract() = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM pending_extraction`); got != 1 {
		t.Errorf("chunks that wait for extraction = %d, want 1", got)
	}
	if got := count(t, s, `SELECT count(*) FROM jobs WHERE type = 'embed'`); got != 1 {
		t.Errorf("embedding jobs = %d, want 1", got)
	}
	// Extraction is planned when a process asks for work, so the ingest writes
	// no job for it.
	if got := count(t, s, `SELECT count(*) FROM jobs WHERE type = 'embed'`); got != 1 {
		t.Errorf("embedding jobs = %d, want the one of the chunk", got)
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
	declareScope(t, "tenant", mnemonic.Scope{Key: "user", Match: "user"})

	if _, err := m.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{
		Tags: []mnemonic.Tag{{Key: "user", Value: "bob"}},
	}, strings.NewReader(strings.Repeat("word ", 100))); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	chunks := count(t, s, `SELECT count(*) FROM chunks`)
	if chunks < 5 {
		t.Fatalf("chunks = %d, want several", chunks)
	}
	if err := m.PlanExtract(t.Context(), "tenant", scopesOf("tenant")); err != nil {
		t.Fatalf("PlanExtract() = %v", err)
	}
	if got := count(t, s, `SELECT count(DISTINCT j.subject_id) FROM jobs j
		JOIN chunks c ON c.id::text = j.subject_id
		WHERE j.type = 'embed' AND j.subject_type = 'chunk'`); got != chunks {
		t.Errorf("chunks with an embedding job = %d, want %d", got, chunks)
	}
	if got := count(t, s, `SELECT count(*) FROM jobs WHERE type = 'embed'`); got != chunks {
		t.Errorf("embedding jobs = %d, want %d: one for each chunk", got, chunks)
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
	// The application declares three scopes and passes two of them: a scope it
	// leaves out selects nothing, which is how a layer is turned off now.
	scopes := make(map[string]mnemonic.ScopeID)
	for _, key := range []string{"user", "team"} {
		scopes[key] = declareScope(t, "tenant", mnemonic.Scope{Key: key, Match: key}).ID
	}
	scopes["project"] = "900"
	all := allScope(t, "tenant").ID

	waiting := func(tags ...mnemonic.Tag) []string {
		t.Helper()
		id, err := m.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{Tags: tags}, strings.NewReader("hello"))
		if err != nil {
			t.Fatalf("Ingest() = %v", err)
		}
		if err := m.PlanExtract(t.Context(), "tenant", scopesOf("tenant")); err != nil {
			t.Fatalf("PlanExtract() = %v", err)
		}
		var out []string
		if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
			for row, err := range tx.(*readTx).conn.Query(ctx, `SELECT p.scope_id FROM pending_extraction p
				JOIN chunks c ON c.id = p.chunk_id WHERE c.document_id = $1 ORDER BY p.scope_id`, int64(id)) {
				if err != nil {
					return err
				}
				var scope string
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
		mnemonic.Tag{Key: "project", Value: "atlas"})
	want := []string{string(all), string(scopes["user"]), string(scopes["team"])}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("the chunk waits for the scopes %v, want %v", got, want)
	}

	// A chunk that no scope of the call selects waits for nothing.
	forgetScopes()
	if got := waiting(mnemonic.Tag{Key: "manager", Value: "jim"}); len(got) != 0 {
		t.Errorf("a chunk that no scope selects waits for %v, want nothing", got)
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
	if err := m.PlanExtract(t.Context(), "tenant", scopesOf("tenant")); err != nil {
		t.Fatalf("PlanExtract() = %v", err)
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

// An ingest fans out to no scope: it writes the document and its chunks and
// stops. A planning run is what matches the document against the scopes the
// application passes.
func TestIngestFansOutToNoScope(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	if _, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{},
		strings.NewReader("Bob moved to San Francisco.")); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	if got := count(t, s, "SELECT count(*) FROM pending_extraction"); got != 0 {
		t.Errorf("%d chunks wait for extraction after an ingest, want none", got)
	}
	if got := count(t, s, "SELECT count(*) FROM documents WHERE extracted"); got != 0 {
		t.Errorf("%d documents are read, want none until a planning run", got)
	}

	if err := e.PlanExtract(t.Context(), "tenant", scopesOf("tenant")); err != nil {
		t.Fatalf("PlanExtract() = %v", err)
	}
	if got := count(t, s, "SELECT count(*) FROM pending_extraction"); got != 1 {
		t.Errorf("%d chunks wait for extraction, want the one in the unsliced scope", got)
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

// storeScopesOf is what a partition holds, as the store reads it.
func storeScopesOf(p mnemonic.Partition) []store.Scope {
	held := scopesOf(p)
	out := make([]store.Scope, 0, len(held))
	for _, s := range held {
		out = append(out, store.Scope{
			ID:                        store.ScopeID(s.ID),
			Kind:                      store.ScopeKind(s.Kind),
			Key:                       s.Key,
			Value:                     s.Value,
			Match:                     s.Match,
			ExtractionInstructions:    s.ExtractionInstructions,
			ConsolidationInstructions: s.ConsolidationInstructions,
			ExtractionModel:           s.ExtractionModel,
			ConsolidationModel:        s.ConsolidationModel,
			Labels:                    storeLabels(s.Labels),
		})
	}
	return out
}

// storeLabels is a vocabulary as the store reads it.
func storeLabels(held []mnemonic.Label) []store.Label {
	out := make([]store.Label, 0, len(held))
	for _, l := range held {
		values := make([]store.LabelValue, 0, len(l.Values))
		for _, v := range l.Values {
			values = append(values, store.LabelValue{Value: v.Value, Description: v.Description})
		}
		out = append(out, store.Label{
			Key: l.Key, Description: l.Description, Values: values, Multiple: l.Multiple,
		})
	}
	return out
}
