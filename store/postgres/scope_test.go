package postgres

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/partite-ai/mnemonic"
	"github.com/partite-ai/mnemonic/provider/model"
)

// A scope selects a document that holds a tag with the key of its match. The
// value of that tag is not read for selection, so a key covers every document
// that has it, and a scope with no match covers the whole partition.
// A document the match does not select waits for no pass of the scope.
func TestAScopeSelectsByTheKeyOfItsMatch(t *testing.T) {
	cases := []struct {
		name     string
		match    string
		selected int
	}{
		{"no match", "", 3},
		{"a key two documents hold", "team", 2},
		{"a key one document holds", "user", 1},
		{"a key of one document alone", "cost-center", 1},
		{"a key no document holds", "project", 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := open(t)
			e := newBareEngine(t, s)
			declareScope(t, "tenant", mnemonic.Scope{
				Kind: mnemonic.ScopeUnsliced,
				Key:  "scope", Value: "selected", Match: c.match,
			})
			for _, tags := range [][]mnemonic.Tag{
				{{Key: "team", Value: "engineering"}, {Key: "user", Value: "bob"}},
				{{Key: "team", Value: "ui"}},
				{{Key: "cost-center", Value: "foo"}},
			} {
				if _, err := e.Ingest(t.Context(), "tenant",
					mnemonic.DocumentInput{Tags: tags, Indexing: mnemonic.IndexNone},
					strings.NewReader("a turn")); err != nil {
					t.Fatalf("Ingest() = %v", err)
				}
			}
			if err := e.PlanExtract(t.Context(), "tenant", scopesOf("tenant")); err != nil {
				t.Fatalf("PlanExtract() = %v", err)
			}
			got := count(t, s, `SELECT count(*) FROM pending_extraction`)
			if got != int64(c.selected) {
				t.Errorf("a match of %q selected %d documents, want %d",
					c.match, got, c.selected)
			}
		})
	}
}

// A scope refuses to run when it is missing what its kind needs: a sliced
// scope gives the key it slices by, and an unsliced scope gives the value it
// applies.
func TestAScopeStatesWhatItsKindNeeds(t *testing.T) {
	s := open(t)
	e := newBareEngine(t, s)
	for _, held := range []struct {
		name  string
		scope mnemonic.Scope
	}{
		{"a sliced scope with no match", mnemonic.Scope{ID: "1", Key: "team"}},
		{"an unsliced scope with no value", mnemonic.Scope{
			ID: "2", Kind: mnemonic.ScopeUnsliced, Key: "scope",
		}},
		{"a scope with no key", mnemonic.Scope{ID: "3", Match: "team"}},
	} {
		t.Run(held.name, func(t *testing.T) {
			err := e.PlanExtract(t.Context(), "tenant", []mnemonic.Scope{held.scope})
			if err == nil {
				t.Fatal("PlanExtract() took a scope that states none of what its kind needs")
			}
			if !strings.Contains(err.Error(), "invalid scope") {
				t.Errorf("PlanExtract() = %v, want it to state an invalid scope", err)
			}
		})
	}
}

// An unsliced scope tags every fact it produces with its own key and value, and
// it drops no tag of the chunk, because it divides its content by no key. A
// sliced scope drops the other values of its key.
func TestTheTagsOfAPassFollowTheKindOfItsScope(t *testing.T) {
	s := open(t)
	e := newBareEngine(t, s)
	for _, in := range []mnemonic.Scope{
		{Key: "team", Match: "team"},
		{Kind: mnemonic.ScopeUnsliced, Key: "scope", Value: "all"},
	} {
		declareScope(t, "tenant", in)
	}

	tags := []mnemonic.Tag{
		{Key: "team", Value: "engineering"},
		{Key: "team", Value: "ui"},
		{Key: "user", Value: "bob"},
	}
	if err := e.WriteFact(t.Context(), "tenant", scopesOf("tenant"), mnemonic.WrittenFact{
		Text: "Bob ships on Friday", Class: mnemonic.ClassWorld, Tags: tags,
	}); err != nil {
		t.Fatalf("WriteFact() = %v", err)
	}

	// Three rows: one for each value of the team key, and one for the scope
	// that slices nothing.
	if got := count(t, s, `SELECT count(*) FROM facts`); got != 3 {
		t.Fatalf("the fact became %d rows, want three", got)
	}
	// The unsliced row keeps both values of team beside its own tag.
	if got := count(t, s, `SELECT count(*) FROM fact_tags ft
		JOIN facts f ON f.id = ft.fact_id
		WHERE f.scope_tag_key = 'scope' AND ft.key = 'team'`); got != 2 {
		t.Errorf("the unsliced row holds %d team tags, want both", got)
	}
	// Each sliced row keeps one, and both keep user:bob.
	if got := count(t, s, `SELECT count(*) FROM fact_tags ft
		JOIN facts f ON f.id = ft.fact_id
		WHERE f.scope_tag_key = 'team' AND ft.key = 'team'`); got != 2 {
		t.Errorf("the sliced rows hold %d team tags between them, want one each", got)
	}
	if got := count(t, s, `SELECT count(*) FROM fact_tags WHERE key = 'user'`); got != 3 {
		t.Errorf("%d rows carry user:bob, want all three", got)
	}
}

// recordingProvider answers every selection with one model and keeps what it was
// asked, so a test reads which partition, layer and model id mnemonic stated.
type recordingProvider struct {
	mu   sync.Mutex
	m    model.Model
	saw  []model.Selection
	byID map[string]model.Model
}

func (r *recordingProvider) Model(_ context.Context, s model.Selection) (model.Model, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.saw = append(r.saw, s)
	if held, ok := r.byID[s.Model]; ok {
		return held, nil
	}
	return r.m, nil
}

func (r *recordingProvider) selections() []model.Selection {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]model.Selection(nil), r.saw...)
}

// Mnemonic asks the provider for each piece of work, and states the partition,
// the usage type and the model id that the scope of that work holds.
func TestTheModelProviderReadsThePartitionTheUsageTypeAndTheModelID(t *testing.T) {
	s := open(t)
	x := extracting(factOut{Text: "Bob moved to Lisbon", Class: "world"})
	p := &recordingProvider{m: x}

	e, err := mnemonic.New(s, mnemonic.WithModelProvider(p), mnemonic.WithWorkFailurePolicy(quiet))
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	t.Cleanup(func() { e.Close(false) })
	declareScope(t, "tenant", mnemonic.Scope{
		Kind: mnemonic.ScopeUnsliced, Key: allScopeKey, Value: allScopeValue,
		ExtractionModel: "reader", ConsolidationModel: "writer",
	})
	if _, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{},
		strings.NewReader("Bob moved to Lisbon.")); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	if err := e.PlanExtract(t.Context(), "tenant", scopesOf("tenant")); err != nil {
		t.Fatalf("PlanExtraction() = %v", err)
	}
	waitFor(t, e, "the extraction work to leave the queue", func() bool {
		return count(t, s, `SELECT count(*) FROM jobs WHERE type = 'extract'`) == 0
	})

	got := p.selections()
	if len(got) == 0 {
		t.Fatal("the provider was asked for no model, want one for the extraction")
	}
	want := model.Selection{Partition: "tenant", UsageType: model.UsageTypeExtraction, Model: "reader"}
	if got[0] != want {
		t.Errorf("the provider was asked %+v, want %+v", got[0], want)
	}
}

// A model id is a scope record, so two scopes of one partition run their
// extraction on different models.
func TestEachScopeExtractsOnTheModelItNames(t *testing.T) {
	s := open(t)
	fast := extracting(factOut{Text: "the fast model read it", Class: "world"})
	careful := extracting(factOut{Text: "the careful model read it", Class: "world"})
	p := &recordingProvider{byID: map[string]model.Model{"fast": fast, "careful": careful}}

	e, err := mnemonic.New(s, mnemonic.WithModelProvider(p), mnemonic.WithWorkFailurePolicy(quiet))
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	t.Cleanup(func() { e.Close(false) })
	for _, in := range []mnemonic.Scope{
		{Key: "user", Match: "user", ExtractionModel: "fast"},
		{Key: "team", Match: "team", ExtractionModel: "careful"},
	} {
		declareScope(t, "tenant", in)
	}
	if _, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{
		Tags: []mnemonic.Tag{{Key: "user", Value: "bob"}, {Key: "team", Value: "eng"}},
	}, strings.NewReader("Bob moved to Lisbon.")); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	if err := e.PlanExtract(t.Context(), "tenant", scopesOf("tenant")); err != nil {
		t.Fatalf("PlanExtraction() = %v", err)
	}
	waitFor(t, e, "the extraction work to leave the queue", func() bool {
		return count(t, s, `SELECT count(*) FROM jobs WHERE type = 'extract'`) == 0
	})

	// Two scopes with different models make two calls, and each scope holds the
	// facts of the model it named.
	for _, c := range []struct{ key, text string }{
		{"user", "the fast model read it"},
		{"team", "the careful model read it"},
	} {
		got := count(t, s, `SELECT count(*) FROM facts WHERE scope_tag_key = $1 AND text = $2`,
			c.key, c.text)
		if got != 1 {
			t.Errorf("the scope %q holds %d facts of %q, want the one its model read",
				c.key, got, c.text)
		}
	}
}

// allScope is the unsliced scope that a test declared for the partition.
func allScope(t *testing.T, p mnemonic.Partition) mnemonic.Scope {
	t.Helper()
	for _, sc := range scopesOf(p) {
		if sc.Kind == mnemonic.ScopeUnsliced {
			return sc
		}
	}
	t.Fatal("the partition holds no unsliced scope")
	return mnemonic.Scope{}
}
