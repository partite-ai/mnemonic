package postgres

import (
	"strings"
	"testing"
	"time"

	"github.com/partite-ai/mnemonic"
)

// consolidatedInto runs one consolidation pass that answers as the function
// given.
//
// Every observation these tests recall holds more than one fact. A recall
// leaves out an observation under a single fact, because it says what the fact
// says and no more: see [store.RecallFilter.MinFacts].
func consolidatedInto(t *testing.T, s *Store, answer func(a *ask) (any, error), opts ...mnemonic.Option) {
	t.Helper()
	c := &fakeModel{answer: answer}
	e := consolidating(t, s, append(opts, mnemonic.WithConsolidationModel(c))...)
	defer e.Close(false)
	if _, err := e.Consolidate(t.Context(), "tenant"); err != nil {
		t.Fatalf("Consolidate() = %v", err)
	}
}

func TestRecallFindsAnObservationByItsWords(t *testing.T) {
	s := withFacts(t,
		[]factOut{
			{Text: "Bob moved to Lisbon", Class: "world", Entities: []string{"Bob", "Lisbon"}},
			{Text: "Bob rents a flat in Lisbon", Class: "world", Entities: []string{"Bob", "Lisbon"}},
		},
		[]factOut{
			{Text: "The build pipeline runs on Kubernetes",
				Class: "world", Entities: []string{"Kubernetes"}},
			{Text: "The build pipeline runs every night",
				Class: "world", Entities: []string{"Kubernetes"}},
		},
	)
	consolidatedInto(t, s, createByWord("Lisbon"))
	e := newEngine(t, s)

	got, err := e.Recall(t.Context(), "tenant", mnemonic.RecallQuery{
		Query: "Lisbon", Types: []mnemonic.RecordType{mnemonic.RecordObservation}, Budget: 500,
	})
	if err != nil {
		t.Fatalf("Recall() = %v", err)
	}
	if len(got.Records) == 0 || !strings.Contains(got.Records[0].Record.Text, "Lisbon") {
		t.Fatalf("Recall() = %v, want the observation about Lisbon first", recalled(got))
	}
	if len(got.Records[0].Record.Facts) != 2 {
		t.Errorf("the observation names %d facts, want the two under it",
			len(got.Records[0].Record.Facts))
	}
	if got.Records[0].Record.Ref.Type != mnemonic.RecordObservation {
		t.Errorf("the record is a %s, want an observation", got.Records[0].Record.Ref.Type)
	}
}

// A recall leaves out an observation under a single fact, and returns it once a
// second fact joins it. An observation opens under one fact, and under that one
// fact it says what the fact says and no more.
func TestRecallLeavesOutAnObservationUnderOneFactUntilItGrows(t *testing.T) {
	s := withFacts(t, []factOut{
		{Text: "Bob moved to Lisbon", Class: "world", Entities: []string{"Bob", "Lisbon"}},
	})
	consolidatedInto(t, s, createEach)
	e := newEngine(t, s)

	recall := func() []string {
		t.Helper()
		got, err := e.Recall(t.Context(), "tenant", mnemonic.RecallQuery{
			Query: "Lisbon", Types: []mnemonic.RecordType{mnemonic.RecordObservation}, Budget: 500,
		})
		if err != nil {
			t.Fatalf("Recall() = %v", err)
		}
		return recalled(got)
	}
	if got := recall(); len(got) != 0 {
		t.Errorf("Recall() = %v, want nothing while one fact is under the observation", got)
	}

	// A second fact arrives and the pass puts it under the observation.
	runExtraction(t, s, extracting(
		factOut{Text: "Bob rents a flat in Lisbon", Class: "world", Entities: []string{"Bob", "Lisbon"}},
	), mnemonic.DocumentInput{Time: time.Now()}, "another turn")
	consolidatedInto(t, s, func(a *ask) (any, error) {
		if len(a.Observations()) == 0 {
			return nil, nil
		}
		return actionsOut{Dispositions: writes(a.Observations()[0],
			"Bob moved to Lisbon and rents a flat there.", []string{a.Facts()[0]})}, nil
	})
	if got := recall(); len(got) != 1 {
		t.Errorf("Recall() = %v, want the observation now that two facts are under it", got)
	}
}

// A recall that asked for the events under each observation reads the text of
// every temporal fact of that observation twice, once in the timeline and once
// on its own, so the observation takes the place of those facts.
func TestARecallWithTimelinesLeavesOutTheFactsTheTimelineStates(t *testing.T) {
	// The fact holds at a particular time, so it is in the timeline of the
	// observation that collects it.
	when := time.Date(2025, 4, 1, 0, 0, 0, 0, time.UTC)
	s := withFacts(t, []factOut{
		{Text: "Bob moved to Lisbon", Class: "world",
			Start: day(when), End: day(when), Entities: []string{"Bob", "Lisbon"}},
		{Text: "Bob found a flat in Lisbon", Class: "world", Start: day(when), End: day(when), Entities: []string{"Bob", "Lisbon"}},
	})
	consolidatedInto(t, s, createOne)
	e := newEngine(t, s)

	got, err := e.Recall(t.Context(), "tenant", mnemonic.RecallQuery{
		Query:     "Lisbon",
		Types:     []mnemonic.RecordType{mnemonic.RecordObservation, mnemonic.RecordFact},
		Budget:    500,
		Timelines: true,
	})
	if err != nil {
		t.Fatalf("Recall() = %v", err)
	}
	var facts, observations int
	for _, m := range got.Records {
		switch m.Record.Ref.Type {
		case mnemonic.RecordFact:
			facts++
		case mnemonic.RecordObservation:
			observations++
		}
	}
	if observations != 1 {
		t.Errorf("Recall() returned %d observations, want one", observations)
	}
	if facts != 0 {
		t.Errorf("Recall() returned %d facts, want none the timeline already states", facts)
	}
}

// A recall whose budget holds every record the filter allows reads them rather
// than searching, and it returns the same records a search would. The timelines
// come back whatever the budget, and the facts a timeline states are left out
// on both paths.
func TestARecallReturnsTimelinesWhateverItsBudget(t *testing.T) {
	when := time.Date(2025, 4, 1, 0, 0, 0, 0, time.UTC)
	s := withFacts(t, []factOut{
		{Text: "Bob moved to Lisbon", Class: "world",
			Start: day(when), End: day(when), Entities: []string{"Bob", "Lisbon"}},
		{Text: "Bob found a flat in Lisbon", Class: "world", Start: day(when), End: day(when), Entities: []string{"Bob", "Lisbon"}},
	})
	consolidatedInto(t, s, createOne)
	e := newEngine(t, s)

	recall := func(types []mnemonic.RecordType, budget int) mnemonic.Recall[mnemonic.Memory] {
		t.Helper()
		// A recall sorted by date reads every record where the budget holds
		// them, and searches where it does not.
		got, err := e.Recall(t.Context(), "tenant", mnemonic.RecallQuery{
			Query: "Lisbon", Types: types, Sort: mnemonic.SortDate,
			Budget: budget, Timelines: true,
		})
		if err != nil {
			t.Fatalf("Recall() = %v", err)
		}
		return got
	}
	observations := []mnemonic.RecordType{mnemonic.RecordObservation}
	for _, budget := range []int{5000, 1} {
		got := recall([]mnemonic.RecordType(observations), budget)
		if len(got.Records) != 1 {
			t.Fatalf("budget %d: Recall() = %v, want the observation", budget, recalled(got))
		}
		if n := len(got.Records[0].Record.Timeline); n != 2 {
			t.Errorf("budget %d: the observation holds %d events, want its two facts", budget, n)
		}
	}

	got := recall([]mnemonic.RecordType{mnemonic.RecordObservation, mnemonic.RecordFact}, 5000)
	for _, m := range got.Records {
		if m.Record.Ref.Type == mnemonic.RecordFact {
			t.Errorf("Recall() returned the fact %q, which the timeline states", m.Record.Text)
		}
	}
	if got.Spent > got.Budget {
		t.Errorf("Recall() spent %d of a budget of %d", got.Spent, got.Budget)
	}
}

// The stored cost of an observation leaves out its timeline, so a budget that
// holds two observations by their stored cost can be too small for them once
// their events are priced. That recall searches and packs the budget, which
// keeps one of them with its events, and it does not return both.
func TestARecallWhoseTimelinesOverrunTheMeasureSearches(t *testing.T) {
	when := time.Date(2025, 4, 1, 0, 0, 0, 0, time.UTC)
	s := withFacts(t,
		[]factOut{
			{Text: "Bob moved to Lisbon", Class: "world",
				Start: day(when), End: day(when), Entities: []string{"Bob", "Lisbon"}},
			{Text: "Bob found a flat in Lisbon", Class: "world", Start: day(when), End: day(when), Entities: []string{"Bob", "Lisbon"}},
		},
		[]factOut{
			{Text: "Dana visited Lisbon in spring", Class: "world",
				Start: day(when), End: day(when), Entities: []string{"Dana", "Lisbon"}},
			{Text: "Dana toured the Lisbon coast", Class: "world", Start: day(when), End: day(when), Entities: []string{"Dana", "Lisbon"}},
		},
	)
	consolidatedInto(t, s, createByWord("Bob"))
	e := newEngine(t, s)

	// The budget is the stored cost of the two observations, which the
	// measure reads, and their events cost more on top of it.
	stored := int(count(t, s, `SELECT sum(tokens) FROM observations`))
	got, err := e.Recall(t.Context(), "tenant", mnemonic.RecallQuery{
		Query: "Lisbon", Types: []mnemonic.RecordType{mnemonic.RecordObservation},
		Sort: mnemonic.SortDate, Budget: stored, Timelines: true,
	})
	if err != nil {
		t.Fatalf("Recall() = %v", err)
	}
	if n := count(t, s, `SELECT count(*) FROM observations`); n != 2 {
		t.Fatalf("%d observations, want the two this test prices", n)
	}
	if len(got.Records) != 1 {
		t.Fatalf("Recall() = %v for %d tokens of a budget of %d, want the one observation the packing keeps",
			recalled(got), got.Spent, got.Budget)
	}
	for _, m := range got.Records {
		if len(m.Record.Timeline) == 0 {
			t.Errorf("the observation %q holds no events, want its timeline", m.Record.Text)
		}
	}
}

// A recall that asked for no timeline reads each fact one time, so every fact
// competes with the observations on its score and the one that collects it
// takes the place of none of them.
func TestARecallWithNoTimelineKeepsAFactUnderAnObservation(t *testing.T) {
	when := time.Date(2025, 4, 1, 0, 0, 0, 0, time.UTC)
	s := withFacts(t, []factOut{
		{Text: "Bob moved to Lisbon", Class: "world",
			Start: day(when), End: day(when), Entities: []string{"Bob", "Lisbon"}},
		{Text: "Bob found a flat in Lisbon", Class: "world", Start: day(when), End: day(when), Entities: []string{"Bob", "Lisbon"}},
	})
	consolidatedInto(t, s, createOne)
	e := newEngine(t, s)

	got, err := e.Recall(t.Context(), "tenant", mnemonic.RecallQuery{
		Query:  "Lisbon",
		Types:  []mnemonic.RecordType{mnemonic.RecordObservation, mnemonic.RecordFact},
		Budget: 500,
	})
	if err != nil {
		t.Fatalf("Recall() = %v", err)
	}
	var facts, observations int
	for _, m := range got.Records {
		switch m.Record.Ref.Type {
		case mnemonic.RecordFact:
			facts++
		case mnemonic.RecordObservation:
			observations++
		}
	}
	if observations != 1 {
		t.Errorf("Recall() returned %d observations, want one", observations)
	}
	if facts != 2 {
		t.Errorf("Recall() returned %d facts, want the two no timeline states", facts)
	}
}

// A timeline states the temporal facts of an observation, so a fact that holds
// at no particular time is never in one. It is kept even where the recall asked
// for the timelines and an observation collects it.
func TestARecallWithTimelinesKeepsATimelessFactUnderAnObservation(t *testing.T) {
	when := time.Date(2025, 4, 1, 0, 0, 0, 0, time.UTC)
	s := withFacts(t, []factOut{
		{Text: "Bob moved to Lisbon", Class: "world",
			Start: day(when), End: day(when), Entities: []string{"Bob", "Lisbon"}},
		{Text: "Bob speaks of Lisbon fondly", Class: "world", Entities: []string{"Bob", "Lisbon"}},
	})
	consolidatedInto(t, s, createOne)
	e := newEngine(t, s)

	got, err := e.Recall(t.Context(), "tenant", mnemonic.RecallQuery{
		Query:     "Lisbon",
		Types:     []mnemonic.RecordType{mnemonic.RecordObservation, mnemonic.RecordFact},
		Budget:    500,
		Timelines: true,
	})
	if err != nil {
		t.Fatalf("Recall() = %v", err)
	}
	var facts, observations int
	for _, m := range got.Records {
		switch m.Record.Ref.Type {
		case mnemonic.RecordFact:
			facts++
		case mnemonic.RecordObservation:
			observations++
		}
	}
	if observations != 1 {
		t.Errorf("Recall() returned %d observations, want one", observations)
	}
	if facts != 1 {
		t.Errorf("Recall() returned %d facts, want the timeless one that no timeline states", facts)
	}
}

// An observation carries the day the newest content under it was said, and not
// the day consolidation wrote its text. The recency of a record is how old what
// it states is, so an observation written today from content of two years ago
// is as old as that content.
func TestAnObservationCarriesTheDayItsContentWasSaid(t *testing.T) {
	when := time.Date(2023, 7, 17, 0, 0, 0, 0, time.UTC)
	s := withFactsAt(t, when, []factOut{
		{Text: "Bob moved to Lisbon", Class: "world", Entities: []string{"Bob", "Lisbon"}},
		{Text: "Bob rents a flat in Lisbon", Class: "world", Entities: []string{"Bob", "Lisbon"}},
	})
	consolidatedInto(t, s, createOne)
	e := newEngine(t, s)

	got, err := e.Recall(t.Context(), "tenant", mnemonic.RecallQuery{
		Query:  "Lisbon",
		Types:  []mnemonic.RecordType{mnemonic.RecordObservation},
		Budget: 500,
	})
	if err != nil {
		t.Fatalf("Recall() = %v", err)
	}
	if len(got.Records) == 0 {
		t.Fatalf("Recall() returned nothing, want the observation about Lisbon")
	}
	at := got.Records[0].Record.At
	if !at.Equal(when) {
		t.Errorf("the observation carries %v, want %v, the day its content was said", at, when)
	}
}

// A record that shares an entity with the seeds and holds none of the words of
// the query is returned, behind the records that hold them.
func TestTheEntitiesReachAnObservationBehindTheWords(t *testing.T) {
	// The second observation never names Lisbon, and the facts under it share
	// the entity Bob with the first, so the graph is the only search that
	// reaches it.
	s := open(t, WithCommonTerms(1))
	em := mnemonic.WithEmbedder(lisbonEmbedder{})
	for _, set := range [][]factOut{
		{
			{Text: "Bob moved to Lisbon", Class: "world", Entities: []string{"Bob", "Lisbon"}},
			{Text: "Bob rents a flat in Lisbon", Class: "world", Entities: []string{"Bob", "Lisbon"}},
		},
		{
			{Text: "Bob prefers morning meetings", Class: "world", Entities: []string{"Bob"}},
			{Text: "Bob keeps his afternoons clear", Class: "world", Entities: []string{"Bob"}},
		},
	} {
		runExtraction(t, s, extracting(set...),
			mnemonic.DocumentInput{Time: time.Now()}, "a turn of the conversation", em)
	}
	consolidatedInto(t, s, createByWord("Lisbon"), em)
	e := newEngine(t, s, em)

	got, err := e.Recall(t.Context(), "tenant", mnemonic.RecallQuery{
		Query: "Lisbon", Types: []mnemonic.RecordType{mnemonic.RecordObservation}, Budget: 500,
	})
	if err != nil {
		t.Fatalf("Recall() = %v", err)
	}
	var words, entities int = -1, -1
	for i, m := range got.Records {
		if strings.Contains(m.Record.Text, "Lisbon") {
			words = i
		}
		if strings.Contains(m.Record.Text, "morning meetings") {
			entities = i
		}
	}
	if words < 0 {
		t.Fatalf("Recall() = %v, want the observation that holds the word", recalled(got))
	}
	if entities < 0 {
		t.Errorf("Recall() = %v, want the observation the entities of the seeds reach", recalled(got))
	} else if entities < words {
		t.Errorf("Recall() = %v, want the observation that holds the word first", recalled(got))
	}
}
