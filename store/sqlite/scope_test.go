package sqlite

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mnemonic"
	"github.com/partite-ai/mnemonic/page"
	"github.com/partite-ai/mnemonic/provider/model"
	"github.com/partite-ai/mnemonic/store"
)

// scopeNames is what a page holds, in the order it holds it.
func scopeNames(p page.Set[mnemonic.Scope]) []string {
	out := make([]string, len(p.Records))
	for i, s := range p.Records {
		out[i] = s.Name
	}
	return out
}

func TestAScopeIsWrittenReadAndChanged(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)

	made, err := e.CreateScope(t.Context(), "tenant", mnemonic.ScopeCreateInput{
		Key:                    "team",
		Name:                   "Team memory",
		Description:            "What a team shares",
		ExtractionInstructions: "note the decisions",
		Labels: []mnemonic.Label{{
			Key:    "topic",
			Values: []mnemonic.LabelValue{{Value: "work"}, {Value: "home"}},
		}},
	})
	if err != nil {
		t.Fatalf("CreateScope() = %v", err)
	}
	if made.ID == 0 || made.Key != "team" || made.Name != "Team memory" {
		t.Errorf("CreateScope() = %+v, want the scope it was given", made)
	}
	if made.CreatedAt.IsZero() || made.UpdatedAt.IsZero() {
		t.Errorf("the scope was written at %v and changed at %v, want both",
			made.CreatedAt, made.UpdatedAt)
	}

	got, err := e.Scope(t.Context(), "tenant", made.ID)
	if err != nil {
		t.Fatalf("Scope() = %v", err)
	}
	if len(got.Labels) != 1 || got.Labels[0].Key != "topic" {
		t.Errorf("labels = %#v, want the vocabulary it was created with", got.Labels)
	}

	// An update replaces what an application wrote and keeps the key.
	up, err := e.UpdateScope(t.Context(), "tenant", made.ID, mnemonic.ScopeUpdate{
		Name: optional.Of("The team"),
	})
	if err != nil {
		t.Fatalf("UpdateScope() = %v", err)
	}
	if up.Key != "team" {
		t.Errorf("key = %q, want the one the scope was created with", up.Key)
	}
	// The name it set, and everything it left out as it was.
	if up.Name != "The team" {
		t.Errorf("name = %q, want the one the update wrote", up.Name)
	}
	if up.Description != "What a team shares" || up.ExtractionInstructions != "note the decisions" {
		t.Errorf("UpdateScope() = %+v, want the fields it did not set left alone", up)
	}
	if len(up.Labels) != 1 {
		t.Errorf("labels = %#v, want the vocabulary left alone", up.Labels)
	}

	// A vocabulary that is set to nothing is taken away, and so is one set to
	// null: the record holds no null vocabulary, it holds none at all.
	if _, err := e.UpdateScope(t.Context(), "tenant", made.ID, mnemonic.ScopeUpdate{
		Labels: optional.Nil[[]mnemonic.Label](),
	}); err != nil {
		t.Fatalf("UpdateScope() with a null vocabulary = %v", err)
	}
	bare, err := e.UpdateScope(t.Context(), "tenant", made.ID, mnemonic.ScopeUpdate{
		Labels: optional.Of[[]mnemonic.Label](nil),
	})
	if err != nil {
		t.Fatalf("UpdateScope() = %v", err)
	}
	if bare.Labels != nil {
		t.Errorf("labels = %#v, want them taken away", bare.Labels)
	}
	if !up.UpdatedAt.After(up.CreatedAt) {
		t.Errorf("the scope was changed at %v and written at %v, want the change later",
			up.UpdatedAt, up.CreatedAt)
	}

	// A second scope of the same key is refused. No key is reserved, so a key
	// of any shape is a scope of its own.
	if _, err := e.CreateScope(t.Context(), "tenant",
		mnemonic.ScopeCreateInput{Key: "team", Name: "Another"}); !errors.Is(err, mnemonic.ErrDuplicateScopeKey) {
		t.Errorf("a second scope of one key = %v, want ErrDuplicateScopeKey", err)
	}
	if _, err := e.CreateScope(t.Context(), "tenant",
		mnemonic.ScopeCreateInput{Key: "$$mine", Name: "Odd"}); err != nil {
		t.Errorf("a scope of the key %q = %v, want it written", "$$mine", err)
	}
	if _, err := e.CreateScope(t.Context(), "tenant",
		mnemonic.ScopeCreateInput{Key: "user"}); err == nil {
		t.Error("a scope with no name = nil, want an error")
	}
	for _, key := range []string{"team\n", " user", "user\t"} {
		if _, err := e.CreateScope(t.Context(), "tenant",
			mnemonic.ScopeCreateInput{Key: key, Name: "Spaced"}); err == nil {
			t.Errorf("a scope of the key %q = nil, want an error", key)
		}
	}
	if n, err := e.CountScopes(t.Context(), "tenant", mnemonic.ScopeSearch{}); err != nil || n != 3 {
		t.Errorf("CountScopes() = %d, %v, want the unsliced scope, team and $$mine, and no scope of a refused key", n, err)
	}

	// The scope goes, and the unsliced scope stays.
	if err := e.DeleteScope(t.Context(), "tenant", made.ID); err != nil {
		t.Fatalf("DeleteScope() = %v", err)
	}
	if _, err := e.Scope(t.Context(), "tenant", made.ID); !errors.Is(err, mnemonic.ErrNotFound) {
		t.Errorf("reading a removed scope = %v, want ErrNotFound", err)
	}
}

func TestAnUnslicedScopeTakesAnUpdateAndARemoval(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	conversation(t, e, "conv-1", "hello")

	held, err := e.Scopes(t.Context(), "tenant", mnemonic.ScopeSearch{})
	if err != nil {
		t.Fatalf("Scopes() = %v", err)
	}
	if len(held.Records) != 1 || held.Records[0].Kind != mnemonic.ScopeUnsliced {
		t.Fatalf("Scopes() = %v, want the one unsliced scope of the partition", scopeNames(held))
	}
	all := held.Records[0]
	if all.Key != allScopeKey || all.Value != allScopeValue || all.Match != "" {
		t.Errorf("the unsliced scope is %+v, want %s:%s with an empty match prefix",
			all, allScopeKey, allScopeValue)
	}
	if !all.ExtractionEnabled || !all.ConsolidationEnabled {
		t.Error("a layer of the unsliced scope is off, want both written on")
	}
	// The two layers turn off by themselves.
	updated, err := e.UpdateScope(t.Context(), "tenant", all.ID, mnemonic.ScopeUpdate{
		Name:                   optional.Of("Everything"),
		ExtractionInstructions: optional.Of("note the deadlines"),
		ExtractionEnabled:      optional.Of(false),
	})
	if err != nil {
		t.Fatalf("UpdateScope() of the unsliced scope = %v", err)
	}
	if updated.ExtractionEnabled || !updated.ConsolidationEnabled {
		t.Errorf("UpdateScope() = %+v, want extraction off and consolidation on", updated)
	}
	if updated.ExtractionInstructions != "note the deadlines" {
		t.Errorf("UpdateScope() = %+v, want its new instructions", updated)
	}
	// An unsliced scope is a scope like any other, so it is removed like one.
	if err := e.DeleteScope(t.Context(), "tenant", all.ID); err != nil {
		t.Errorf("DeleteScope() of the unsliced scope = %v", err)
	}
}

func TestAListOfScopesPagesAndSearches(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	for i, name := range []string{"Alpha", "Bravo", "Charlie", "Delta"} {
		if _, err := e.CreateScope(t.Context(), "tenant",
			mnemonic.ScopeCreateInput{
				Key:                    fmt.Sprintf("k%d", i),
				Name:                   name,
				Description:            "the " + name + " scope",
				ExtractionInstructions: "note the elephants",
			}); err != nil {
			t.Fatalf("CreateScope() = %v", err)
		}
	}

	// Five scopes: the four written and the unsliced one.
	all, err := e.Scopes(t.Context(), "tenant", mnemonic.ScopeSearch{})
	if err != nil {
		t.Fatalf("Scopes() = %v", err)
	}
	if got := scopeNames(all); len(got) != 5 || !all.Last {
		t.Fatalf("Scopes() = %v, last = %v, want all five in one page", got, all.Last)
	}
	if n, err := e.CountScopes(t.Context(), "tenant", mnemonic.ScopeSearch{}); err != nil || n != 5 {
		t.Errorf("CountScopes() = %d, %v, want 5", n, err)
	}

	// Two at a time, by name, reads every scope once and stops.
	var walked []string
	q := mnemonic.ScopeSearch{Limit: 2}
	for {
		got, err := e.Scopes(t.Context(), "tenant", q)
		if err != nil {
			t.Fatalf("Scopes() = %v", err)
		}
		walked = append(walked, scopeNames(got)...)
		if got.Last {
			break
		}
		q.Cursor = got.Cursor
		if len(walked) > 5 {
			t.Fatal("the pages do not end")
		}
	}
	want := []string{"All", "Alpha", "Bravo", "Charlie", "Delta"}
	if fmt.Sprint(walked) != fmt.Sprint(want) {
		t.Errorf("the pages read %v, want %v", walked, want)
	}

	// The other way round reads the same scopes in reverse.
	down, err := e.Scopes(t.Context(), "tenant", mnemonic.ScopeSearch{Order: page.Descending, Limit: 2})
	if err != nil {
		t.Fatalf("Scopes() = %v", err)
	}
	if got := scopeNames(down); fmt.Sprint(got) != fmt.Sprint([]string{"Delta", "Charlie"}) {
		t.Errorf("the first page down is %v, want Delta and Charlie", got)
	}

	// A search reads the name and the description, and no instruction.
	found, err := e.Scopes(t.Context(), "tenant", mnemonic.ScopeSearch{Search: "charlie"})
	if err != nil {
		t.Fatalf("Scopes() = %v", err)
	}
	if got := scopeNames(found); len(got) != 1 || got[0] != "Charlie" {
		t.Errorf("a search for charlie = %v, want the one scope", got)
	}
	if n, err := e.CountScopes(t.Context(), "tenant", mnemonic.ScopeSearch{Search: "charlie"}); err != nil || n != 1 {
		t.Errorf("CountScopes() = %d, %v, want 1", n, err)
	}
	none, err := e.Scopes(t.Context(), "tenant", mnemonic.ScopeSearch{Search: "elephants"})
	if err != nil {
		t.Fatalf("Scopes() = %v", err)
	}
	if len(none.Records) != 0 {
		t.Errorf("a search for a word of the instructions = %v, want nothing",
			scopeNames(none))
	}

	// By the time each was written, newest first.
	byTime, err := e.Scopes(t.Context(), "tenant", mnemonic.ScopeSearch{Sort: mnemonic.ScopeByCreated, Order: page.Descending, Limit: 2})
	if err != nil {
		t.Fatalf("Scopes() = %v", err)
	}
	if got := scopeNames(byTime); fmt.Sprint(got) != fmt.Sprint([]string{"Delta", "Charlie"}) {
		t.Errorf("the newest two are %v, want Delta and Charlie", got)
	}
}

// allScope returns the unsliced scope of the partition.
func allScope(t *testing.T, e *mnemonic.Engine) mnemonic.Scope {
	t.Helper()
	held, err := e.Scopes(t.Context(), "tenant", mnemonic.ScopeSearch{})
	if err != nil {
		t.Fatalf("Scopes() = %v", err)
	}
	for _, sc := range held.Records {
		if sc.Kind == mnemonic.ScopeUnsliced {
			return sc
		}
	}
	t.Fatal("the partition holds no unsliced scope")
	return mnemonic.Scope{}
}

// switchScope turns both layers of a scope on or off.
func switchScope(t *testing.T, e *mnemonic.Engine, id mnemonic.ScopeID, on bool) {
	t.Helper()
	got, err := e.UpdateScope(t.Context(), "tenant", id, mnemonic.ScopeUpdate{
		ExtractionEnabled:    optional.Of(on),
		ConsolidationEnabled: optional.Of(on),
	})
	if err != nil {
		t.Fatalf("UpdateScope() = %v", err)
	}
	if got.ExtractionEnabled != on || got.ConsolidationEnabled != on {
		t.Fatalf("UpdateScope() = a scope that extracts %v and consolidates %v, want both %v",
			got.ExtractionEnabled, got.ConsolidationEnabled, on)
	}
}

// switchLayer turns one layer of a scope on or off. It names the layer by the
// usage type of the calls that layer makes.
func switchLayer(t *testing.T, e *mnemonic.Engine, id mnemonic.ScopeID, layer model.UsageType, on bool) {
	t.Helper()
	u := mnemonic.ScopeUpdate{ExtractionEnabled: optional.Of(on)}
	if layer == model.UsageTypeConsolidation {
		u = mnemonic.ScopeUpdate{ConsolidationEnabled: optional.Of(on)}
	}
	if _, err := e.UpdateScope(t.Context(), "tenant", id, u); err != nil {
		t.Fatalf("UpdateScope() = %v", err)
	}
}

// A scope that is off gets no work from an ingest and no row of a written fact.
// The fact is still written, under no scope. Content ingested while it is off
// stays unread for it after it is turned on.
func TestAScopeThatIsOffGetsNoNewWork(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	conversation(t, e, "conv-1", "a turn while the scope is on")
	waiting := count(t, s, `SELECT count(*) FROM pending_extraction`)
	if waiting == 0 {
		t.Fatal("the first turn waits for no scope, want the unsliced scope")
	}
	all := allScope(t, e)
	switchScope(t, e, all.ID, false)

	conversation(t, e, "conv-2", "a turn while the scope is off")
	if got := count(t, s, `SELECT count(*) FROM pending_extraction`); got != waiting {
		t.Errorf("%d chunks wait for extraction, want the %d of the first turn only", got, waiting)
	}
	if err := e.WriteFact(t.Context(), "tenant", mnemonic.WrittenFact{
		Text: "Bob moved to Lisbon", Class: mnemonic.ClassWorld,
	}); err != nil {
		t.Errorf("WriteFact() with every scope off = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM facts WHERE scope_id IS NULL`); got != 1 {
		t.Errorf("%d facts of no scope, want the one written while every scope was off", got)
	}

	switchScope(t, e, all.ID, true)
	if err := e.WriteFact(t.Context(), "tenant", mnemonic.WrittenFact{
		Text: "Bob moved to Lisbon", Class: mnemonic.ClassWorld,
	}); err != nil {
		t.Errorf("WriteFact() = %v", err)
	}
	conversation(t, e, "conv-3", "a turn once the scope is on again")
	if got := count(t, s, `SELECT count(*) FROM pending_extraction`); got != waiting+1 {
		t.Errorf("%d chunks wait for extraction, want the first and the last turn", got)
	}
}

// The work a scope already holds stays in the store while the scope is off.
// No planner plans it, and it is planned once the scope is on again.
func TestThePlannersLeaveTheWorkOfAScopeThatIsOff(t *testing.T) {
	s := open(t)
	c := &fakeModel{answer: func(*ask) (any, error) {
		return nil, errors.New("no pass runs over a scope that is off")
	}}
	e := consolidating(t, s, consolidatesWith(c))
	conversation(t, e, "conv-1", "a turn to extract")
	if err := e.WriteFact(t.Context(), "tenant", mnemonic.WrittenFact{
		Text: "Bob moved to Lisbon", Class: mnemonic.ClassWorld,
	}); err != nil {
		t.Fatalf("WriteFact() = %v", err)
	}
	all := allScope(t, e)
	switchScope(t, e, all.ID, false)

	jobs := func(kind store.JobType) int64 {
		return count(t, s, `SELECT count(*) FROM jobs WHERE type = ?`, string(kind))
	}
	if err := e.PlanExtraction(t.Context()); err != nil {
		t.Fatalf("PlanExtraction() = %v", err)
	}
	if err := e.PlanConsolidation(t.Context()); err != nil {
		t.Fatalf("PlanConsolidation() = %v", err)
	}
	if n, m := jobs(store.JobExtract), jobs(store.JobConsolidate); n != 0 || m != 0 {
		t.Errorf("the planners wrote %d extraction and %d consolidation jobs, want none", n, m)
	}
	if got := count(t, s, `SELECT count(*) FROM pending_extraction`); got == 0 {
		t.Error("the chunk left the pending set, want it to wait")
	}
	got, err := e.Consolidate(t.Context(), "tenant")
	if err != nil {
		t.Errorf("Consolidate() = %v, want no pass and no error", err)
	} else if got.Facts != 0 || got.Scopes != 0 {
		t.Errorf("Consolidate() = %+v, want nothing", got)
	}
	if _, err := e.ConsolidateScope(t.Context(), "tenant", mnemonic.ScopeID(all.ID)); !errors.Is(err, mnemonic.ErrScopeDisabled) {
		t.Errorf("ConsolidateScope() = %v, want ErrScopeDisabled", err)
	}

	switchScope(t, e, all.ID, true)
	if err := e.PlanExtraction(t.Context()); err != nil {
		t.Fatalf("PlanExtraction() = %v", err)
	}
	if err := e.PlanConsolidation(t.Context()); err != nil {
		t.Fatalf("PlanConsolidation() = %v", err)
	}
	if n, m := jobs(store.JobExtract), jobs(store.JobConsolidate); n != 1 || m != 1 {
		t.Errorf("the planners wrote %d extraction and %d consolidation jobs, want one of each", n, m)
	}
}

// Work that was planned while a scope was on reads nothing for it once the
// scope is off. Its chunks return to the pending set and wait there.
func TestExtractionWorkOfAScopeTurnedOffWritesNothingForIt(t *testing.T) {
	s := open(t)
	x := extracting(factOut{Text: "Bob moved to Lisbon", Class: "world"})
	queue := make(chan mnemonic.WorkQueue, 1)
	e, err := mnemonic.New(s,
		extractsWith(x),
		mnemonic.WithoutSweeps(),
		mnemonic.WithWorkDispatcher(func(_ context.Context, q mnemonic.WorkQueue) { queue <- q }),
	)
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	t.Cleanup(func() { e.Close(false) })
	prepare(t, e)
	if _, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{},
		strings.NewReader("Bob moved to Lisbon.")); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	if err := e.PlanExtraction(t.Context()); err != nil {
		t.Fatalf("PlanExtraction() = %v", err)
	}
	switchScope(t, e, allScope(t, e).ID, false)

	items, err := (<-queue).TakeWork(t.Context(), 10, mnemonic.WorkFilter{
		Types: []mnemonic.WorkType{mnemonic.WorkTypeExtract},
	})
	if err != nil {
		t.Fatalf("TakeWork() = %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("took %d pieces of extraction work, want 1", len(items))
	}
	if err := items[0].Run(t.Context()); err != nil {
		t.Fatalf("Run() = %v", err)
	}
	if got := len(x.asked("facts")); got != 0 {
		t.Errorf("the work made %d extraction calls, want none", got)
	}
	if got := count(t, s, `SELECT count(*) FROM facts`); got != 0 {
		t.Errorf("the work wrote %d facts, want none", got)
	}
	if got := count(t, s, `SELECT count(*) FROM pending_extraction WHERE job_id IS NULL`); got != 1 {
		t.Errorf("%d chunks wait with no job, want the chunk the work did not read", got)
	}
}

// A consolidation pass that was queued while a scope was on reads nothing once
// the scope is off. Its facts stay pending.
func TestAConsolidationPassOfAScopeTurnedOffReadsNothing(t *testing.T) {
	s := open(t)
	c := &fakeModel{answer: func(*ask) (any, error) {
		return nil, errors.New("no pass runs over a scope that is off")
	}}
	queue := make(chan mnemonic.WorkQueue, 1)
	e, err := mnemonic.New(s,
		consolidatesWith(c),
		mnemonic.WithoutSweeps(),
		mnemonic.WithWorkDispatcher(func(_ context.Context, q mnemonic.WorkQueue) { queue <- q }),
	)
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	t.Cleanup(func() { e.Close(false) })
	prepare(t, e)
	if err := e.WriteFact(t.Context(), "tenant", mnemonic.WrittenFact{
		Text: "Bob moved to Lisbon", Class: mnemonic.ClassWorld,
	}); err != nil {
		t.Fatalf("WriteFact() = %v", err)
	}
	if err := e.PlanConsolidation(t.Context()); err != nil {
		t.Fatalf("PlanConsolidation() = %v", err)
	}
	switchScope(t, e, allScope(t, e).ID, false)

	items, err := (<-queue).TakeWork(t.Context(), 10, mnemonic.WorkFilter{
		Types: []mnemonic.WorkType{mnemonic.WorkTypeConsolidate},
	})
	if err != nil {
		t.Fatalf("TakeWork() = %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("took %d consolidation passes, want 1", len(items))
	}
	if err := items[0].Run(t.Context()); err != nil {
		t.Fatalf("Run() = %v", err)
	}
	if got := len(c.saw); got != 0 {
		t.Errorf("the pass made %d calls, want none", got)
	}
	if got := count(t, s, `SELECT count(*) FROM facts WHERE consolidated_at IS NULL`); got != 1 {
		t.Errorf("%d facts are pending, want the one fact the pass did not read", got)
	}
}

// A backfill and a reprocess of a scope that is off are refused, and the
// reprocess clears nothing first.
func TestABackfillOfAScopeThatIsOffIsRefused(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	if _, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{
		Tags: []mnemonic.Tag{{Key: "user", Value: "bob"}},
	}, strings.NewReader("before the scope")); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	made, err := e.CreateScope(t.Context(), "tenant", mnemonic.ScopeCreateInput{Name: "User", Key: "user"})
	if err != nil {
		t.Fatalf("CreateScope() = %v", err)
	}
	if !made.ExtractionEnabled || !made.ConsolidationEnabled {
		t.Error("CreateScope() wrote a scope with a layer off, want both on")
	}
	watermark := storedScope(t, s, made.ID).IngestWatermark
	if _, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{
		Tags: []mnemonic.Tag{{Key: "user", Value: "bob"}},
	}, strings.NewReader("after the scope")); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	switchScope(t, e, made.ID, false)

	if err := e.Backfill(t.Context(), "tenant", made.ID, 0); !errors.Is(err, mnemonic.ErrScopeDisabled) {
		t.Errorf("Backfill() = %v, want ErrScopeDisabled", err)
	}
	if err := e.ReprocessScope(t.Context(), "tenant", made.ID); !errors.Is(err, mnemonic.ErrScopeDisabled) {
		t.Errorf("ReprocessScope() = %v, want ErrScopeDisabled", err)
	}
	held := storedScope(t, s, made.ID)
	// A clear would have moved the watermark to the document written after
	// the scope.
	if held.IngestWatermark != watermark {
		t.Errorf("the watermark is %d, want %d: the reprocess cleared the scope",
			held.IngestWatermark, watermark)
	}
}

// A match prefix is compared with the start of a tag, read as the key, a colon
// and the value, so one form covers all the content of a partition, one key, or
// one pair. A document the prefix does not match waits for no pass of the
// scope.
func TestAnUnslicedScopeSelectsByItsMatchPrefix(t *testing.T) {
	cases := []struct {
		name     string
		match    string
		selected int
	}{
		{"an empty prefix", "", 3},
		{"one key", "team:", 2},
		{"part of a value", "team:eng", 1},
		{"a whole pair", "team:engineering", 1},
		{"a value no tag holds", "team:engineers", 0},
		{"a prefix with no colon", "team", 2},
		{"another key", "user:bob", 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := open(t)
			e := newBareEngine(t, s)
			if err := e.CreatePartition(t.Context(), "tenant"); err != nil {
				t.Fatalf("CreatePartition() = %v", err)
			}
			if _, err := e.CreateScope(t.Context(), "tenant", mnemonic.ScopeCreateInput{
				Name: "Selected", Kind: mnemonic.ScopeUnsliced,
				Key: "scope", Value: "selected", Match: c.match,
			}); err != nil {
				t.Fatalf("CreateScope() = %v", err)
			}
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
			got := count(t, s, `SELECT count(*) FROM pending_extraction`)
			if got != int64(c.selected) {
				t.Errorf("a match prefix of %q selected %d documents, want %d",
					c.match, got, c.selected)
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
	if err := e.CreatePartition(t.Context(), "tenant"); err != nil {
		t.Fatalf("CreatePartition() = %v", err)
	}
	for _, in := range []mnemonic.ScopeCreateInput{
		{Name: "Team", Key: "team"},
		{Name: "All", Kind: mnemonic.ScopeUnsliced, Key: "scope", Value: "all"},
	} {
		if _, err := e.CreateScope(t.Context(), "tenant", in); err != nil {
			t.Fatalf("CreateScope(%q) = %v", in.Name, err)
		}
	}

	tags := []mnemonic.Tag{
		{Key: "team", Value: "engineering"},
		{Key: "team", Value: "ui"},
		{Key: "user", Value: "bob"},
	}
	if err := e.WriteFact(t.Context(), "tenant", mnemonic.WrittenFact{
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

// Two scopes of a partition never apply the same tag. A sliced scope claims its
// key with no value, and an unsliced scope claims its key and its value
// together.
func TestAPartitionHoldsOneScopeForEachTag(t *testing.T) {
	s := open(t)
	e := newBareEngine(t, s)
	if err := e.CreatePartition(t.Context(), "tenant"); err != nil {
		t.Fatalf("CreatePartition() = %v", err)
	}
	write := func(in mnemonic.ScopeCreateInput) error {
		_, err := e.CreateScope(t.Context(), "tenant", in)
		return err
	}
	if err := write(mnemonic.ScopeCreateInput{Name: "Team", Key: "team"}); err != nil {
		t.Fatalf("the first sliced scope = %v", err)
	}
	if err := write(mnemonic.ScopeCreateInput{Name: "Team again", Key: "team"}); !errors.Is(err, mnemonic.ErrDuplicateScopeKey) {
		t.Errorf("a second sliced scope on one key = %v, want ErrDuplicateScopeKey", err)
	}
	// Two unsliced scopes share a key while their values differ.
	for _, value := range []string{"all", "recent"} {
		if err := write(mnemonic.ScopeCreateInput{
			Name: value, Kind: mnemonic.ScopeUnsliced, Key: "scope", Value: value,
		}); err != nil {
			t.Fatalf("an unsliced scope of scope:%s = %v", value, err)
		}
	}
	if err := write(mnemonic.ScopeCreateInput{
		Name: "All again", Kind: mnemonic.ScopeUnsliced, Key: "scope", Value: "all",
	}); !errors.Is(err, mnemonic.ErrDuplicateScopeKey) {
		t.Errorf("a second unsliced scope of scope:all = %v, want ErrDuplicateScopeKey", err)
	}
}

// Each kind of scope reads its own fields, and a create that fills the fields
// of the other kind is refused before it reaches the store.
func TestCreateScopeReadsTheFieldsOfItsKind(t *testing.T) {
	cases := []struct {
		name string
		in   mnemonic.ScopeCreateInput
	}{
		{"a sliced scope with a tag value", mnemonic.ScopeCreateInput{
			Name: "Team", Key: "team", Value: "engineering"}},
		{"a sliced scope with a match prefix", mnemonic.ScopeCreateInput{
			Name: "Team", Key: "team", Match: "team:"}},
		{"an unsliced scope with no tag value", mnemonic.ScopeCreateInput{
			Name: "All", Kind: mnemonic.ScopeUnsliced, Key: "scope"}},
		{"an unsliced scope with white space around its value", mnemonic.ScopeCreateInput{
			Name: "All", Kind: mnemonic.ScopeUnsliced, Key: "scope", Value: " all "}},
	}
	s := open(t)
	e := newEngine(t, s)
	for _, c := range cases {
		if _, err := e.CreateScope(t.Context(), "tenant", c.in); err == nil {
			t.Errorf("CreateScope() of %s = nil, want an error", c.name)
		}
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

	e, err := mnemonic.New(s, mnemonic.WithModelProvider(p), mnemonic.WithoutSweeps(),
		mnemonic.WithWorkers(1), mnemonic.WithWorkFailurePolicy(quiet))
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	t.Cleanup(func() { e.Close(false) })
	if err := e.CreatePartition(t.Context(), "tenant"); err != nil {
		t.Fatalf("CreatePartition() = %v", err)
	}
	if _, err := e.CreateScope(t.Context(), "tenant", mnemonic.ScopeCreateInput{
		Name: "All", Kind: mnemonic.ScopeUnsliced, Key: allScopeKey, Value: allScopeValue,
		ExtractionModel: "reader", ConsolidationModel: "writer",
	}); err != nil {
		t.Fatalf("CreateScope() = %v", err)
	}
	if _, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{},
		strings.NewReader("Bob moved to Lisbon.")); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	if err := e.PlanExtraction(t.Context()); err != nil {
		t.Fatalf("PlanExtraction() = %v", err)
	}
	waitFor(t, "the extraction work to leave the queue", func() bool {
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

	e, err := mnemonic.New(s, mnemonic.WithModelProvider(p), mnemonic.WithoutSweeps(),
		mnemonic.WithWorkers(1), mnemonic.WithWorkFailurePolicy(quiet))
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	t.Cleanup(func() { e.Close(false) })
	if err := e.CreatePartition(t.Context(), "tenant"); err != nil {
		t.Fatalf("CreatePartition() = %v", err)
	}
	for _, in := range []mnemonic.ScopeCreateInput{
		{Name: "User", Key: "user", ExtractionModel: "fast"},
		{Name: "Team", Key: "team", ExtractionModel: "careful"},
	} {
		if _, err := e.CreateScope(t.Context(), "tenant", in); err != nil {
			t.Fatalf("CreateScope(%q) = %v", in.Name, err)
		}
	}
	if _, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{
		Tags: []mnemonic.Tag{{Key: "user", Value: "bob"}, {Key: "team", Value: "eng"}},
	}, strings.NewReader("Bob moved to Lisbon.")); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	if err := e.PlanExtraction(t.Context()); err != nil {
		t.Fatalf("PlanExtraction() = %v", err)
	}
	waitFor(t, "the extraction work to leave the queue", func() bool {
		return count(t, s, `SELECT count(*) FROM jobs WHERE type = 'extract'`) == 0
	})

	// Two scopes with different models make two calls, and each scope holds the
	// facts of the model it named.
	for _, c := range []struct{ id, text string }{
		{"fast", "the fast model read it"},
		{"careful", "the careful model read it"},
	} {
		got := count(t, s, `SELECT count(*) FROM facts f JOIN scopes s ON s.id = f.scope_id
			WHERE s.extraction_model = ? AND f.text = ?`, c.id, c.text)
		if got != 1 {
			t.Errorf("the scope of the model %q holds %d facts of %q, want the one it read",
				c.id, got, c.text)
		}
	}
}

// The two layers of a scope are enabled by themselves. Extraction that is off
// queues no chunk while consolidation keeps folding the facts that are there.
func TestEachLayerOfAScopeIsEnabledOnItsOwn(t *testing.T) {
	s := open(t)
	c := &fakeModel{answer: func(*ask) (any, error) {
		return nil, errors.New("no pass runs over a layer that is off")
	}}
	e := consolidating(t, s, consolidatesWith(c))
	all := allScope(t, e)

	// Extraction off: an ingest queues no chunk for the scope.
	switchLayer(t, e, all.ID, model.UsageTypeExtraction, false)
	conversation(t, e, "conv-1", "a turn while extraction is off")
	if got := count(t, s, `SELECT count(*) FROM pending_extraction`); got != 0 {
		t.Errorf("%d chunks wait for extraction, want none while that layer is off", got)
	}
	// Consolidation is still on, so a written fact takes its row.
	if err := e.WriteFact(t.Context(), "tenant", mnemonic.WrittenFact{
		Text: "Bob ships on Friday", Class: mnemonic.ClassWorld,
	}); err != nil {
		t.Errorf("WriteFact() while extraction is off = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM facts`); got != 1 {
		t.Errorf("%d facts, want the one that was written", got)
	}

	// The other way round: extraction on, consolidation off.
	switchLayer(t, e, all.ID, model.UsageTypeExtraction, true)
	switchLayer(t, e, all.ID, model.UsageTypeConsolidation, false)
	conversation(t, e, "conv-2", "a turn while consolidation is off")
	if got := count(t, s, `SELECT count(*) FROM pending_extraction`); got == 0 {
		t.Error("no chunk waits for extraction, want the turn that arrived while it was on")
	}
	// The scope takes no row of it while its consolidation is off, so the fact
	// is kept under no scope. It is still remembered, and nothing distills it.
	if err := e.WriteFact(t.Context(), "tenant", mnemonic.WrittenFact{
		Text: "Bob ships on Monday", Class: mnemonic.ClassWorld,
	}); err != nil {
		t.Errorf("WriteFact() while consolidation is off = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM facts WHERE scope_id IS NULL`); got != 1 {
		t.Errorf("%d facts of no scope, want the one written while consolidation was off", got)
	}
	// A backfill queues extraction, so it runs while that layer is on.
	if err := e.Backfill(t.Context(), "tenant", all.ID, 0); err != nil {
		t.Errorf("Backfill() while extraction is on = %v", err)
	}
	// A pass of that one scope is refused while its consolidation is off.
	if _, err := e.ConsolidateScope(t.Context(), "tenant", all.ID); !errors.Is(err, mnemonic.ErrScopeDisabled) {
		t.Errorf("ConsolidateScope() while consolidation is off = %v, want ErrScopeDisabled", err)
	}
}

// The match prefix of an unsliced scope changes, because no record carries it.
// The key and the value do not, and a sliced scope takes no prefix at all.
func TestAMatchPrefixChangesAndASlicedScopeTakesNone(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	all := allScope(t, e)

	got, err := e.UpdateScope(t.Context(), "tenant", all.ID,
		mnemonic.ScopeUpdate{Match: optional.Of("team:")})
	if err != nil {
		t.Fatalf("UpdateScope() of a match prefix = %v", err)
	}
	if got.Match != "team:" || got.Key != allScopeKey || got.Value != allScopeValue {
		t.Errorf("UpdateScope() = %+v, want the new prefix and the tag it was created with", got)
	}

	// The new prefix selects the documents that ingest reads after it.
	if _, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{
		Tags: []mnemonic.Tag{{Key: "user", Value: "bob"}}, Indexing: mnemonic.IndexNone,
	}, strings.NewReader("a turn the prefix passes over")); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	if n := count(t, s, `SELECT count(*) FROM pending_extraction`); n != 0 {
		t.Errorf("%d chunks wait for the scope, want none that its prefix passes over", n)
	}
	if _, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{
		Tags: []mnemonic.Tag{{Key: "team", Value: "eng"}}, Indexing: mnemonic.IndexNone,
	}, strings.NewReader("a turn the prefix matches")); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	if n := count(t, s, `SELECT count(*) FROM pending_extraction`); n != 1 {
		t.Errorf("%d chunks wait for the scope, want the one its prefix matches", n)
	}

	// A sliced scope selects by its key, so it takes no match prefix.
	sliced, err := e.CreateScope(t.Context(), "tenant",
		mnemonic.ScopeCreateInput{Name: "Team", Key: "team"})
	if err != nil {
		t.Fatalf("CreateScope() = %v", err)
	}
	if _, err := e.UpdateScope(t.Context(), "tenant", sliced.ID,
		mnemonic.ScopeUpdate{Match: optional.Of("team:")}); err == nil {
		t.Error("UpdateScope() of a match prefix on a sliced scope = nil, want an error")
	}
}
