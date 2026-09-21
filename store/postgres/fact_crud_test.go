package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mnemonic"
	"github.com/partite-ai/mnemonic/page"
	"github.com/partite-ai/mnemonic/store"
)

// factsIn reads every fact of a partition, whatever state it is in.
func factsIn(t *testing.T, s *Store) []store.Fact {
	t.Helper()
	var ids []store.FactID
	for _, id := range numbers(t, s, `SELECT id FROM facts ORDER BY id`) {
		ids = append(ids, store.FactID(id))
	}
	if len(ids) == 0 {
		return nil
	}
	var out []store.Fact
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		out, err = tx.Facts(ctx, ids)
		return err
	}); err != nil {
		t.Fatalf("Facts() = %v", err)
	}
	return out
}

// numbers runs a query that returns a column of numbers.
func numbers(t *testing.T, s *Store, query string) []int64 {
	t.Helper()
	var out []int64
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		for row, err := range tx.(*readTx).conn.Query(ctx, query) {
			if err != nil {
				return err
			}
			var n int64
			if err := row.Scan(&n); err != nil {
				return err
			}
			out = append(out, n)
		}
		return nil
	}); err != nil {
		t.Fatalf("query %q: %v", query, err)
	}
	return out
}

// factOfChunk writes one fact of the first chunk of a document, under a scope
// of the caller's choosing, the way extraction writes one.
func factOfChunk(t *testing.T, s *Store, doc mnemonic.DocumentID, scope store.ScopeID, text string, tags ...store.Tag) store.FactID {
	t.Helper()
	var id store.FactID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		chunks, err := tx.Chunks(ctx, store.DocumentID(doc), store.ChunkSearch{Limit: 1})
		if err != nil {
			return err
		}
		made, err := putFacts(ctx, tx, chunks.Records[0].ID, scope, []store.FactInput{{
			Text: text, Class: store.ClassWorld, Origin: store.OriginInferred, Tokens: 4,
			Tags: tags,
		}})
		if err != nil {
			return err
		}
		id = made[0]
		return nil
	}); err != nil {
		t.Fatalf("write a fact of a chunk: %v", err)
	}
	return id
}

func TestAWrittenFactLandsInEveryScopeItsTagsName(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	declareScope(t, "tenant", mnemonic.Scope{Key: "user", Match: "user"})
	declareScope(t, "tenant", mnemonic.Scope{Key: "team", Match: "team"})

	said := time.Date(2026, 3, 14, 12, 0, 0, 0, time.UTC)
	err := e.WriteFact(t.Context(), "tenant", scopesOf("tenant"), mnemonic.WrittenFact{
		Text:       "Bob prefers meetings in the morning",
		Class:      mnemonic.ClassWorld,
		ObservedAt: said,
		Tags: []mnemonic.Tag{
			{Key: "user", Value: "bob"},
			{Key: "team", Value: "engineering"},
			{Key: "team", Value: "ui"},
			{Key: "cost-center", Value: "foo"},
		},
		Entities: []string{"Bob"},
	})
	if err != nil {
		t.Fatalf("WriteFact() = %v", err)
	}

	// One row for each value of each scope key, and one for the unsliced scope.
	held := factsIn(t, s)
	if len(held) != 4 {
		t.Fatalf("WriteFact() wrote %d facts, want one for each of user:bob, "+
			"team:engineering, team:ui and the unsliced scope", len(held))
	}
	for _, f := range held {
		if f.Origin != store.OriginStated {
			t.Errorf("a written fact has origin %q, want stated", f.Origin)
		}
		if f.Chunk != 0 {
			t.Errorf("a written fact names chunk %d, want none", f.Chunk)
		}
		if f.State != store.FactActive || f.Tokens == 0 || !f.ObservedAt.Equal(said) {
			t.Errorf("fact = %+v, want it active, counted and said when it was said", f)
		}
		if len(f.Entities) != 1 {
			t.Errorf("fact names %d entities, want the one it was given", len(f.Entities))
		}
	}

	// The tag of each pass is on its row: the unsliced row carries the tag of
	// its scope, and the two team rows carry one team tag each. Every row keeps
	// the tags that name no scope.
	var unsliced, single int
	teams := map[string]bool{}
	for _, f := range held {
		var team, center int
		for _, tag := range f.Tags {
			switch {
			case tag.Key == allScopeKey:
				unsliced++
			case tag.Key == "team":
				team++
			case tag.Key == "cost-center":
				center++
			}
		}
		if team == 1 {
			single++
			for _, tag := range f.Tags {
				if tag.Key == "team" {
					teams[tag.Value] = true
				}
			}
		}
		if center != 1 {
			t.Errorf("a fact carries %d cost-center tags, want the one it was given", center)
		}
	}
	if unsliced != 1 {
		t.Errorf("%d facts carry the scope tag, want the one of the unsliced scope", unsliced)
	}
	if single != 2 || !teams["engineering"] || !teams["ui"] {
		t.Errorf("%d facts carry one team tag, covering %v, want two covering both values",
			single, teams)
	}

	// An engine with no embedder writes no vector and queues no work for one.
	if got := count(t, s, `SELECT count(*) FROM jobs WHERE type = 'embed'`); got != 0 {
		t.Errorf("%d embedding jobs, want none from an engine with no embedder", got)
	}
}

func TestAWrittenFactIsRefusedWithoutTextOrClass(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	if err := e.WriteFact(t.Context(), "tenant", scopesOf("tenant"), mnemonic.WrittenFact{
		Class: mnemonic.ClassWorld,
	}); err == nil {
		t.Error("a fact with no text = nil, want an error")
	}
	if err := e.WriteFact(t.Context(), "tenant", scopesOf("tenant"), mnemonic.WrittenFact{
		Text: "something",
	}); err == nil {
		t.Error("a fact of no class = nil, want an error")
	}
	// No tag key is reserved, so a key of any shape is written and matched.
	if err := e.WriteFact(t.Context(), "tenant", scopesOf("tenant"), mnemonic.WrittenFact{
		Text: "something", Class: mnemonic.ClassWorld,
		Tags: []mnemonic.Tag{{Key: "$$scope", Value: "all"}},
	}); err != nil {
		t.Errorf("a fact of the tag key %q = %v, want it written", "$$scope", err)
	}
}

func TestClearingAScopeLeavesTheFactsAnApplicationWrote(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	made := declareScope(t, "tenant", mnemonic.Scope{Key: "user", Match: "user"})
	if err := e.WriteFact(t.Context(), "tenant", scopesOf("tenant"), mnemonic.WrittenFact{
		Text: "Bob prefers mornings", Class: mnemonic.ClassWorld,
		Tags: []mnemonic.Tag{{Key: "user", Value: "bob"}},
	}); err != nil {
		t.Fatalf("WriteFact() = %v", err)
	}
	// A fact of that scope that came from a chunk, which a backfill could
	// write again.
	id, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{
		Tags: []mnemonic.Tag{{Key: "user", Value: "bob"}},
	}, strings.NewReader("Bob said something"))
	if err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	extracted := factOfChunk(t, s, id, store.ScopeID(made.ID), "a fact of a chunk")

	before := count(t, s, `SELECT count(*) FROM facts WHERE scope_id = $1`, string(made.ID))
	if before < 2 {
		t.Fatalf("the scope holds %d facts, want the written one and the extracted one", before)
	}
	if err := e.ClearScope(t.Context(), "tenant", made); err != nil {
		t.Fatalf("ClearScope() = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM facts WHERE id = $1`, int64(extracted)); got != 0 {
		t.Error("ClearScope() left the fact that came from a chunk")
	}
	if got := count(t, s, `SELECT count(*) FROM facts WHERE chunk_id IS NULL`); got == 0 {
		t.Error("ClearScope() removed the fact the application wrote")
	}
}

func TestAListOfFactsPagesFiltersAndSearches(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)

	// Two facts an application wrote, and two that came from a document of a
	// conversation.
	for _, text := range []string{"Bob prefers mornings", "Bob speaks Portuguese"} {
		if err := e.WriteFact(t.Context(), "tenant", scopesOf("tenant"), mnemonic.WrittenFact{
			Text: text, Class: mnemonic.ClassWorld,
			Tags: []mnemonic.Tag{{Key: "user", Value: "bob"}},
		}); err != nil {
			t.Fatalf("WriteFact() = %v", err)
		}
	}
	doc, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{Conversation: "conv-1"},
		strings.NewReader("a turn about Bob"))
	if err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	scope := store.ScopeID(scopesOf("tenant")[0].ID)
	inferred := factOfChunk(t, s, doc, scope, "Bob works on localization")
	merged := factOfChunk(t, s, doc, scope, "Bob works on something")
	markMerged(t, s, merged, inferred)

	// Every fact of the partition, whatever state it is in.
	all, err := e.Facts(t.Context(), "tenant", mnemonic.FactSearch{})
	if err != nil {
		t.Fatalf("Facts() = %v", err)
	}
	if len(all.Records) != 4 || !all.Last {
		t.Fatalf("Facts() returned %d, want the four that were written", len(all.Records))
	}
	if n, err := e.CountFacts(t.Context(), "tenant", mnemonic.FactSearch{}); err != nil || n != 4 {
		t.Errorf("CountFacts() = %d, %v, want 4", n, err)
	}

	// One page at a time reads each fact once.
	var walked int
	var q mnemonic.FactSearch
	q.Limit = 2
	for {
		got, err := e.Facts(t.Context(), "tenant", q)
		if err != nil {
			t.Fatalf("Facts() = %v", err)
		}
		walked += len(got.Records)
		if got.Last {
			break
		}
		q.Cursor = got.Cursor
		if walked > 4 {
			t.Fatal("the pages do not end")
		}
	}
	if walked != 4 {
		t.Errorf("the pages read %d facts, want 4", walked)
	}

	narrow := func(with func(*mnemonic.FactSearch)) []mnemonic.Fact {
		t.Helper()
		var f mnemonic.FactSearch
		with(&f)
		got, err := e.Facts(t.Context(), "tenant", f)
		if err != nil {
			t.Fatalf("Facts() = %v", err)
		}
		return got.Records
	}

	// The search reads the words of a fact.
	if got := narrow(func(f *mnemonic.FactSearch) { f.Search = "portuguese" }); len(got) != 1 {
		t.Errorf("a search for portuguese returned %d facts, want the one that says it", len(got))
	}
	// Origin, state, document and conversation each narrow it.
	if got := narrow(func(f *mnemonic.FactSearch) {
		f.Origin = optional.Of(mnemonic.OriginStated)
	}); len(got) != 2 {
		t.Errorf("the stated facts are %d, want the two that were written", len(got))
	}
	if got := narrow(func(f *mnemonic.FactSearch) {
		f.State = optional.Of(mnemonic.FactMerged)
	}); len(got) != 1 || got[0].ID != mnemonic.FactID(merged) {
		t.Errorf("the merged facts are %v, want the one that was replaced", got)
	}
	if got := narrow(func(f *mnemonic.FactSearch) {
		f.Document = optional.Of(doc)
	}); len(got) != 2 {
		t.Errorf("the facts of the document are %d, want the two of its chunk", len(got))
	}
	if got := narrow(func(f *mnemonic.FactSearch) {
		f.Conversation = optional.Of(mnemonic.ConversationID("conv-1"))
	}); len(got) != 2 {
		t.Errorf("the facts of the conversation are %d, want the two of its document", len(got))
	}
	if got := narrow(func(f *mnemonic.FactSearch) {
		f.Tag = optional.Of(mnemonic.Tag{Key: "user", Value: "bob"})
	}); len(got) != 2 {
		t.Errorf("the facts tagged user:bob are %d, want the two that were written", len(got))
	}
}

// A list that has no limit reads a page of the default size, and the page
// after it reads the rest.
func TestAListWithNoLimitReadsAPageOfTheDefaultSize(t *testing.T) {
	s := open(t)
	chunk, pass := factPartition(t, s)
	in := make([]store.FactInput, DefaultPageSize+1)
	for i := range in {
		in[i] = fact(fmt.Sprintf("fact %d", i), near)
	}
	factsWith(t, s, chunk, pass.Scope, in...)

	var first, rest page.Set[store.Fact]
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		if first, err = tx.ListFacts(ctx, store.FactSearch{}); err != nil {
			return err
		}
		var next store.FactSearch
		next.Cursor = first.Cursor
		rest, err = tx.ListFacts(ctx, next)
		return err
	}); err != nil {
		t.Fatalf("ListFacts() = %v", err)
	}
	if len(first.Records) != DefaultPageSize || first.Last {
		t.Errorf("the first page holds %d facts and last = %v, want %d and a page after it",
			len(first.Records), first.Last, DefaultPageSize)
	}
	if len(rest.Records) != 1 || !rest.Last {
		t.Errorf("the second page holds %d facts and last = %v, want the one left", len(rest.Records), rest.Last)
	}
}

// A read of many facts answers in the order they were named, and leaves out one
// the partition no longer holds.
func TestFactsAreReadByIdentityInTheOrderTheyWereNamed(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	for _, text := range []string{"Bob prefers mornings", "Bob uses the LP-400", "Bob is in Berlin"} {
		if err := e.WriteFact(t.Context(), "tenant", scopesOf("tenant"), mnemonic.WrittenFact{
			Text: text, Class: mnemonic.ClassWorld,
		}); err != nil {
			t.Fatalf("WriteFact() = %v", err)
		}
	}
	written, err := e.Facts(t.Context(), "tenant", mnemonic.FactSearch{})
	if err != nil || len(written.Records) != 3 {
		t.Fatalf("Facts() = %d, %v, want the three written", len(written.Records), err)
	}
	ids := []mnemonic.FactID{
		written.Records[2].ID, written.Records[0].ID, written.Records[1].ID,
	}

	got, err := e.FactsByID(t.Context(), "tenant", ids)
	if err != nil {
		t.Fatalf("FactsByID() = %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("FactsByID() returned %d facts, want 3", len(got))
	}
	for i, want := range ids {
		if got[i].ID != want {
			t.Errorf("fact %d is %d, want the %d that was named there", i, got[i].ID, want)
		}
	}

	if err := e.DeleteFact(t.Context(), "tenant", ids[1]); err != nil {
		t.Fatalf("DeleteFact() = %v", err)
	}
	after, err := e.FactsByID(t.Context(), "tenant", ids)
	if err != nil {
		t.Fatalf("FactsByID() after a removal = %v", err)
	}
	if len(after) != 2 || after[0].ID != ids[0] || after[1].ID != ids[2] {
		t.Errorf("FactsByID() returned %d facts, want the two that remain in order", len(after))
	}
	if none, err := e.FactsByID(t.Context(), "tenant", nil); err != nil || none != nil {
		t.Errorf("FactsByID() of nothing = %v, %v, want no facts", none, err)
	}
}

func TestAFactIsReadAndRemovedByIdentity(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	if err := e.WriteFact(t.Context(), "tenant", scopesOf("tenant"), mnemonic.WrittenFact{
		Text: "Bob prefers mornings", Class: mnemonic.ClassWorld,
	}); err != nil {
		t.Fatalf("WriteFact() = %v", err)
	}
	held, err := e.Facts(t.Context(), "tenant", mnemonic.FactSearch{})
	if err != nil || len(held.Records) != 1 {
		t.Fatalf("Facts() = %d, %v, want the one written", len(held.Records), err)
	}
	id := held.Records[0].ID

	got, err := e.Fact(t.Context(), "tenant", id)
	if err != nil {
		t.Fatalf("Fact() = %v", err)
	}
	if got.Text != "Bob prefers mornings" || got.Origin != mnemonic.OriginStated {
		t.Errorf("Fact() = %+v, want the fact that was written", got)
	}

	if err := e.DeleteFact(t.Context(), "tenant", id); err != nil {
		t.Fatalf("DeleteFact() = %v", err)
	}
	if _, err := e.Fact(t.Context(), "tenant", id); !errors.Is(err, mnemonic.ErrNotFound) {
		t.Errorf("reading a removed fact = %v, want ErrNotFound", err)
	}
	if err := e.DeleteFact(t.Context(), "tenant", id); !errors.Is(err, mnemonic.ErrNotFound) {
		t.Errorf("removing it again = %v, want ErrNotFound", err)
	}
}

// A written fact is embedded in the call and written with a vector in every
// format the engine writes, and no work is queued for it. A fact the embedder
// will not take is not written, and the call returns the error.
func TestAWrittenFactIsEmbeddedInTheCall(t *testing.T) {
	fact := mnemonic.WrittenFact{Text: "Bob prefers morning meetings", Class: mnemonic.ClassWorld}

	s := open(t)
	e := newEngine(t, s,
		mnemonic.WithEmbedder(namedEmbedder{model: "old", size: 3}),
		mnemonic.WithPendingEmbedder(namedEmbedder{model: "new", size: 3}))
	if err := e.WriteFact(t.Context(), "tenant", scopesOf("tenant"), fact); err != nil {
		t.Fatalf("WriteFact() = %v", err)
	}
	facts := count(t, s, `SELECT count(*) FROM facts`)
	if facts == 0 {
		t.Fatal("WriteFact() wrote no fact")
	}
	for _, model := range []string{"old", "new"} {
		if got := count(t, s, `SELECT count(*) FROM embeddings WHERE subject_type = 'fact' AND model = $1`, model); got != facts {
			t.Errorf("%d embeddings in the %s format for %d facts, want one for each", got, model, facts)
		}
	}
	if got := count(t, s, `SELECT count(*) FROM jobs WHERE type = 'embed'`); got != 0 {
		t.Errorf("%d embedding jobs, want none: the fact was embedded in the call", got)
	}

	down := open(t)
	halted := newEngine(t, down, mnemonic.WithEmbedder(&haltingEmbedder{stopped: true}))
	if err := halted.WriteFact(t.Context(), "tenant", scopesOf("tenant"), fact); err == nil {
		t.Error("WriteFact() with an embedder that is down returned no error")
	}
	if got := count(t, down, `SELECT count(*) FROM facts`); got != 0 {
		t.Errorf("%d facts written with an embedder that is down, want none", got)
	}
}

// A fact that no scope takes is kept as it was stated. What an application says
// to remember is remembered, and whether any scope distills it is a question
// for the configuration of the partition.
func TestAWrittenFactThatNoScopeTakesIsKept(t *testing.T) {
	s := open(t)
	e := newBareEngine(t, s)

	// The partition declares one sliced scope and nothing else, so a fact that
	// has no tag with its key selects nothing.
	declareScope(t, "tenant", mnemonic.Scope{
		Kind:  mnemonic.ScopeSliced,
		Key:   "user",
		Match: "user",
	})

	if err := e.WriteFact(t.Context(), "tenant", scopesOf("tenant"), mnemonic.WrittenFact{
		Text:     "The LP-400 is rated for 5000 labels a day",
		Class:    mnemonic.ClassWorld,
		Tags:     []mnemonic.Tag{{Key: "product", Value: "LP-400"}},
		Entities: []string{"LP-400"},
	}); err != nil {
		t.Fatalf("WriteFact() = %v", err)
	}

	// One row, under no scope, with the tags it was given.
	if got := count(t, s, `SELECT count(*) FROM facts`); got != 1 {
		t.Fatalf("%d facts were written, want one", got)
	}
	if got := count(t, s, `SELECT count(*) FROM facts WHERE scope_id IS NULL AND scope_tag_key = ''`); got != 1 {
		t.Errorf("%d facts of no scope, want the one that was written", got)
	}
	if got := count(t, s,
		`SELECT count(*) FROM fact_tags WHERE key = 'product' AND value = 'LP-400'`); got != 1 {
		t.Errorf("%d facts carry the tag they were given, want one", got)
	}

	// A recall reads it like any other fact.
	got, err := e.Recall(t.Context(), "tenant", mnemonic.RecallQuery{
		Query:  "labels a day",
		Types:  []mnemonic.RecordType{mnemonic.RecordFact},
		Budget: 500,
	})
	if err != nil {
		t.Fatalf("Recall() = %v", err)
	}
	if !holdsText(recalled(got), "The LP-400 is rated for 5000 labels a day") {
		t.Errorf("a recall returned %v, want the fact that no scope took", recalled(got))
	}

	// Consolidation never reads it: an observation is written from the facts of
	// one scope, and this fact belongs to none.
	if got := count(t, s, `SELECT count(*) FROM facts
		WHERE scope_id IS NOT NULL AND consolidated_at IS NULL`); got != 0 {
		t.Errorf("%d facts of a scope wait for consolidation, want none", got)
	}
	if err := e.PlanConsolidate(t.Context(), "tenant", scopesOf("tenant")); err != nil {
		t.Fatalf("PlanConsolidation() = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM jobs WHERE type = 'consolidate'`); got != 0 {
		t.Errorf("%d consolidation jobs were queued, want none", got)
	}
}
