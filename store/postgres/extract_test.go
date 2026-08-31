package postgres

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/partite-ai/mnemonic"
	"github.com/partite-ai/optional"

	"github.com/partite-ai/mnemonic/provider/embedding"
	"github.com/partite-ai/mnemonic/store"
)

// extracting returns a model that answers every extraction call with the facts
// given, and answers every other call with nothing.
func extracting(facts ...factOut) *fakeModel {
	return &fakeModel{answer: func(a *ask) (any, error) {
		if a.Name != "facts" {
			return nil, nil
		}
		return factsOut{Facts: facts}, nil
	}}
}

func TestExtractionWritesFactsForTheChunk(t *testing.T) {
	s := open(t)
	x := extracting(
		factOut{
			Text:     "Bob moved to San Francisco",
			Class:    "world",
			Start:    "2015-03-01",
			End:      "2015-03-31",
			Entities: []string{"Bob", "San Francisco"},
			Labels:   map[string]any{"topic": "home"},
		},
		factOut{
			Text:     "Bob lives in San Francisco",
			Class:    "world",
			Entities: []string{"Bob"},
		},
	)

	queue := make(chan mnemonic.WorkQueue, 1)
	e, err := mnemonic.New(s,
		mnemonic.WithExtractionModel(x),
		mnemonic.WithAgentName("Ada"),
		mnemonic.WithoutSweeps(),
		mnemonic.WithWorkDispatcher(func(_ context.Context, q mnemonic.WorkQueue) { queue <- q }))
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	t.Cleanup(func() { e.Close(false) })

	// The global scope declares the vocabulary, so the label survives.
	declareVocabulary(t, s, []store.Label{{
		Key:    "topic",
		Values: []store.LabelValue{{Value: "home"}, {Value: "work"}},
	}})

	said := time.Date(2024, 3, 15, 12, 0, 0, 0, time.UTC)
	if _, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{
		Time:    said,
		Speaker: &mnemonic.Speaker{Name: "Bob", Role: mnemonic.SpeakerExternal},
	}, strings.NewReader("I moved to SF in March 2015.")); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	if err := e.PlanExtraction(t.Context()); err != nil {
		t.Fatalf("PlanExtraction() = %v", err)
	}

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

	// The request carried both parts of the prompt and the context of the turn.
	if len(x.saw) != 1 {
		t.Fatalf("made %d calls, want 1", len(x.saw))
	}
	held := x.saw[0]
	if held.Instructions == "" {
		t.Error("the call carried no instructions from mnemonic")
	}
	// Each chunk of the window carries its own speaker and its own date, so the
	// call names no one speaker and no one date of the whole.
	source := sourceText.FindStringSubmatch(held.Input)
	if source == nil {
		t.Fatalf("the call reads no source text:\n%s", held.Input)
	}
	for _, want := range []string{`speaker="Bob"`, `observed="` + said.Format("Monday, January 2 2006") + `"`} {
		if !strings.Contains(source[0], want) {
			t.Errorf("the chunk to read is %q, want it to carry %s", source[0], want)
		}
	}

	// The facts landed, each holding the text the model wrote.
	if got := count(t, s, "SELECT count(*) FROM facts"); got != 2 {
		t.Fatalf("%d facts, want 2", got)
	}
	if got := count(t, s, "SELECT count(*) FROM facts WHERE text = $1",
		"Bob moved to San Francisco"); got != 1 {
		t.Error("the fact does not hold the text of the claim")
	}
	if got := count(t, s, "SELECT count(*) FROM facts WHERE origin = $1", string(store.OriginInferred)); got != 2 {
		t.Errorf("%d inferred facts, want both", got)
	}

	// A label became an entity that its key qualifies.
	if got := count(t, s, "SELECT count(*) FROM entities WHERE normalized_name = $1", "topic:home"); got != 1 {
		t.Error("the label made no entity named topic:home")
	}
	if got := count(t, s, "SELECT count(*) FROM entities"); got != 3 {
		t.Errorf("%d entities, want Bob, San Francisco and the label", got)
	}
	// Bob is named on both facts, so he is mentioned twice.
	if got := count(t, s, "SELECT mentions FROM entities WHERE normalized_name = $1", "bob"); got != 2 {
		t.Errorf("Bob has %d mentions, want 2", got)
	}

	// The work left the queue.
	if got := count(t, s, "SELECT count(*) FROM jobs WHERE type = 'extract'"); got != 0 {
		t.Errorf("%d extraction jobs left, want none", got)
	}
}

func TestAnEngineWithNoExtractorLeavesTheWork(t *testing.T) {
	s := open(t)
	queue := make(chan mnemonic.WorkQueue, 1)
	e, err := mnemonic.New(s,
		mnemonic.WithWorkFailurePolicy(quiet),
		mnemonic.WithoutSweeps(),
		mnemonic.WithWorkDispatcher(func(_ context.Context, q mnemonic.WorkQueue) { queue <- q }))
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	t.Cleanup(func() { e.Close(false) })

	if _, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{},
		strings.NewReader("Bob moved to San Francisco.")); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	// The planning calls no model, so a process with no extractor still packs
	// the batch and leaves the work for one that can read it.
	if err := e.PlanExtraction(t.Context()); err != nil {
		t.Fatalf("PlanExtraction() = %v", err)
	}
	items, err := (<-queue).TakeWork(t.Context(), 10, mnemonic.WorkFilter{
		Types: []mnemonic.WorkType{mnemonic.WorkTypeExtract},
	})
	if err != nil {
		t.Fatalf("TakeWork() = %v", err)
	}
	if len(items) != 0 {
		t.Errorf("TakeWork() took %d pieces of extraction work with no extractor, want none", len(items))
	}
	if got := count(t, s, "SELECT count(*) FROM facts"); got != 0 {
		t.Errorf("%d facts written without an extractor, want none", got)
	}
	if got := count(t, s, "SELECT count(*) FROM jobs WHERE type = 'extract' AND claimed_by IS NULL AND attempts = 0"); got != 1 {
		t.Errorf("%d extraction jobs wait untouched, want the work kept for a process that can run it", got)
	}
}

func TestRemovingADocumentTakesItsExtractionWithIt(t *testing.T) {
	s := open(t)
	x := extracting(factOut{Text: "something", Class: "world"})
	queue := make(chan mnemonic.WorkQueue, 1)
	e, err := mnemonic.New(s, mnemonic.WithExtractionModel(x),
		mnemonic.WithWorkDispatcher(func(_ context.Context, q mnemonic.WorkQueue) { queue <- q }))
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	t.Cleanup(func() { e.Close(false) })

	id, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{},
		strings.NewReader("Bob moved to San Francisco."))
	if err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	if got := count(t, s, "SELECT count(*) FROM pending_extraction"); got != 1 {
		t.Fatalf("%d chunks wait for extraction after the ingest, want 1", got)
	}
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		return tx.DeleteDocument(ctx, store.DocumentID(id))
	}); err != nil {
		t.Fatalf("DeleteDocument() = %v", err)
	}

	if got := count(t, s, "SELECT count(*) FROM pending_extraction"); got != 0 {
		t.Errorf("%d chunks wait for extraction after the document went, want none", got)
	}
	items, err := (<-queue).TakeWork(t.Context(), 10, mnemonic.WorkFilter{
		Types: []mnemonic.WorkType{mnemonic.WorkTypeExtract},
	})
	if err != nil {
		t.Fatalf("TakeWork() = %v", err)
	}
	if len(items) != 0 {
		t.Errorf("took %d pieces of work for a document that is gone, want none", len(items))
	}
	if len(x.saw) != 0 {
		t.Error("the model was called for a document that is gone")
	}
}

func TestExtractionKeepsAPeriodWithOneEndNearTheDocument(t *testing.T) {
	s := open(t)
	said := time.Date(2025, 3, 14, 0, 0, 0, 0, time.UTC)
	x := extracting(
		factOut{
			// A typo puts both ends at 0219. Neither end is near, so the
			// period came from no content.
			Text: "Bob moved in 0219", Class: "world", Start: "219-03-01",
			End: "219-03-31",
		},
		factOut{
			// It started this month and runs on. The far end is what the
			// content said, so the period is kept whole.
			Text: "Bob is on secondment from March", Class: "world", Start: "2025-03-01",
			End: "9999-12-31",
		},
		factOut{
			// It started long ago and runs to now. The far start is likewise
			// what the content said.
			Text: "The company has traded since 1890", Class: "world", Start: "1890-01-01",
			End: day(said),
		},
	)
	runExtraction(t, s, x, mnemonic.DocumentInput{Time: said}, "Bob said some things.")

	if got := count(t, s, "SELECT count(*) FROM facts"); got != 3 {
		t.Fatalf("%d facts, want all three kept", got)
	}
	if got := count(t, s, "SELECT count(*) FROM facts WHERE period_start IS NULL"); got != 1 {
		t.Errorf("%d facts lost their period, want the one whose ends are both far", got)
	}
	// The two with one end near keep both ends as the model gave them.
	if got := count(t, s, "SELECT count(*) FROM facts WHERE period_end > $1",
		time.Date(9000, 1, 1, 0, 0, 0, 0, time.UTC)); got != 1 {
		t.Errorf("%d facts kept a far end beside a near start, want 1", got)
	}
	if got := count(t, s, "SELECT count(*) FROM facts WHERE period_start < $1",
		time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC)); got != 1 {
		t.Errorf("%d facts kept a far start beside a near end, want 1", got)
	}
}

func TestExtractionDropsALabelTheScopeDidNotDeclare(t *testing.T) {
	s := open(t)
	x := extracting(factOut{
		Text: "something", Class: "world", Labels: map[string]any{"topic": "invented", "colour": "blue"},
	})
	// The global scope declares no vocabulary at all, so both are invented.
	runExtraction(t, s, x, mnemonic.DocumentInput{}, "Bob said some things.")

	if got := count(t, s, "SELECT count(*) FROM entities"); got != 0 {
		t.Errorf("%d entities, want none from labels the scope never declared", got)
	}
	if got := count(t, s, "SELECT count(*) FROM facts"); got != 1 {
		t.Errorf("%d facts, want the fact kept without its labels", got)
	}
}

// declareVocabulary gives the global scope of the partition a vocabulary.
func declareVocabulary(t *testing.T, s *Store, labels []store.Label) {
	t.Helper()
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		if err := tx.EnsurePartition(ctx); err != nil {
			return err
		}
		all, err := tx.Scopes(ctx)
		if err != nil {
			return err
		}
		for _, sc := range all {
			if sc.IsGlobal() {
				return tx.UpdateScope(ctx, sc.ID,
					store.ScopeUpdate{Labels: optional.Of(labels)})
			}
		}
		return errors.New("the partition holds no global scope")
	}); err != nil {
		t.Fatalf("declare a vocabulary = %v", err)
	}
}

// runExtraction ingests one document and runs the extraction work it queues.
func runExtraction(t *testing.T, s *Store, x *fakeModel, d mnemonic.DocumentInput, content string, opts ...mnemonic.Option) {
	t.Helper()
	queue := make(chan mnemonic.WorkQueue, 1)
	e, err := mnemonic.New(s, append([]mnemonic.Option{
		mnemonic.WithExtractionModel(x),
		mnemonic.WithoutSweeps(),
		mnemonic.WithWorkDispatcher(func(_ context.Context, q mnemonic.WorkQueue) { queue <- q }),
	}, opts...)...)
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	// The store takes as many claimants as the tests open, and each takes the
	// work it claims. An engine left running here would take the work of the
	// engine that a test drives after it, so this one closes with the function.
	defer e.Close(false)
	if _, err := e.Ingest(t.Context(), "tenant", d, strings.NewReader(content)); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	// The engine plans its work on a schedule, and these tests turn the
	// schedules off and pack what is waiting themselves.
	if err := e.PlanExtraction(t.Context()); err != nil {
		t.Fatalf("PlanExtraction() = %v", err)
	}
	items, err := (<-queue).TakeWork(t.Context(), 10, mnemonic.WorkFilter{
		Types: []mnemonic.WorkType{mnemonic.WorkTypeExtract},
	})
	if err != nil {
		t.Fatalf("TakeWork() = %v", err)
	}
	for _, item := range items {
		if err := item.Run(t.Context()); err != nil {
			t.Fatalf("Run() = %v", err)
		}
	}
}

func TestResolutionJoinsTwoSpellingsOfOneName(t *testing.T) {
	s := open(t)
	// The first call writes Priya Raman. The second names her with a typo,
	// which resolves onto the row that exists rather than making a second.
	runExtraction(t, s, extracting(
		factOut{Text: "Priya Raman leads design systems", Class: "world", Entities: []string{"Priya Raman", "design systems"}},
	), mnemonic.DocumentInput{}, "Priya leads design systems.")

	runExtraction(t, s, extracting(
		factOut{Text: "Priya Raman moved to Lisbon", Class: "world", Entities: []string{"priya  raman", "Lisbon"}},
	), mnemonic.DocumentInput{}, "She moved to Lisbon.")

	if got := count(t, s, "SELECT count(*) FROM entities WHERE normalized_name = $1", "priya raman"); got != 1 {
		t.Errorf("%d rows for Priya Raman, want the second spelling to find the first", got)
	}
	if got := count(t, s, "SELECT mentions FROM entities WHERE normalized_name = $1", "priya raman"); got != 2 {
		t.Errorf("Priya has %d mentions, want both facts counted on one entity", got)
	}
}

func TestResolutionKeepsTwoPeopleWhoShareASurnameApart(t *testing.T) {
	s := open(t)
	runExtraction(t, s, extracting(
		factOut{Text: "John Smith joined", Class: "world", Entities: []string{"John Smith"}},
	), mnemonic.DocumentInput{}, "John joined.")
	runExtraction(t, s, extracting(
		factOut{Text: "Jane Smith joined", Class: "world", Entities: []string{"Jane Smith"}},
	), mnemonic.DocumentInput{}, "Jane joined.")

	if got := count(t, s, "SELECT count(*) FROM entities"); got != 2 {
		t.Errorf("%d entities, want John and Jane kept apart", got)
	}
}

func TestTwoSpellingsThatArriveTogetherBecomeOneEntity(t *testing.T) {
	s := open(t)
	// Neither exists yet, so neither finds the other by lookup. They are
	// compared with each other before either is written.
	runExtraction(t, s, extracting(
		factOut{Text: "GPT-4 was used", Class: "world", Entities: []string{"GPT-4"}},
		factOut{Text: "GPT 4 answered", Class: "world", Entities: []string{"GPT 4"}},
	), mnemonic.DocumentInput{}, "Some things about the model.")

	if got := count(t, s, "SELECT count(*) FROM entities"); got != 1 {
		t.Errorf("%d entities, want two decorations of one name to make one row", got)
	}
}

// Two names that arrive together pass the word gate before they become one
// entity, as they would a month apart. John Smithson and Jane Smithson share a
// surname that carries them over the trigram threshold, and they are two
// people.
func TestTwoPeopleWhoArriveTogetherStayApart(t *testing.T) {
	s := open(t)
	runExtraction(t, s, extracting(
		factOut{Text: "John Smithson joined", Class: "world", Entities: []string{"John Smithson"}},
		factOut{Text: "Jane Smithson joined", Class: "world", Entities: []string{"Jane Smithson"}},
	), mnemonic.DocumentInput{}, "John and Jane joined.")

	if got := count(t, s, "SELECT count(*) FROM entities"); got != 2 {
		t.Errorf("%d entities, want John and Jane kept apart", got)
	}
}

func TestAnEngineTakesNoWorkItCannotRun(t *testing.T) {
	s := open(t)
	// No extractor and no embedder, and the schedules off, so nothing this
	// engine can run. The planning needs no provider, so an engine that keeps
	// its schedules runs that whatever else it holds.
	queue := make(chan mnemonic.WorkQueue, 1)
	e, err := mnemonic.New(s,
		mnemonic.WithoutSweeps(),
		mnemonic.WithWorkDispatcher(func(_ context.Context, q mnemonic.WorkQueue) { queue <- q }))
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	t.Cleanup(func() { e.Close(false) })
	if _, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{},
		strings.NewReader("Bob moved to San Francisco.")); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}

	q := <-queue
	// Neither a filter that takes everything nor one that names the work takes
	// any of it.
	for _, f := range []mnemonic.WorkFilter{
		{},
		{Types: []mnemonic.WorkType{mnemonic.WorkTypeExtract, mnemonic.WorkTypeEmbed}},
	} {
		items, err := q.TakeWork(t.Context(), 10, f)
		if err != nil {
			t.Fatalf("TakeWork(%v) = %v", f, err)
		}
		if len(items) != 0 {
			t.Errorf("TakeWork(%v) took %d pieces of work with no provider for any of it, want none", f, len(items))
		}
	}
	if got := count(t, s, "SELECT count(*) FROM jobs WHERE claimed_by IS NOT NULL"); got != 0 {
		t.Errorf("%d jobs are claimed, want none", got)
	}
	// The work is untouched, so a process that has an extractor still runs it
	// at once rather than after whatever delay a failure policy chose.
	if got := count(t, s, "SELECT count(*) FROM pending_extraction WHERE job_id IS NULL"); got != 1 {
		t.Errorf("%d chunks wait for extraction, want the one left alone", got)
	}
}

// sourceText matches the tag that holds the chunk one call reads.
var sourceText = regexp.MustCompile(`<source_text[^>]*>`)

func TestAFactKeepsTheTagsOfTheContentItCameFrom(t *testing.T) {
	s := open(t)
	runExtraction(t, s, extracting(
		factOut{Text: "Bob moved to Lisbon", Class: "world"},
	), mnemonic.DocumentInput{
		Indexing: mnemonic.IndexNone,
		Tags: []mnemonic.Tag{
			{Key: "user", Value: "bob"},
			{Key: "project", Value: "localization"},
		},
	}, "Bob moved to Lisbon.")

	// A chunk carries the tags of its document, and a fact carries the tags of
	// its chunk with the tag of its scope. This is what a removal by tag and a
	// recall on a tag read.
	var got []string
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		held, err := tx.ListFacts(ctx, store.FactSearch{})
		if err != nil {
			return err
		}
		if len(held.Records) != 1 {
			t.Fatalf("%d facts, want the one that extraction wrote", len(held.Records))
		}
		for _, tag := range held.Records[0].Tags {
			got = append(got, tag.Key+":"+tag.Value)
		}
		return nil
	}); err != nil {
		t.Fatalf("read the fact: %v", err)
	}
	slices.Sort(got)
	want := []string{"$$scope:global", "project:localization", "user:bob"}
	if !slices.Equal(got, want) {
		t.Errorf("the fact carries %v, want %v", got, want)
	}
}

// A batch whose facts the embedder will not take writes none of them. A fact
// is written with its vectors or not at all, so the work fails and stays in
// the queue to run again.
func TestABatchWhoseFactsCannotBeEmbeddedWritesNone(t *testing.T) {
	s := open(t)
	em := &haltingEmbedder{stopped: true}
	runExtraction(t, s, extracting(
		factOut{Text: "Bob moved to Lisbon", Class: "world", Entities: []string{"Bob"}},
	), mnemonic.DocumentInput{Indexing: mnemonic.IndexNone, Time: time.Now()}, "a turn",
		mnemonic.WithEmbedder(em), mnemonic.WithWorkFailurePolicy(quiet))

	if got := count(t, s, `SELECT count(*) FROM facts`); got != 0 {
		t.Errorf("%d facts, want none: the embedder was down", got)
	}
	if got := count(t, s, `SELECT count(*) FROM jobs WHERE type = 'embed' AND subject_type = 'fact'`); got != 0 {
		t.Errorf("%d embedding jobs for facts, want none", got)
	}
	if got := count(t, s, `SELECT count(*) FROM jobs WHERE type = 'extract' AND attempts = 1`); got != 1 {
		t.Errorf("%d extraction jobs that failed one time, want the batch back in the queue", got)
	}
}

// a requestEmbedder keeps how many texts each request held.
type requestEmbedder struct {
	mu    sync.Mutex
	sizes []int
}

func (r *requestEmbedder) Format() embedding.Format {
	return embedding.Format{Model: "requests", Dimensions: 3}
}

func (r *requestEmbedder) Embed(_ context.Context, texts []string) (embedding.Result, error) {
	r.mu.Lock()
	r.sizes = append(r.sizes, len(texts))
	r.mu.Unlock()
	vectors := make([][]float32, len(texts))
	for i := range vectors {
		vectors[i] = []float32{1, 0, 0}
	}
	return embedding.Result{Format: r.Format(), Vectors: vectors}, nil
}

// A call finds its facts all at one time, so their texts go to the embedder
// together, in requests no larger than the size an application set.
func TestTheFactsOfACallGoToTheEmbedderTogether(t *testing.T) {
	facts := []factOut{
		{Text: "Bob moved to Lisbon", Class: "world", Entities: []string{"Bob"}},
		{Text: "Bob works at Figma", Class: "world", Entities: []string{"Bob"}},
		{Text: "Bob has a cat", Class: "world", Entities: []string{"Bob"}},
	}
	for _, tt := range []struct {
		name  string
		opts  []mnemonic.Option
		sizes []int
	}{
		{name: "one request", sizes: []int{3}},
		{name: "a size of two", opts: []mnemonic.Option{mnemonic.WithEmbedBatch(2)}, sizes: []int{2, 1}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := open(t)
			em := &requestEmbedder{}
			runExtraction(t, s, extracting(facts...),
				mnemonic.DocumentInput{Indexing: mnemonic.IndexNone, Time: time.Now()}, "a turn",
				append(tt.opts, mnemonic.WithEmbedder(em))...)

			if !slices.Equal(em.sizes, tt.sizes) {
				t.Errorf("the requests held %v texts, want %v", em.sizes, tt.sizes)
			}
			if got := count(t, s,
				`SELECT count(*) FROM embeddings WHERE subject_type = 'fact'`); got != 3 {
				t.Errorf("%d embeddings of facts, want one for each fact", got)
			}
		})
	}
}

// A fact is written with a vector in every format the engine writes, the
// pending one included, so a pending embedder that will not take the facts
// fails the batch as the active one does.
func TestABatchThePendingEmbedderCannotEmbedWritesNone(t *testing.T) {
	s := open(t)
	runExtraction(t, s, extracting(
		factOut{Text: "Bob moved to Lisbon", Class: "world", Entities: []string{"Bob"}},
	), mnemonic.DocumentInput{Indexing: mnemonic.IndexNone, Time: time.Now()}, "a turn",
		mnemonic.WithEmbedder(namedEmbedder{model: "old", size: 3}),
		mnemonic.WithPendingEmbedder(&haltingEmbedder{stopped: true}),
		mnemonic.WithWorkFailurePolicy(quiet))

	if got := count(t, s, `SELECT count(*) FROM facts`); got != 0 {
		t.Errorf("%d facts, want none: the pending embedder was down", got)
	}
	if got := count(t, s, `SELECT count(*) FROM jobs WHERE type = 'embed' AND subject_type = 'fact'`); got != 0 {
		t.Errorf("%d embedding jobs for facts, want none", got)
	}
}

// An engine with no embedder queues no embedding work. A fact of such an
// engine is not waiting for a vector, and a job for one would never run.
func TestAFactOfAnEngineWithNoEmbedderIsQueuedForNothing(t *testing.T) {
	s := open(t)
	runExtraction(t, s, extracting(
		factOut{Text: "Bob moved to Lisbon", Class: "world", Entities: []string{"Bob"}},
	), mnemonic.DocumentInput{Indexing: mnemonic.IndexNone, Time: time.Now()}, "a turn")

	if got := count(t, s, `SELECT count(*) FROM facts`); got != 1 {
		t.Fatalf("%d facts, want the one extraction wrote", got)
	}
	if got := count(t, s,
		`SELECT count(*) FROM jobs WHERE type = 'embed'`); got != 0 {
		t.Errorf("%d embedding jobs, want none from an engine that embeds nothing", got)
	}
}
