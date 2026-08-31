package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mnemonic"
	"github.com/partite-ai/mnemonic/page"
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

	// A second scope of the same key is refused, and so is a key of mnemonic.
	if _, err := e.CreateScope(t.Context(), "tenant",
		mnemonic.ScopeCreateInput{Key: "team", Name: "Another"}); !errors.Is(err, mnemonic.ErrDuplicateScopeKey) {
		t.Errorf("a second scope of one key = %v, want ErrDuplicateScopeKey", err)
	}
	if _, err := e.CreateScope(t.Context(), "tenant",
		mnemonic.ScopeCreateInput{Key: "$$mine", Name: "Reserved"}); !errors.Is(err, mnemonic.ErrReservedTag) {
		t.Errorf("a scope of a reserved key = %v, want ErrReservedTag", err)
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
	if n, err := e.CountScopes(t.Context(), "tenant", mnemonic.ScopeSearch{}); err != nil || n != 2 {
		t.Errorf("CountScopes() = %d, %v, want the global scope and team, and no scope of a refused key", n, err)
	}

	// The scope goes, and the global scope stays.
	if err := e.DeleteScope(t.Context(), "tenant", made.ID); err != nil {
		t.Fatalf("DeleteScope() = %v", err)
	}
	if _, err := e.Scope(t.Context(), "tenant", made.ID); !errors.Is(err, mnemonic.ErrNotFound) {
		t.Errorf("reading a removed scope = %v, want ErrNotFound", err)
	}
}

func TestTheGlobalScopeTakesAnUpdateAndRefusesARemoval(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	// The partition and its global scope exist once something is written.
	conversation(t, e, "conv-1", "hello")

	held, err := e.Scopes(t.Context(), "tenant", mnemonic.ScopeSearch{})
	if err != nil {
		t.Fatalf("Scopes() = %v", err)
	}
	if len(held.Records) != 1 || !held.Records[0].IsGlobal() {
		t.Fatalf("Scopes() = %v, want the global scope of the partition", scopeNames(held))
	}
	global := held.Records[0]
	if global.Name != "Global" {
		t.Errorf("the global scope is called %q, want it named", global.Name)
	}

	if !global.Enabled {
		t.Error("the global scope is off, want it written enabled")
	}
	updated, err := e.UpdateScope(t.Context(), "tenant", global.ID, mnemonic.ScopeUpdate{
		Name:                   optional.Of("Everything"),
		ExtractionInstructions: optional.Of("note the deadlines"),
		Enabled:                optional.Of(false),
	})
	if err != nil {
		t.Fatalf("UpdateScope() of the global scope = %v", err)
	}
	if updated.Enabled || updated.ExtractionInstructions != "note the deadlines" {
		t.Errorf("UpdateScope() = %+v, want the global scope off with its new instructions", updated)
	}
	if err := e.DeleteScope(t.Context(), "tenant", global.ID); err == nil {
		t.Error("DeleteScope() of the global scope = nil, want an error")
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

	// Five scopes: the four written and the global one.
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
	want := []string{"Alpha", "Bravo", "Charlie", "Delta", "Global"}
	if fmt.Sprint(walked) != fmt.Sprint(want) {
		t.Errorf("the pages read %v, want %v", walked, want)
	}

	// The other way round reads the same scopes in reverse.
	down, err := e.Scopes(t.Context(), "tenant", mnemonic.ScopeSearch{Order: page.Descending, Limit: 2})
	if err != nil {
		t.Fatalf("Scopes() = %v", err)
	}
	if got := scopeNames(down); fmt.Sprint(got) != fmt.Sprint([]string{"Global", "Delta"}) {
		t.Errorf("the first page down is %v, want Global and Delta", got)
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

// globalScope returns the global scope of the partition.
func globalScope(t *testing.T, e *mnemonic.Engine) mnemonic.Scope {
	t.Helper()
	held, err := e.Scopes(t.Context(), "tenant", mnemonic.ScopeSearch{})
	if err != nil {
		t.Fatalf("Scopes() = %v", err)
	}
	for _, sc := range held.Records {
		if sc.IsGlobal() {
			return sc
		}
	}
	t.Fatal("the partition holds no global scope")
	return mnemonic.Scope{}
}

// switchScope turns a scope on or off.
func switchScope(t *testing.T, e *mnemonic.Engine, id mnemonic.ScopeID, on bool) {
	t.Helper()
	got, err := e.UpdateScope(t.Context(), "tenant", id, mnemonic.ScopeUpdate{Enabled: optional.Of(on)})
	if err != nil {
		t.Fatalf("UpdateScope() = %v", err)
	}
	if got.Enabled != on {
		t.Fatalf("UpdateScope() = a scope enabled %v, want %v", got.Enabled, on)
	}
}

// A scope that is off gets no work from an ingest and no row of a written fact.
// Content ingested while it is off stays unread for it after it is turned on.
func TestAScopeThatIsOffGetsNoNewWork(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	conversation(t, e, "conv-1", "a turn while the scope is on")
	waiting := count(t, s, `SELECT count(*) FROM pending_extraction`)
	if waiting == 0 {
		t.Fatal("the first turn waits for no scope, want the global scope")
	}
	global := globalScope(t, e)
	switchScope(t, e, global.ID, false)

	conversation(t, e, "conv-2", "a turn while the scope is off")
	if got := count(t, s, `SELECT count(*) FROM pending_extraction`); got != waiting {
		t.Errorf("%d chunks wait for extraction, want the %d of the first turn only", got, waiting)
	}
	err := e.WriteFact(t.Context(), "tenant", mnemonic.WrittenFact{
		Text: "Bob moved to Lisbon", Class: mnemonic.ClassWorld,
	})
	if !errors.Is(err, mnemonic.ErrScopeDisabled) {
		t.Errorf("WriteFact() with every scope off = %v, want ErrScopeDisabled", err)
	}
	if got := count(t, s, `SELECT count(*) FROM facts`); got != 0 {
		t.Errorf("%d facts were written, want none", got)
	}

	switchScope(t, e, global.ID, true)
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
	e := consolidating(t, s, mnemonic.WithConsolidationModel(c))
	conversation(t, e, "conv-1", "a turn to extract")
	if err := e.WriteFact(t.Context(), "tenant", mnemonic.WrittenFact{
		Text: "Bob moved to Lisbon", Class: mnemonic.ClassWorld,
	}); err != nil {
		t.Fatalf("WriteFact() = %v", err)
	}
	global := globalScope(t, e)
	switchScope(t, e, global.ID, false)

	jobs := func(kind store.JobType) int64 {
		return count(t, s, `SELECT count(*) FROM jobs WHERE type = $1`, string(kind))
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
	if _, err := e.ConsolidateScope(t.Context(), "tenant", mnemonic.ScopeID(global.ID)); !errors.Is(err, mnemonic.ErrScopeDisabled) {
		t.Errorf("ConsolidateScope() = %v, want ErrScopeDisabled", err)
	}

	switchScope(t, e, global.ID, true)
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
		mnemonic.WithExtractionModel(x),
		mnemonic.WithoutSweeps(),
		mnemonic.WithWorkDispatcher(func(_ context.Context, q mnemonic.WorkQueue) { queue <- q }),
	)
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	t.Cleanup(func() { e.Close(false) })
	if _, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{},
		strings.NewReader("Bob moved to Lisbon.")); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	if err := e.PlanExtraction(t.Context()); err != nil {
		t.Fatalf("PlanExtraction() = %v", err)
	}
	switchScope(t, e, globalScope(t, e).ID, false)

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
		mnemonic.WithConsolidationModel(c),
		mnemonic.WithoutSweeps(),
		mnemonic.WithWorkDispatcher(func(_ context.Context, q mnemonic.WorkQueue) { queue <- q }),
	)
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	t.Cleanup(func() { e.Close(false) })
	if err := e.WriteFact(t.Context(), "tenant", mnemonic.WrittenFact{
		Text: "Bob moved to Lisbon", Class: mnemonic.ClassWorld,
	}); err != nil {
		t.Fatalf("WriteFact() = %v", err)
	}
	if err := e.PlanConsolidation(t.Context()); err != nil {
		t.Fatalf("PlanConsolidation() = %v", err)
	}
	switchScope(t, e, globalScope(t, e).ID, false)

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
	if !made.Enabled {
		t.Error("CreateScope() wrote a scope that is off, want it enabled")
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
