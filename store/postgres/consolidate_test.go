package postgres

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/partite-ai/mnemonic"
	"github.com/partite-ai/mnemonic/page"
	"github.com/partite-ai/mnemonic/provider"
	"github.com/partite-ai/mnemonic/provider/embedding"
	"github.com/partite-ai/mnemonic/store"
)

// opens returns the dispositions of an answer that puts the facts named under
// one observation it opens. The first fact opens it and the rest join it, which
// is how one answer puts several facts under one new observation.
func opens(key, topic, text string, facts []string) []dispositionOut {
	return each(facts, actionOut{
		Type: "create_observation", Observation: key, Topic: topic, Text: text,
		Reason: "a test said so",
	})
}

// writes returns the dispositions of an answer that writes the text of an
// observation the call was shown, and puts the facts named under it.
func writes(key, text string, facts []string) []dispositionOut {
	return each(facts, actionOut{
		Type: "edit_observation", Observation: key, Reason: "a test said so",
		Edits: []editOut{{Op: "rewrite", Text: text}},
	})
}

// each returns one disposition for each fact, holding the action given.
func each(facts []string, a actionOut) []dispositionOut {
	out := make([]dispositionOut, 0, len(facts))
	for _, f := range facts {
		out = append(out, dispositionOut{Fact: f, Actions: []actionOut{a}})
	}
	return out
}

// createEach writes one observation for each fact of the call.
func createEach(a *ask) (any, error) {
	var out actionsOut
	for i, key := range a.Facts() {
		out.Dispositions = append(out.Dispositions, dispositionOut{
			Fact: key,
			Actions: []actionOut{{
				Type:        "create_observation",
				Observation: fmt.Sprintf("CREATED-%d", i+1),
				Topic:       key,
				Text:        factText(a.Input, key),
				Reason:      "a test said so",
			}},
		})
	}
	return out, nil
}

// createOne writes one observation for the whole call, and puts every fact of
// it under that observation.
func createOne(a *ask) (any, error) {
	keys := a.Facts()
	if len(keys) == 0 {
		return actionsOut{}, nil
	}
	topic := factText(a.Input, keys[0])
	return actionsOut{Dispositions: opens("CREATED-1", topic, topic, keys)}, nil
}

// createByWord writes one observation for the facts of the call that hold the
// word and one for the facts that do not, so a call over two subjects opens an
// observation for each of them.
func createByWord(word string) func(a *ask) (any, error) {
	return func(a *ask) (any, error) {
		var out actionsOut
		topics := make(map[string]string, 2)
		for _, key := range a.Facts() {
			text := factText(a.Input, key)
			held := "CREATED-2"
			if strings.Contains(text, word) {
				held = "CREATED-1"
			}
			if topics[held] == "" {
				topics[held] = text
			}
			out.Dispositions = append(out.Dispositions, dispositionOut{
				Fact: key,
				Actions: []actionOut{{
					Type: "create_observation", Observation: held,
					Topic: topics[held], Text: topics[held],
					Reason: "a test said so",
				}},
			})
		}
		return out, nil
	}
}

// observationText returns what one observation of a call says, as the message
// writes it.
func observationText(input, key string) string {
	held := regexp.MustCompile(`<existing_observation id="` + regexp.QuoteMeta(key) +
		`"[^>]*>([^<]*)</existing_observation>`).FindStringSubmatch(input)
	if len(held) < 2 {
		return ""
	}
	return held[1]
}

// factText returns what one fact of a call says, as the message writes it.
func factText(input, key string) string {
	held := regexp.MustCompile(`<new_fact id="` + regexp.QuoteMeta(key) +
		`"[^>]*>([^<]*)</new_fact>`).FindStringSubmatch(input)
	if len(held) < 2 {
		return ""
	}
	return held[1]
}

// withFacts ingests turns, extracts the facts of each, and returns the store.
func withFacts(t *testing.T, facts ...[]factOut) *Store {
	t.Helper()
	return withFactsAt(t, time.Now(), facts...)
}

// withFactsAt is withFacts for turns that were said on one day.
func withFactsAt(t *testing.T, at time.Time, facts ...[]factOut) *Store {
	t.Helper()
	s := open(t, WithCommonTerms(1))
	for _, set := range facts {
		runExtraction(t, s, extracting(set...),
			mnemonic.DocumentInput{Time: at}, "a turn of the conversation")
	}
	return s
}

// observations returns the text of every observation of the partition.
func observations(t *testing.T, s *Store) []string {
	t.Helper()
	var out []string
	err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		for row, err := range tx.(*readTx).conn.Query(ctx,
			"SELECT text FROM observations ORDER BY id") {
			if err != nil {
				return err
			}
			var text string
			if err := row.Scan(&text); err != nil {
				return err
			}
			out = append(out, text)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("read the observations: %v", err)
	}
	return out
}

func TestConsolidationWritesObservationsAndMarksTheFacts(t *testing.T) {
	s := withFacts(t, []factOut{
		{Text: "Bob moved to Lisbon", Class: "world", Entities: []string{"Bob", "Lisbon"}},
		{Text: "Bob works at Figma", Class: "world", Entities: []string{"Bob", "Figma"}},
	})
	c := &fakeModel{answer: createEach}
	e := consolidating(t, s, consolidatesWith(c))

	got, err := runPasses(t, e, "tenant")
	if err != nil {
		t.Fatalf("Consolidate() = %v", err)
	}
	if got.Created != 2 || got.Facts != 2 || got.Batches != 1 {
		t.Errorf("Consolidate() = %+v, want two observations from one batch", got)
	}
	if len(observations(t, s)) != 2 {
		t.Errorf("the store holds %v, want two observations", observations(t, s))
	}

	// The facts are out of the pending set, so a second pass reads nothing and
	// makes no call.
	calls := len(c.saw)
	again, err := runPasses(t, e, "tenant")
	if err != nil {
		t.Fatalf("Consolidate() = %v", err)
	}
	if again.Batches != 0 || len(c.saw) != calls {
		t.Errorf("the second pass ran %d batches and %d calls, want none",
			again.Batches, len(c.saw)-calls)
	}
}

// Consolidation reads the observations under one fact, which a recall of an
// application leaves out. An observation opens under one fact, and a call that
// could not read it would open a second observation for the same topic.
func TestConsolidationShowsTheObservationsThatTheFactsRecall(t *testing.T) {
	s := withFacts(t, []factOut{
		{Text: "Bob moved to Lisbon", Class: "world", Entities: []string{"Bob", "Lisbon"}},
	})
	first := &fakeModel{answer: createEach}
	e := consolidating(t, s, consolidatesWith(first))
	if _, err := runPasses(t, e, "tenant"); err != nil {
		t.Fatalf("Consolidate() = %v", err)
	}
	// The pool of this engine would claim the pass that the engine below
	// queues, so it closes before that engine runs.
	e.Close(false)

	// A second fact about Lisbon arrives. Its recall returns the observation
	// that the first pass wrote, and the call updates it.
	runExtraction(t, s, extracting(
		factOut{Text: "Bob moved to Lisbon in March 2025", Class: "world", Entities: []string{"Bob", "Lisbon"}}), mnemonic.DocumentInput{Time: time.Now()}, "another turn")

	second := &fakeModel{answer: func(a *ask) (any, error) {
		if len(a.Observations()) == 0 {
			return nil, nil
		}
		return actionsOut{Dispositions: writes(a.Observations()[0],
			"Bob moved to Lisbon in March 2025.", []string{a.Facts()[0]})}, nil
	}}
	e2 := consolidating(t, s, consolidatesWith(second))
	got, err := runPasses(t, e2, "tenant")
	if err != nil {
		t.Fatalf("Consolidate() = %v", err)
	}
	if len(second.saw) != 1 {
		t.Fatalf("the pass made %d calls, want one", len(second.saw))
	}
	if len(second.saw[0].Observations()) == 0 {
		t.Fatalf("the call was shown no observation, want the one about Lisbon")
	}
	// The observation is shown with the topic it was opened with, which a model
	// reads as an attribute of the tag.
	if !strings.Contains(second.saw[0].Input, `topic="`) {
		t.Error("the observation was shown with no topic")
	}
	if got.Updated != 1 {
		t.Errorf("Consolidate() = %+v, want one update", got)
	}
	texts := observations(t, s)
	if len(texts) != 1 || texts[0] != "Bob moved to Lisbon in March 2025." {
		t.Errorf("the store holds %v, want the observation with the new text", texts)
	}
}
func TestACreateThatRepeatsAnObservationIsDropped(t *testing.T) {
	s := withFacts(t, []factOut{
		{Text: "Bob moved to Lisbon", Class: "world", Entities: []string{"Bob"}},
	})
	e := consolidating(t, s, consolidatesWith(&fakeModel{answer: createEach}))
	if _, err := runPasses(t, e, "tenant"); err != nil {
		t.Fatalf("Consolidate() = %v", err)
	}
	runExtraction(t, s, extracting(
		factOut{Text: "Bob moved to Lisbon", Class: "world", Entities: []string{"Bob"}}), mnemonic.DocumentInput{Time: time.Now()}, "another turn")

	// The call writes the text of an observation it was shown, word for word.
	c := &fakeModel{answer: func(a *ask) (any, error) {
		if len(a.Observations()) == 0 {
			return nil, nil
		}
		return actionsOut{Dispositions: opens("CREATED-1", "",
			observationText(a.Input, a.Observations()[0]), []string{a.Facts()[0]})}, nil
	}}
	e2 := consolidating(t, s, consolidatesWith(c))
	got, err := runPasses(t, e2, "tenant")
	if err != nil {
		t.Fatalf("Consolidate() = %v", err)
	}
	if got.Created != 0 {
		t.Errorf("Consolidate() = %+v, want no create", got)
	}
	if texts := observations(t, s); len(texts) != 1 {
		t.Errorf("the store holds %v, want one observation", texts)
	}
}

// refusing returns a model that refuses any call that reads the text it names,
// and answers the rest with one create for each fact.
func refusing(text string) func(a *ask) (any, error) {
	return func(a *ask) (any, error) {
		if strings.Contains(a.Input, text) {
			return nil, &provider.Refusal{Reason: "the content was refused"}
		}
		return createEach(a)
	}
}

// A refusal takes the whole batch out of the pending set. The batch is not
// taken apart to find the fact the model would not read, so a later pass makes
// no call over any of them.
func TestARefusedBatchLeavesThePendingSetWhole(t *testing.T) {
	s := withFacts(t, []factOut{
		{Text: "Bob moved to Lisbon", Class: "world", Entities: []string{"Bob"}},
		{Text: "Bob works at Figma", Class: "world", Entities: []string{"Bob"}},
		{Text: "a claim that the model will not read", Class: "world"},
		{Text: "Bob prefers morning meetings", Class: "world", Entities: []string{"Bob"}},
	})
	c := &fakeModel{answer: refusing("will not read")}
	e := consolidating(t, s, consolidatesWith(c))

	got, err := runPasses(t, e, "tenant")
	if err != nil {
		t.Fatalf("Consolidate() = %v", err)
	}
	if got.Refused != 4 {
		t.Errorf("Consolidate() = %+v, want every fact of the batch refused", got)
	}
	if got.Created != 0 {
		t.Errorf("Consolidate() = %+v, want no create from a refused batch", got)
	}
	if got.Facts != 4 {
		t.Errorf("Consolidate() = %+v, want every fact out of the pending set", got)
	}
	if got.Calls != 1 {
		t.Errorf("Consolidate() = %+v, want the one call that was refused", got)
	}

	// Nothing is pending, so a second pass makes no call at all.
	calls := len(c.saw)
	if _, err := runPasses(t, e, "tenant"); err != nil {
		t.Fatalf("Consolidate() = %v", err)
	}
	if len(c.saw) != calls {
		t.Errorf("the second pass made %d calls, want none", len(c.saw)-calls)
	}

	// RetryRefusedFacts returns them, which is what an application calls once
	// the reason for the refusal is gone.
	c.answer = createEach
	n, err := e.RetryRefusedFacts(t.Context(), "tenant")
	if err != nil {
		t.Fatalf("RetryRefusedFacts() = %v", err)
	}
	if n != 4 {
		t.Errorf("RetryRefusedFacts() = %d, want the four refused facts", n)
	}
	again, err := runPasses(t, e, "tenant")
	if err != nil {
		t.Fatalf("Consolidate() = %v", err)
	}
	if again.Created != 4 {
		t.Errorf("Consolidate() = %+v, want the four facts consolidated", again)
	}
}

// An engine with no consolidation model plans the passes and runs none of them:
// planning calls no model, and an engine takes only the work it can run. The
// passes wait in the queue for a process that holds one.
func TestAnEngineWithNoConsolidatorRunsNoPass(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	consolidated(t, s, "Bob moved to Lisbon")

	if err := e.PlanConsolidate(t.Context(), "tenant", scopesOf("tenant")); err != nil {
		t.Fatalf("PlanConsolidate() = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM jobs WHERE type = 'consolidate'`); got == 0 {
		t.Fatal("no pass was queued, want the pass of the group that holds work")
	}
	items, err := e.TakeWork(t.Context(), 10, mnemonic.WorkFilter{})
	if err != nil {
		t.Fatalf("TakeWork() = %v", err)
	}
	for _, item := range items {
		if item.Type == mnemonic.WorkTypeConsolidate {
			t.Error("an engine with no consolidation model took a pass")
		}
	}
}

// fourFacts ingests four facts of one group and consolidates them under a
// budget, and returns the calls that the pass made.
func fourFacts(t *testing.T, opts ...mnemonic.Option) []*ask {
	t.Helper()
	s := withFacts(t, []factOut{
		{Text: "Bob moved to Lisbon", Class: "world", Entities: []string{"Bob"}},
		{Text: "Bob works at Figma", Class: "world", Entities: []string{"Bob"}},
		{Text: "Bob plays the cello", Class: "world", Entities: []string{"Bob"}},
		{Text: "Bob keeps bees", Class: "world", Entities: []string{"Bob"}},
	})
	c := &fakeModel{answer: createEach}
	e := consolidating(t, s, append(opts, consolidatesWith(c))...)
	got, err := runPasses(t, e, "tenant")
	if err != nil {
		t.Fatalf("Consolidate() = %v", err)
	}
	if got.Facts != 4 {
		t.Fatalf("Consolidate() = %+v, want every fact consolidated", got)
	}
	return c.saw
}

func TestTheBudgetDecidesHowManyFactsABatchReads(t *testing.T) {
	// A budget that holds everything reads the four facts in one call.
	whole := fourFacts(t)
	if len(whole) != 1 || len(whole[0].Facts()) != 4 {
		t.Errorf("a budget that holds them all made %d calls, want one over four facts", len(whole))
	}

	// A budget of one token has no second fact, so each fact takes a batch of
	// its own and every fact still reaches a call.
	each := fourFacts(t, mnemonic.WithConsolidationBudget(1))
	if len(each) != 4 {
		t.Fatalf("a budget of one token made %d calls, want one for each fact", len(each))
	}
	read := make(map[string]bool)
	for _, held := range each {
		if len(held.Facts()) != 1 {
			t.Errorf("a call read %d facts, want the one the budget held", len(held.Facts()))
		}
		for _, key := range held.Facts() {
			read[factText(held.Input, key)] = true
		}
	}
	if len(read) != 4 {
		t.Errorf("the calls read %d facts between them, want all four", len(read))
	}
}

func TestTheCountIsTheOtherCeilingOnABatch(t *testing.T) {
	got := fourFacts(t, mnemonic.WithConsolidationBatch(2))
	if len(got) != 2 {
		t.Fatalf("a batch of two facts made %d calls, want two", len(got))
	}
	for _, held := range got {
		if len(held.Facts()) != 2 {
			t.Errorf("a call read %d facts, want two", len(held.Facts()))
		}
	}
}

// A batch prices what a fact adds and not what it matched, so an observation
// that two facts recall is read one time and its facts cost one time.
func TestAnObservationTwoFactsRecallIsReadOneTime(t *testing.T) {
	s := withFacts(t, []factOut{
		{Text: "Bob moved to Lisbon", Class: "world", Entities: []string{"Bob"}},
	})
	first := &fakeModel{answer: createEach}
	e := consolidating(t, s, consolidatesWith(first))
	if _, err := runPasses(t, e, "tenant"); err != nil {
		t.Fatalf("Consolidate() = %v", err)
	}
	// The pool of this engine would claim the pass that the engine below
	// queues, so it closes before that engine runs.
	e.Close(false)

	// Two more facts about Lisbon, whose recalls both return that observation.
	runExtraction(t, s, extracting(
		factOut{Text: "Bob moved to Lisbon in March 2025", Class: "world", Entities: []string{"Bob", "Lisbon"}},
		factOut{Text: "Bob lives in Lisbon with his sister", Class: "world", Entities: []string{"Bob", "Lisbon"}}), mnemonic.DocumentInput{Time: time.Now()}, "another turn")

	second := &fakeModel{}
	e2 := consolidating(t, s, consolidatesWith(second))
	if _, err := runPasses(t, e2, "tenant"); err != nil {
		t.Fatalf("Consolidate() = %v", err)
	}
	if len(second.saw) != 1 {
		t.Fatalf("the pass made %d calls, want one over both facts", len(second.saw))
	}
	held := second.saw[0]
	if len(held.Facts()) != 2 {
		t.Fatalf("the call read %d new facts, want both", len(held.Facts()))
	}
	if len(held.Observations()) != 1 {
		t.Errorf("the call was shown %d observations, want the one both facts recalled",
			len(held.Observations()))
	}
	// The facts under an observation are not shown: a call places a fact
	// against what the observations say.
	if observationText(held.Input, held.Observations()[0]) == "" {
		t.Error("the observation was shown with no text")
	}
}

// A fact that one call passes over goes back to the model in a later batch of
// the same pass, so the pass places it rather than leaving it for the next one.
func TestAFactTheAnswerPassedOverIsReadAgain(t *testing.T) {
	s := withFacts(t, []factOut{
		{Text: "Bob moved to Lisbon", Class: "world", Entities: []string{"Bob"}},
		{Text: "Bob works at Figma", Class: "world", Entities: []string{"Bob"}},
	})
	// One create over the first fact of the call, and nothing for the rest.
	first := &fakeModel{answer: func(a *ask) (any, error) {
		return actionsOut{Dispositions: opens("CREATED-1", "Bob",
			factText(a.Input, a.Facts()[0])+".", []string{a.Facts()[0]})}, nil
	}}
	e := consolidating(t, s, consolidatesWith(first))
	got, err := runPasses(t, e, "tenant")
	if err != nil {
		t.Fatalf("Consolidate() = %v", err)
	}
	// The first call took one fact and passed over the other. The pass read the
	// one that was left again, in a batch of its own, and that call took it.
	if got.Facts != 2 || got.Unassigned != 0 {
		t.Fatalf("Consolidate() = %+v, want both facts placed by the one pass", got)
	}
	if len(first.saw) != 2 {
		t.Fatalf("the pass made %d calls, want a second one for the fact left over",
			len(first.saw))
	}
	if len(first.saw[1].Facts()) != 1 {
		t.Errorf("the second call read %d facts, want the one that was passed over",
			len(first.saw[1].Facts()))
	}
	if n := count(t, s, "SELECT count(*) FROM facts WHERE consolidated_at IS NULL"); n != 0 {
		t.Errorf("%d facts are pending, want none", n)
	}
}

// A page that places nothing ends the pass. Another round would read the same
// page and place nothing again, so its facts are left for the next pass and
// reported.
func TestAPageThatPlacesNothingEndsThePass(t *testing.T) {
	s := withFacts(t, []factOut{
		{Text: "Bob moved to Lisbon", Class: "world", Entities: []string{"Bob"}},
	})
	c := &fakeModel{}
	e := consolidating(t, s, consolidatesWith(c))
	got, err := runPasses(t, e, "tenant")
	if err != nil {
		t.Fatalf("Consolidate() = %v", err)
	}
	if got.Facts != 0 || got.Unassigned != 1 {
		t.Errorf("Consolidate() = %+v, want the fact left pending", got)
	}
	if len(c.saw) != 1 {
		t.Errorf("the pass made %d calls, want one", len(c.saw))
	}
	if n := count(t, s, "SELECT count(*) FROM observations"); n != 0 {
		t.Errorf("%d observations, want none", n)
	}
}

func TestARebuildWritesAnObservationAgainFromTheFactsThatRemain(t *testing.T) {
	s := withFacts(t, []factOut{
		{Text: "Bob moved to Lisbon", Class: "world", Entities: []string{"Bob"}},
		{Text: "Bob works at Figma", Class: "world", Entities: []string{"Bob"}},
	})
	// One observation over both facts.
	c := &fakeModel{answer: func(a *ask) (any, error) {
		keys := a.Facts()
		return actionsOut{Dispositions: opens("CREATED-1", "Bob",
			"Bob lives in Lisbon and works at Figma.", keys)}, nil
	}}
	e := consolidating(t, s, consolidatesWith(c))
	if _, err := runPasses(t, e, "tenant"); err != nil {
		t.Fatalf("Consolidate() = %v", err)
	}

	// The fact about Figma is removed, which marks the observation dirty.
	var facts []store.FactID
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		held, err := tx.Observations(ctx, []store.ObservationID{1})
		if err != nil {
			return err
		}
		facts = held[0].Facts
		return nil
	}); err != nil {
		t.Fatalf("read the observation: %v", err)
	}
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		return tx.DeleteFacts(ctx, facts[1:])
	}); err != nil {
		t.Fatalf("DeleteFacts() = %v", err)
	}

	// The rebuild is an ordinary consolidation call: the fact that remains goes
	// in as a new fact, and the call is shown no observation.
	c.answer = func(a *ask) (any, error) {
		if len(a.Facts()) != 1 {
			t.Errorf("the call read %d new facts, want the one that remains", len(a.Facts()))
		}
		if len(a.Observations()) != 0 {
			t.Errorf("the call was shown %d observations, want none", len(a.Observations()))
		}
		return actionsOut{Dispositions: opens("CREATED-1", "Bob",
			"Bob lives in Lisbon.", []string{a.Facts()[0]})}, nil
	}
	if got := rebuilt(t, s, c); got != 1 {
		t.Fatalf("the pass wrote %d observations again, want the one that lost a fact", got)
	}
	if texts := observations(t, s); len(texts) != 1 || texts[0] != "Bob lives in Lisbon." {
		t.Errorf("the store holds %v, want the text of the rebuild", texts)
	}

	// The mark is off, so a later pass writes it again no second time.
	if got := rebuilt(t, s, c); got != 0 {
		t.Errorf("a later pass wrote %d observations again, want none", got)
	}
}

func TestARebuildThatWritesSeveralObservationsSplitsTheOne(t *testing.T) {
	s := withFacts(t, []factOut{
		{Text: "Bob moved to Lisbon", Class: "world", Entities: []string{"Bob"}},
		{Text: "Bob works at Figma", Class: "world", Entities: []string{"Bob"}},
		{Text: "Bob plays the cello", Class: "world", Entities: []string{"Bob"}},
	})
	// One observation over all three facts.
	c := &fakeModel{answer: func(a *ask) (any, error) {
		keys := a.Facts()
		return actionsOut{Dispositions: opens("CREATED-1", "Bob",
			"Bob lives in Lisbon, works at Figma and plays the cello.", keys)}, nil
	}}
	e := consolidating(t, s, consolidatesWith(c))
	if _, err := runPasses(t, e, "tenant"); err != nil {
		t.Fatalf("Consolidate() = %v", err)
	}

	// One fact goes, which marks the observation dirty.
	var facts []store.FactID
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		held, err := tx.Observations(ctx, []store.ObservationID{1})
		if err != nil {
			return err
		}
		facts = held[0].Facts
		return nil
	}); err != nil {
		t.Fatalf("read the observation: %v", err)
	}
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		return tx.DeleteFacts(ctx, facts[2:])
	}); err != nil {
		t.Fatalf("DeleteFacts() = %v", err)
	}

	// The call reads the two facts that remain and writes one observation for
	// each of them, so the one they came out of is replaced.
	c.answer = func(a *ask) (any, error) {
		var out actionsOut
		for i, key := range a.Facts() {
			text := factText(a.Input, key)
			out.Dispositions = append(out.Dispositions,
				opens(fmt.Sprintf("CREATED-%d", i+1), text, text+".", []string{key})...)
		}
		return out, nil
	}
	if got := rebuilt(t, s, c); got != 1 {
		t.Fatalf("the pass wrote %d observations again, want the one that lost a fact", got)
	}
	if texts := observations(t, s); len(texts) != 2 {
		t.Errorf("the store holds %v, want one observation for each fact that remains", texts)
	}
	// The one that was split is gone, and every fact is under one of the two
	// that replaced it.
	if n := count(t, s, "SELECT count(*) FROM observations WHERE id = 1"); n != 0 {
		t.Error("the observation that was split is still there")
	}
	if n := count(t, s, `SELECT count(*) FROM facts f
		WHERE NOT EXISTS (SELECT 1 FROM observation_facts o WHERE o.fact_id = f.id)`); n != 0 {
		t.Errorf("%d facts are under no observation, want none", n)
	}
	// There is nothing left to write again: the observations that replaced the
	// one that was split are new, and nothing marked them.
	if got := rebuilt(t, s, c); got != 0 {
		t.Errorf("a later pass wrote %d observations again, want none", got)
	}
}

func TestAnObservationThatLostItsLastFactIsArchived(t *testing.T) {
	s := withFacts(t, []factOut{
		{Text: "Bob moved to Lisbon", Class: "world", Entities: []string{"Bob"}},
	})
	c := &fakeModel{answer: createEach}
	e := consolidating(t, s, consolidatesWith(c))
	if _, err := runPasses(t, e, "tenant"); err != nil {
		t.Fatalf("Consolidate() = %v", err)
	}

	var facts []store.FactID
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		held, err := tx.Observations(ctx, []store.ObservationID{1})
		if err != nil {
			return err
		}
		facts = held[0].Facts
		return nil
	}); err != nil {
		t.Fatalf("read the observation: %v", err)
	}
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		return tx.DeleteFacts(ctx, facts)
	}); err != nil {
		t.Fatalf("DeleteFacts() = %v", err)
	}

	if got := rebuilt(t, s, c); got != 1 {
		t.Fatalf("the pass wrote %d observations again, want the one that lost a fact", got)
	}
	if texts := observations(t, s); len(texts) != 0 {
		t.Errorf("the store holds %v, want no observation", texts)
	}
	var history []store.ArchivedObservation
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		history, err = tx.ObservationHistory(ctx, 1, 10)
		return err
	}); err != nil {
		t.Fatalf("ObservationHistory() = %v", err)
	}
	if len(history) != 1 {
		t.Errorf("the archive holds %d states, want the one that was ended", len(history))
	}
}

// sameEmbedder puts every text that starts with one word at one point, so two
// texts about Lisbon read as near duplicates and everything else is far away.
type sameEmbedder struct{}

func (sameEmbedder) Format() embedding.Format {
	return embedding.Format{Model: "same", Dimensions: 3}
}

func (sameEmbedder) Embed(_ context.Context, texts []string) (embedding.Result, error) {
	vectors := make([][]float32, len(texts))
	for i, text := range texts {
		switch {
		case strings.Contains(text, "Lisbon"):
			vectors[i] = []float32{1, 0, 0}
		case strings.Contains(text, "Figma"):
			vectors[i] = []float32{0, 1, 0}
		default:
			vectors[i] = []float32{0, 0, 1}
		}
	}
	return embedding.Result{
		Format:  embedding.Format{Model: "same", Dimensions: 3},
		Vectors: vectors,
	}, nil
}

func TestANearDuplicateGoesToASecondCallAndIsFoldedIn(t *testing.T) {
	s := open(t, WithCommonTerms(1))
	em := mnemonic.WithEmbedder(sameEmbedder{})
	runExtraction(t, s, extracting(
		factOut{Text: "Bob moved to Lisbon", Class: "world", Entities: []string{"Bob"}}), mnemonic.DocumentInput{Time: time.Now()}, "a turn", em)

	c := &fakeModel{answer: createEach}
	e := consolidating(t, s, consolidatesWith(c), em)
	if _, err := runPasses(t, e, "tenant"); err != nil {
		t.Fatalf("Consolidate() = %v", err)
	}

	// A second fact, and a call that writes a create rather than an update. Its
	// text lands on the same vector as the observation that is there, so the
	// check at the end of the wave decides between them before either is
	// written.
	runExtraction(t, s, extracting(
		factOut{Text: "Bob now lives in Lisbon", Class: "world", Entities: []string{"Bob"}}), mnemonic.DocumentInput{Time: time.Now()}, "another turn", em)

	c.answer = func(a *ask) (any, error) {
		return actionsOut{Dispositions: opens("CREATED-1", "",
			"Bob now lives in Lisbon", []string{a.Facts()[0]})}, nil
	}
	c.merge = func(a *ask) (any, error) {
		return map[string]any{
			"merge": true, "reason": "a test said so",
			"text": "Bob moved to Lisbon and lives there.",
		}, nil
	}
	// The extraction above opened a claimant of its own, so the pass runs on
	// an engine that is the newest one and can claim the work it queues.
	e = consolidating(t, s, consolidatesWith(c), em)
	got, err := runPasses(t, e, "tenant")
	if err != nil {
		t.Fatalf("Consolidate() = %v", err)
	}
	if len(c.merges()) != 1 {
		t.Fatalf("the pass made %d merge calls, want one", len(c.merges()))
	}
	if got.Merged != 1 || got.Created != 0 || got.Updated != 1 {
		t.Errorf("Consolidate() = %+v, want the create folded into an update", got)
	}
	texts := observations(t, s)
	if len(texts) != 1 || texts[0] != "Bob moved to Lisbon and lives there." {
		t.Errorf("the store holds %v, want the merged text alone", texts)
	}
}

func TestTheGroupsOfOnePageRunTogether(t *testing.T) {
	// A world fact and an experience fact are two groups, because an
	// observation holds only one class.
	s := withFacts(t, []factOut{
		{Text: "Bob moved to Lisbon", Class: "world", Entities: []string{"Bob"}},
		{Text: "I booked the flight for Bob", Class: "experience", Entities: []string{"Bob"}},
	})
	c := &fakeModel{answer: createEach}
	e := consolidating(t, s, consolidatesWith(c))

	got, err := runPasses(t, e, "tenant")
	if err != nil {
		t.Fatalf("Consolidate() = %v", err)
	}
	if got.Batches != 2 || got.Created != 2 {
		t.Errorf("Consolidate() = %+v, want one batch for each class", got)
	}
	// A call carries no class of its own: what the classes decided is which
	// facts share a call. Each of these facts is in a call of its own.
	if len(c.saw) != 2 {
		t.Fatalf("the pass made %d calls, want one for each class", len(c.saw))
	}
	for _, held := range c.saw {
		if len(held.Facts()) != 1 {
			t.Errorf("a call read %d facts, want a call of one class to hold one of them",
				len(held.Facts()))
		}
	}
}

func TestAnUpdateWidensThePeriodOfItsObservation(t *testing.T) {
	moved := time.Date(2015, 3, 1, 0, 0, 0, 0, time.UTC)
	left := time.Date(2019, 6, 1, 0, 0, 0, 0, time.UTC)
	s := open(t, WithCommonTerms(1))
	runExtraction(t, s, extracting(
		factOut{Text: "Bob moved to Lisbon", Class: "world", Entities: []string{"Bob"},
			Start: day(moved)}), mnemonic.DocumentInput{Time: moved}, "a turn")

	c := &fakeModel{answer: createEach}
	e := consolidating(t, s, consolidatesWith(c))
	if _, err := runPasses(t, e, "tenant"); err != nil {
		t.Fatalf("Consolidate() = %v", err)
	}

	runExtraction(t, s, extracting(
		factOut{Text: "Bob left Lisbon", Class: "world", Entities: []string{"Bob"},
			Start: day(left), End: day(left)}), mnemonic.DocumentInput{Time: left}, "another turn")

	c.answer = func(a *ask) (any, error) {
		if len(a.Observations()) == 0 {
			t.Error("the call was shown no observation")
			return nil, nil
		}
		return actionsOut{Dispositions: writes(a.Observations()[0],
			"Bob lived in Lisbon from March 2015 until June 2019.",
			[]string{a.Facts()[0]})}, nil
	}
	// The extraction above opened a claimant of its own, so the pass runs on
	// an engine that is the newest one and can claim the work it queues.
	e = consolidating(t, s, consolidatesWith(c))
	if _, err := runPasses(t, e, "tenant"); err != nil {
		t.Fatalf("Consolidate() = %v", err)
	}

	var held []store.Observation
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		held, err = tx.Observations(ctx, []store.ObservationID{1})
		return err
	}); err != nil {
		t.Fatalf("Observations() = %v", err)
	}
	if len(held) != 1 {
		t.Fatalf("read %d observations, want one", len(held))
	}
	if !held[0].Period.Start.Equal(moved) || !held[0].Period.End.Equal(left) {
		t.Errorf("period = %v, want %v to %v, the union of both facts",
			held[0].Period, moved, left)
	}
	if len(held[0].Facts) != 2 {
		t.Errorf("the observation holds %d facts, want both", len(held[0].Facts))
	}
}

func TestAPassWritesAgainWhatLostAFactBeforeItPlacesNewOnes(t *testing.T) {
	// An observation over two facts loses one of them, so it holds a claim
	// whose fact is gone. A new fact of the same subject arrives before the
	// next pass.
	s := withFacts(t, []factOut{
		{Text: "Bob lives in Lisbon", Class: "world", Entities: []string{"Bob"}},
		{Text: "Bob works at Figma", Class: "world", Entities: []string{"Bob"}},
	})
	c := &fakeModel{answer: func(a *ask) (any, error) {
		keys := a.Facts()
		return actionsOut{Dispositions: opens("CREATED-1", "Bob",
			"Bob lives in Lisbon and works at Figma.", keys)}, nil
	}}
	e := consolidating(t, s, consolidatesWith(c))
	if _, err := runPasses(t, e, "tenant"); err != nil {
		t.Fatalf("Consolidate() = %v", err)
	}

	var facts []store.FactID
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		held, err := tx.Observations(ctx, []store.ObservationID{1})
		if err != nil {
			return err
		}
		facts = held[0].Facts
		return nil
	}); err != nil {
		t.Fatalf("read the observation: %v", err)
	}
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		return tx.DeleteFacts(ctx, facts[1:])
	}); err != nil {
		t.Fatalf("DeleteFacts() = %v", err)
	}
	runExtraction(t, s, extracting(
		factOut{Text: "Bob moved to Porto in June", Class: "world", Entities: []string{"Bob"}}), mnemonic.DocumentInput{Time: time.Now()}, "another turn")

	// The pass writes the observation again first, from the fact that remains,
	// and the wave that places the new fact then reads text that has no
	// claim of the fact that went.
	c.answer = func(a *ask) (any, error) {
		if len(a.Observations()) > 0 {
			return actionsOut{Dispositions: writes(a.Observations()[0],
				"Bob lived in Lisbon. In June he moved to Porto.",
				[]string{a.Facts()[0]})}, nil
		}
		return actionsOut{Dispositions: opens("CREATED-1", "Bob",
			"Bob lived in Lisbon.", a.Facts())}, nil
	}
	// The extraction above opened a claimant of its own, so the pass runs on
	// an engine that is the newest one and can claim the work it queues.
	e = consolidating(t, s, consolidatesWith(c))
	got, err := runPasses(t, e, "tenant")
	if err != nil {
		t.Fatalf("Consolidate() = %v", err)
	}
	if got.Rebuilt != 1 {
		t.Fatalf("Consolidate() = %+v, want the observation that lost a fact written again", got)
	}
	if got.Updated != 1 {
		t.Fatalf("Consolidate() = %+v, want the update that placed the new fact", got)
	}
	if texts := observations(t, s); len(texts) != 1 || strings.Contains(texts[0], "Figma") {
		t.Errorf("the store holds %v, want no claim of the fact that was removed", texts)
	}
	if dirty := dirtyCount(t, s, "1"); dirty != 0 {
		t.Errorf("%d observations are dirty after the pass, want none", dirty)
	}
}

// What a pass reports has to match what it wrote. The numbers are what an
// operator tunes a run by, so a count that drifts from the store is worse than
// no count.
func TestAPassReportsWhatItWrote(t *testing.T) {
	// More facts than one page holds, so the pass reads several pages.
	sets := make([][]factOut, 0, 90)
	for i := range 90 {
		sets = append(sets, []factOut{{
			Text:     fmt.Sprintf("Bob did thing number %d", i),
			Class:    "world",
			Entities: []string{"Bob"},
		}})
	}
	s := withFacts(t, sets...)

	c := &fakeModel{answer: createEach}
	e := consolidating(t, s, consolidatesWith(c))
	got, err := runPasses(t, e, "tenant")
	if err != nil {
		t.Fatalf("Consolidate() = %v", err)
	}

	marked := count(t, s, "SELECT count(*) FROM facts WHERE consolidated_at IS NOT NULL")
	if int64(got.Facts) != marked {
		t.Errorf("Consolidate() reported %d facts, and %d are marked consolidated",
			got.Facts, marked)
	}
	if got.Batches != len(c.saw) {
		t.Errorf("Consolidate() reported %d batches, and the model was called %d times",
			got.Batches, len(c.saw))
	}
	written := count(t, s, "SELECT count(*) FROM observations")
	if int64(got.Created) != written {
		t.Errorf("Consolidate() reported %d created, and the store holds %d observations",
			got.Created, written)
	}
}

// The events of an observation read back oldest first, whatever order they were
// written in, because the time of an event is the time of the fact that states
// it.
func TestTheEventsOfAnObservationReadBackOldestFirst(t *testing.T) {
	s := open(t)
	chunk, pass := factPartition(t, s)

	older := time.Date(2023, 5, 7, 12, 0, 0, 0, time.UTC)
	newer := time.Date(2024, 3, 15, 12, 0, 0, 0, time.UTC)

	// The order of a timeline is the order the claims hold in, and the two
	// facts were said in the other order. A fact with no period holds over no
	// time and belongs to no timeline.
	var facts []store.FactID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		var err error
		facts, err = putFacts(ctx, tx, chunk, pass.Scope, []store.FactInput{
			{Text: "Bob moved to Lisbon", Class: store.ClassWorld, Tokens: 4,
				Origin: store.OriginStated, ObservedAt: newer,
				Period: store.TimeRange{Start: older}, Tags: []store.Tag{{Key: allTag.Key, Value: allTag.Value}}},
			{Text: "Bob moved to Porto", Class: store.ClassWorld, Tokens: 4,
				Origin: store.OriginStated, ObservedAt: older,
				Period: store.TimeRange{Start: newer}, Tags: []store.Tag{{Key: allTag.Key, Value: allTag.Value}}},
			{Text: "Bob speaks Portuguese", Class: store.ClassWorld, Tokens: 4,
				Origin: store.OriginStated, ObservedAt: older, Tags: []store.Tag{{Key: allTag.Key, Value: allTag.Value}}},
		})
		return err
	}); err != nil {
		t.Fatalf("PutFacts() = %v", err)
	}

	var id store.ObservationID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		var err error
		id, err = tx.CreateObservation(ctx, store.ObservationCreate{
			Scope: pass.Scope, ScopeTag: allTag, Topic: "where Bob lives",
			Text: "Bob lives in Porto.", Class: store.ClassWorld, Facts: facts, Tokens: 6,
		})
		return err
	}); err != nil {
		t.Fatalf("CreateObservation() = %v", err)
	}

	var got map[store.ObservationID][]store.TimelineEntry
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		got, err = tx.ObservationTimelines(ctx, []store.ObservationID{id})
		return err
	}); err != nil {
		t.Fatalf("ObservationTimelines() = %v", err)
	}
	held := got[id]
	if len(held) != 2 {
		t.Fatalf("the observation holds %d events, want the two facts that hold over a period",
			len(held))
	}
	if held[0].Text != "Bob moved to Lisbon" || held[1].Text != "Bob moved to Porto" {
		t.Errorf("the events read %v, want the claim that holds first at the front", held)
	}
	if !held[0].At.Equal(newer) {
		t.Errorf("the first event is at %v, want the day the fact that states it was said",
			held[0].At)
	}
	if held[0].Tokens != 4 {
		t.Errorf("the event costs %d tokens, want what the fact costs", held[0].Tokens)
	}

	// Removing the observation removes its events with it: they are the facts
	// under it, and nothing is under it any more.
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		return tx.DeleteObservations(ctx, []store.ObservationID{id})
	}); err != nil {
		t.Fatalf("DeleteObservations() = %v", err)
	}
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		got, err = tx.ObservationTimelines(ctx, []store.ObservationID{id})
		return err
	}); err != nil {
		t.Fatalf("ObservationTimelines() = %v", err)
	}
	if len(got) != 0 {
		t.Errorf("the events of a removed observation read back as %v, want none", got)
	}
}

// A recall that asks for the events pays for them, so a budget that holds the
// text alone returns fewer observations than one that holds both.
func TestARecallThatAsksForEventsPaysForThem(t *testing.T) {
	s := open(t)
	chunk, pass := factPartition(t, s)
	var facts []store.FactID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		var err error
		facts, err = putFacts(ctx, tx, chunk, pass.Scope, []store.FactInput{
			{Text: "Bob moved to Lisbon in March 2025", Class: store.ClassWorld,
				Origin: store.OriginStated, Tokens: 7, ObservedAt: time.Now(),
				Period: store.TimeRange{Start: time.Date(2025, 3, 1, 0, 0, 0, 0, time.UTC)},
				Tags:   []store.Tag{{Key: allTag.Key, Value: allTag.Value}}},
			// A recall leaves out an observation under a single fact, and this
			// one holds at no particular time, so no timeline states it.
			{Text: "Bob likes Lisbon", Class: store.ClassWorld,
				Origin: store.OriginStated, Tokens: 3, ObservedAt: time.Now(),
				Tags: []store.Tag{{Key: allTag.Key, Value: allTag.Value}}},
		})
		return err
	}); err != nil {
		t.Fatalf("PutFacts() = %v", err)
	}
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		_, err := tx.CreateObservation(ctx, store.ObservationCreate{
			Scope: pass.Scope, ScopeTag: allTag, Topic: "where Bob lives",
			Text: "Bob lives in Lisbon.", Class: store.ClassWorld, Facts: facts, Tokens: 5,
		})
		return err
	}); err != nil {
		t.Fatalf("CreateObservation() = %v", err)
	}

	e := newEngine(t, s)
	ask := func(timelines bool) mnemonic.Recall[mnemonic.Memory] {
		t.Helper()
		got, err := e.Recall(t.Context(), "tenant", mnemonic.RecallQuery{
			Query:     "Lisbon",
			Types:     []mnemonic.RecordType{mnemonic.RecordObservation},
			Budget:    1000,
			Timelines: timelines,
		})
		if err != nil {
			t.Fatalf("Recall() = %v", err)
		}
		return got
	}

	without := ask(false)
	if len(without.Records) != 1 {
		t.Fatalf("a recall found %d observations, want the one", len(without.Records))
	}
	if len(without.Records[0].Record.Timeline) != 0 {
		t.Errorf("a recall that asked for no events returned %v",
			without.Records[0].Record.Timeline)
	}

	with := ask(true)
	if len(with.Records) != 1 {
		t.Fatalf("a recall found %d observations, want the one", len(with.Records))
	}
	held := with.Records[0].Record
	if len(held.Timeline) != 1 || held.Timeline[0].Text != "Bob moved to Lisbon in March 2025" {
		t.Fatalf("the observation came back with %v, want its event", held.Timeline)
	}
	if held.Tokens != without.Records[0].Record.Tokens+7 {
		t.Errorf("the observation costs %d tokens, want the text and the event: %d",
			held.Tokens, without.Records[0].Record.Tokens+7)
	}
	if with.Spent <= without.Spent {
		t.Errorf("a recall with events spent %d and one without spent %d, want more",
			with.Spent, without.Spent)
	}
}

// A write that makes an observation longer spends the budget it may grow by,
// and the observation that spends it goes to a split call.
// The text an observation is born with counts against its budget, so an
// observation that one call writes longer than the budget is asked whether it
// can be split on the pass that made it, and not after it has grown by a whole
// budget more.
func TestAnObservationBornOverItsBudgetIsAskedAtOnce(t *testing.T) {
	s := withFacts(t,
		[]factOut{
			{Text: "Bob lives in Lisbon", Class: "world", Entities: []string{"Bob"}},
			{Text: "Bob works at Figma", Class: "world", Entities: []string{"Bob"}},
		})

	c := &fakeModel{answer: func(a *ask) (any, error) {
		keys := a.Facts()
		return actionsOut{Dispositions: opens("CREATED-1", "Bob",
			"Bob lives in Lisbon, where he keeps a flat, and works at Figma.",
			keys)}, nil
	}}
	e := consolidating(t, s, consolidatesWith(c), mnemonic.WithSplitBudget(5))
	if _, err := runPasses(t, e, "tenant"); err != nil {
		t.Fatalf("Consolidate() = %v", err)
	}
	if len(c.splits()) != 1 {
		t.Fatalf("the pass made %d split calls, want the one for the observation it opened",
			len(c.splits()))
	}
	if c.splits()[0].Topic() != "Bob" {
		t.Errorf("the split call read the topic %q", c.splits()[0].Topic())
	}
}

func TestGrowingAnObservationPastTheBudgetAsksWhetherItSplits(t *testing.T) {
	s := withFacts(t,
		[]factOut{{Text: "Bob lives in Lisbon", Class: "world", Entities: []string{"Bob"}}},
		[]factOut{{Text: "Bob works at Figma", Class: "world", Entities: []string{"Bob"}}})

	// The first fact opens an observation of ten tokens, and the second adds
	// twelve more, which is past a budget of twenty.
	c := &fakeModel{answer: func(a *ask) (any, error) {
		if len(a.Observations()) == 0 {
			return actionsOut{Dispositions: opens("CREATED-1", "Bob",
				"Bob lives in Lisbon.", []string{a.Facts()[0]})}, nil
		}
		return actionsOut{Dispositions: writes(a.Observations()[0],
			"Bob lives in Lisbon and works at Figma, where he has worked for years.",
			[]string{a.Facts()[0]})}, nil
	}}
	e := consolidating(t, s, consolidatesWith(c), mnemonic.WithSplitBudget(5))
	got, err := runPasses(t, e, "tenant")
	if err != nil {
		t.Fatalf("Consolidate() = %v", err)
	}
	if len(c.splits()) != 1 {
		t.Fatalf("the pass made %d split calls, want the one for the observation that grew",
			len(c.splits()))
	}
	if len(c.splits()[0].SourceFacts()) != 2 {
		t.Errorf("the split call read %d facts, want both of them", len(c.splits()[0].SourceFacts()))
	}
	if c.splits()[0].Topic() != "Bob" {
		t.Errorf("the split call read the topic %q", c.splits()[0].Topic())
	}
	if got.Split != 0 {
		t.Errorf("Consolidate() = %+v, want no split from a call that decided nothing", got)
	}
}

// A split takes the observation apart, moves the facts and the events with
// them, and returns any fact it left behind to the pending set.
func TestASplitCallTakesAnObservationApart(t *testing.T) {
	s := withFacts(t,
		[]factOut{{Text: "Dana has a beagle named Max", Class: "world", Entities: []string{"Dana", "Max"}}},
		[]factOut{{Text: "Dana has a terrier named Pip", Class: "world", Entities: []string{"Dana", "Pip"}}})

	c := &fakeModel{answer: func(a *ask) (any, error) {
		if len(a.Observations()) == 0 {
			return actionsOut{Dispositions: opens("CREATED-1", "Dana's pets",
				"Dana has a beagle named Max.", []string{a.Facts()[0]})}, nil
		}
		return actionsOut{Dispositions: writes(a.Observations()[0],
			"Dana has a beagle named Max and a terrier named Pip, who go everywhere with her.",
			[]string{a.Facts()[0]})}, nil
	}}
	c.split = func(a *ask) (any, error) {
		under := a.SourceFacts()
		return map[string]any{
			"split": true, "reason": "one topic for each dog",
			"observations": []map[string]any{
				{"topic": "Max the beagle", "text": "Dana has a beagle named Max.",
					"source_facts": []string{under[0]}},
				{"topic": "Pip the terrier", "text": "Dana has a terrier named Pip.",
					"source_facts": []string{under[1]}},
			},
		}, nil
	}
	e := consolidating(t, s, consolidatesWith(c), mnemonic.WithSplitBudget(5))
	got, err := runPasses(t, e, "tenant")
	if err != nil {
		t.Fatalf("Consolidate() = %v", err)
	}
	if got.Split != 1 {
		t.Fatalf("Consolidate() = %+v, want the one split", got)
	}
	topics := map[string]bool{}
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		holders, err := tx.ObservationsOfFacts(ctx, []store.FactID{1, 2})
		if err != nil {
			return err
		}
		var ids []store.ObservationID
		for _, held := range holders {
			ids = append(ids, held...)
		}
		held, err := tx.Observations(ctx, ids)
		for _, o := range held {
			topics[o.Topic] = true
		}
		return err
	}); err != nil {
		t.Fatalf("read the observations: %v", err)
	}
	if !topics["Max the beagle"] || !topics["Pip the terrier"] || topics["Dana's pets"] {
		t.Errorf("the store holds %v, want one observation for each dog", topics)
	}
}

// A consolidation batch reads the vector each fact already holds rather than
// asking for it again. The vector of a fact is the vector of its text, so a
// second call would cost a request and return what the store has.
func TestABatchReadsTheVectorsTheFactsAlreadyHold(t *testing.T) {
	s := open(t)
	chunk, pass := factPartition(t, s)
	format := store.EmbeddingFormat{Model: "test", Dimensions: 3}

	var ids []store.FactID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		var err error
		ids, err = putFacts(ctx, tx, chunk, pass.Scope, []store.FactInput{
			{Text: "Bob moved to Lisbon", Class: store.ClassWorld, Origin: store.OriginStated,
				ObservedAt: time.Now(), Tags: []store.Tag{{Key: allTag.Key, Value: allTag.Value}}, Tokens: 4,
				Embeddings: []store.Embedding{{Format: format, Vector: []float32{1, 0, 0}}}},
			{Text: "Bob works at Figma", Class: store.ClassWorld, Origin: store.OriginStated,
				ObservedAt: time.Now(), Tags: []store.Tag{{Key: allTag.Key, Value: allTag.Value}}, Tokens: 4},
		})
		return err
	}); err != nil {
		t.Fatalf("PutFacts() = %v", err)
	}

	var got map[store.RecordRef]store.Embedding
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		got, err = tx.Embeddings(ctx, format, []store.RecordRef{
			{Type: store.RecordFact, ID: int64(ids[0])},
			{Type: store.RecordFact, ID: int64(ids[1])},
		})
		return err
	}); err != nil {
		t.Fatalf("Embeddings() = %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("read %d embeddings, want the one that was written", len(got))
	}
	held := got[store.RecordRef{Type: store.RecordFact, ID: int64(ids[0])}]
	if held.Format != format {
		t.Errorf("the format is %v, want the one it was written in", held.Format)
	}
	if len(held.Vector) != 3 || held.Vector[0] != 1 {
		t.Errorf("the vector is %v, want the one that was written", held.Vector)
	}
}

// A record that holds embeddings in several formats returns the one in the
// format asked for. The fact below holds two formats of one size, which differ
// by model, and a format of another size.
func TestEmbeddingsReturnsTheFormatAskedFor(t *testing.T) {
	s := open(t)
	chunk, pass := factPartition(t, s)
	held := []store.Embedding{
		{Format: store.EmbeddingFormat{Model: "old", Dimensions: 3}, Vector: []float32{1, 0, 0}},
		{Format: store.EmbeddingFormat{Model: "new", Dimensions: 3}, Vector: []float32{0, 1, 0}},
		{Format: store.EmbeddingFormat{Model: "wide", Dimensions: 4}, Vector: []float32{0, 0, 0, 1}},
	}

	var ids []store.FactID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		var err error
		ids, err = putFacts(ctx, tx, chunk, pass.Scope, []store.FactInput{
			{Text: "Bob moved to Lisbon", Class: store.ClassWorld, Origin: store.OriginStated,
				ObservedAt: time.Now(), Tags: []store.Tag{{Key: allTag.Key, Value: allTag.Value}}, Tokens: 4,
				Embeddings: held},
		})
		return err
	}); err != nil {
		t.Fatalf("PutFacts() = %v", err)
	}
	ref := store.RecordRef{Type: store.RecordFact, ID: int64(ids[0])}

	for _, want := range held {
		var got map[store.RecordRef]store.Embedding
		if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
			var err error
			got, err = tx.Embeddings(ctx, want.Format, []store.RecordRef{ref})
			return err
		}); err != nil {
			t.Fatalf("Embeddings(%v) = %v", want.Format, err)
		}
		e, ok := got[ref]
		if !ok {
			t.Errorf("Embeddings(%v) returned no embedding for the fact", want.Format)
			continue
		}
		if e.Format != want.Format || !slices.Equal(e.Vector, want.Vector) {
			t.Errorf("Embeddings(%v) = %v %v, want %v", want.Format, e.Format, e.Vector, want.Vector)
		}
	}

	var got map[store.RecordRef]store.Embedding
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		got, err = tx.Embeddings(ctx, store.EmbeddingFormat{Model: "none", Dimensions: 3},
			[]store.RecordRef{ref})
		return err
	}); err != nil {
		t.Fatalf("Embeddings() of a format the fact does not hold = %v", err)
	}
	if len(got) != 0 {
		t.Errorf("a format the fact does not hold returned %v, want nothing", got)
	}
}

// rebuilt runs a pass over the unsliced scope and returns how many observations
// it wrote again. A pass writes again what lost a fact before it reads
// anything else.
func rebuilt(t *testing.T, s *Store, c *fakeModel) int {
	t.Helper()
	e := consolidating(t, s, consolidatesWith(c))
	got, err := runPasses(t, e, "tenant")
	if err != nil {
		t.Fatalf("Consolidate() = %v", err)
	}
	return got.Rebuilt + got.Archived
}

// consolidating returns an engine that runs its own consolidation work. A pass
// is queued and claimed, so a call that waits for one needs a pool to run it.
func consolidating(t *testing.T, s *Store, opts ...mnemonic.Option) *mnemonic.Engine {
	t.Helper()
	e, err := mnemonic.New(s, append([]mnemonic.Option{
		mnemonic.WithWorkFailurePolicy(quiet),
	}, opts...)...)
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	t.Cleanup(func() { e.Close(false) })
	prepare(t)
	return e
}

// A model that will not read an observation answers no split. The observation
// stays as it is, and the pass goes on: a refusal stands however many times the
// pass runs, so an error here would hold up every scope the pass covers.
func TestASplitTheModelRefusesLeavesTheObservationAsItIs(t *testing.T) {
	s := withFacts(t,
		[]factOut{
			{Text: "Bob lives in Lisbon", Class: "world", Entities: []string{"Bob"}},
			{Text: "Bob works at Figma", Class: "world", Entities: []string{"Bob"}},
		})

	c := &fakeModel{
		answer: func(a *ask) (any, error) {
			return actionsOut{Dispositions: opens("CREATED-1", "Bob",
				"Bob lives in Lisbon, where he keeps a flat, and works at Figma.",
				a.Facts())}, nil
		},
		split: func(*ask) (any, error) {
			return nil, &provider.Refusal{Reason: "the content was refused"}
		},
	}
	e := consolidating(t, s, consolidatesWith(c), mnemonic.WithSplitBudget(5))
	got, err := runPasses(t, e, "tenant")
	if err != nil {
		t.Fatalf("Consolidate() = %v", err)
	}
	if len(c.splits()) != 1 {
		t.Fatalf("the pass made %d split calls, want the one it asked", len(c.splits()))
	}
	if got.Split != 0 {
		t.Errorf("Consolidate() = %+v, want no split from a call the model refused", got)
	}
	if got.Created != 1 {
		t.Errorf("Consolidate() = %+v, want the observation the pass opened", got)
	}
	if texts := observations(t, s); len(texts) != 1 {
		t.Errorf("the store holds %v, want the one observation", texts)
	}
}

// The split calls of one pass run no more at a time than the width of a wave.
// A serial pass that writes three observations past their budget asks about
// each, one after another.
func TestTheSplitCallsOfAPassKeepToTheWidthOfAWave(t *testing.T) {
	var in []factOut
	for _, text := range []string{
		"Bob lives in Lisbon", "Bob rents a flat there",
		"Bob works at Figma", "Bob leads the design team",
		"Bob paints", "Bob shows his paintings",
	} {
		in = append(in, factOut{Text: text, Class: "world", Entities: []string{"Bob"}})
	}
	s := withFacts(t, in)

	var running, most atomic.Int32
	c := &fakeModel{
		// Every two facts of a call open one observation, long enough to be
		// asked about.
		answer: func(a *ask) (any, error) {
			keys := a.Facts()
			var out actionsOut
			for i := 0; i+1 < len(keys); i += 2 {
				out.Dispositions = append(out.Dispositions, opens(fmt.Sprintf("CREATED-%d", i/2+1),
					fmt.Sprintf("Topic %d", i/2+1),
					fmt.Sprintf("Observation %d holds two facts and many words about them.", i/2+1),
					keys[i:i+2])...)
			}
			return out, nil
		},
		split: func(*ask) (any, error) {
			now := running.Add(1)
			defer running.Add(-1)
			for {
				was := most.Load()
				if now <= was || most.CompareAndSwap(was, now) {
					break
				}
			}
			time.Sleep(20 * time.Millisecond)
			return nil, &provider.Refusal{Reason: "the content was refused"}
		},
	}
	e := consolidating(t, s, consolidatesWith(c), mnemonic.WithSplitBudget(5))
	if _, err := runPasses(t, e, "tenant"); err != nil {
		t.Fatalf("Consolidate() = %v", err)
	}
	if n := len(c.splits()); n < 2 {
		t.Fatalf("the pass made %d split calls, want several", n)
	}
	if n := most.Load(); n > 1 {
		t.Errorf("%d split calls ran at one time, want no more than the width of the wave", n)
	}
}

// A model that will not compare two observations answers that they are two.
// Neither is folded into the other, and no fact is marked merged.
func TestAComparisonTheModelRefusesLeavesTwoObservations(t *testing.T) {
	s := open(t, WithCommonTerms(1))
	em := mnemonic.WithEmbedder(sameEmbedder{})
	runExtraction(t, s, extracting(
		factOut{Text: "Bob moved to Lisbon", Class: "world", Entities: []string{"Bob"}}), mnemonic.DocumentInput{Time: time.Now()}, "a turn", em)

	c := &fakeModel{answer: createEach}
	e := consolidating(t, s, consolidatesWith(c), em)
	if _, err := runPasses(t, e, "tenant"); err != nil {
		t.Fatalf("Consolidate() = %v", err)
	}

	runExtraction(t, s, extracting(
		factOut{Text: "Bob now lives in Lisbon", Class: "world", Entities: []string{"Bob"}}), mnemonic.DocumentInput{Time: time.Now()}, "another turn", em)

	c.answer = func(a *ask) (any, error) {
		return actionsOut{Dispositions: opens("CREATED-1", "",
			"Bob now lives in Lisbon", []string{a.Facts()[0]})}, nil
	}
	c.merge = func(*ask) (any, error) {
		return nil, &provider.Refusal{Reason: "the content was refused"}
	}
	e = consolidating(t, s, consolidatesWith(c), em)
	got, err := runPasses(t, e, "tenant")
	if err != nil {
		t.Fatalf("Consolidate() = %v", err)
	}
	if len(c.merges()) != 1 {
		t.Fatalf("the pass made %d merge calls, want one", len(c.merges()))
	}
	if got.Merged != 0 {
		t.Errorf("Consolidate() = %+v, want nothing merged from a call the model refused", got)
	}
	if got.Created != 1 {
		t.Errorf("Consolidate() = %+v, want the observation the wave was to open", got)
	}
	if texts := observations(t, s); len(texts) != 2 {
		t.Errorf("the store holds %v, want both observations", texts)
	}
}

// A haltingEmbedder answers until it is stopped, and fails every call after
// that. It stands for an embedder that is there when a record is written and
// not there when the record is written again.
type haltingEmbedder struct{ stopped bool }

func (h *haltingEmbedder) Format() embedding.Format {
	return embedding.Format{Model: "halting", Dimensions: 3}
}

func (h *haltingEmbedder) Embed(_ context.Context, texts []string) (embedding.Result, error) {
	if h.stopped {
		return embedding.Result{}, errors.New("the embedder is down")
	}
	vectors := make([][]float32, len(texts))
	for i := range vectors {
		vectors[i] = []float32{1, 0, 0}
	}
	return embedding.Result{Format: h.Format(), Vectors: vectors}, nil
}

// An observation is written with its vector or not at all. A pass whose
// embedder fails for the text of an update writes nothing: the observation
// keeps its text and the vector of that text, the fact stays pending, and the
// pass fails.
func TestAPassThatCannotEmbedAnObservationWritesNothing(t *testing.T) {
	s := withFacts(t, []factOut{
		{Text: "Bob moved to Lisbon", Class: "world", Entities: []string{"Bob", "Lisbon"}},
	})
	em := &haltingEmbedder{}
	first := &fakeModel{answer: createEach}
	e := consolidating(t, s, consolidatesWith(first),
		mnemonic.WithEmbedder(em))
	if _, err := runPasses(t, e, "tenant"); err != nil {
		t.Fatalf("Consolidate() = %v", err)
	}
	if got := count(t, s,
		`SELECT count(*) FROM embeddings WHERE subject_type = 'observation'`); got != 1 {
		t.Fatalf("%d embeddings of observations, want the one the pass wrote", got)
	}

	runExtraction(t, s, extracting(
		factOut{Text: "Bob moved to Lisbon in March 2025", Class: "world", Entities: []string{"Bob", "Lisbon"}}), mnemonic.DocumentInput{Time: time.Now()}, "another turn",
		mnemonic.WithEmbedder(em))

	// The embedder is down for the pass that writes the observation again.
	em.stopped = true
	second := &fakeModel{answer: func(a *ask) (any, error) {
		if len(a.Observations()) == 0 {
			return nil, nil
		}
		return actionsOut{Dispositions: writes(a.Observations()[0],
			"Bob moved to Lisbon in March 2025.", []string{a.Facts()[0]})}, nil
	}}
	e2 := consolidating(t, s, consolidatesWith(second),
		mnemonic.WithEmbedder(em))
	if _, err := runPasses(t, e2, "tenant"); !errors.Is(err, errPassStopped) {
		t.Fatalf("Consolidate() = %v, want a pass that stopped", err)
	}

	if got := count(t, s, `SELECT count(*) FROM observations WHERE text = 'Bob moved to Lisbon in March 2025.'`); got != 0 {
		t.Errorf("%d observations hold the text the pass could not embed, want none", got)
	}
	if got := count(t, s,
		`SELECT count(*) FROM embeddings WHERE subject_type = 'observation'`); got != 1 {
		t.Errorf("%d embeddings of observations, want the vector of the text it still holds", got)
	}
	if got := count(t, s, `SELECT count(*) FROM facts WHERE consolidated_at IS NULL`); got != 1 {
		t.Errorf("%d pending facts, want the fact of the update back for the next pass", got)
	}
	if got := count(t, s, `SELECT count(*) FROM jobs WHERE type = 'embed' AND subject_type = 'observation'`); got != 0 {
		t.Errorf("%d embedding jobs for observations, want none", got)
	}
}

// The parts of a split replace the observation, so a fact that no part names
// is under nothing once the split is written. Such a fact goes back to the
// pending set, and a later pass reads it again.
func TestASplitReturnsTheFactsItsPartsDidNotTake(t *testing.T) {
	s := withFacts(t,
		[]factOut{{Text: "Dana has a beagle named Max", Class: "world", Entities: []string{"Dana", "Max"}}},
		[]factOut{{Text: "Dana has a terrier named Pip", Class: "world", Entities: []string{"Dana", "Pip"}}},
		[]factOut{{Text: "Dana walks them both at dawn", Class: "world", Entities: []string{"Dana"}}})

	// The observation is asked whether it splits each time it grows past
	// another multiple of the budget, so its text grows with the second update.
	updates := 0
	c := &fakeModel{answer: func(a *ask) (any, error) {
		if len(a.Observations()) == 0 {
			return actionsOut{Dispositions: opens("CREATED-1", "Dana's pets",
				"Dana has a beagle named Max.", []string{a.Facts()[0]})}, nil
		}
		updates++
		text := "Dana has a beagle named Max and a terrier named Pip."
		if updates > 1 {
			text = "Dana has a beagle named Max and a terrier named Pip, and she walks " +
				"them both at dawn along the river before she starts work each day."
		}
		return actionsOut{Dispositions: writes(a.Observations()[0], text,
			[]string{a.Facts()[0]})}, nil
	}}
	// The answer names two of the three facts under the observation. The third
	// is under nothing once the parts replace it.
	// The parts name the second and third facts. The first was consolidated by
	// an earlier batch, so the split is what takes it out of its observation.
	c.split = func(a *ask) (any, error) {
		under := a.SourceFacts()
		if len(under) < 3 {
			return map[string]any{"split": false, "reason": "not yet"}, nil
		}
		return map[string]any{
			"split": true, "reason": "one topic for each dog",
			"observations": []map[string]any{
				{"topic": "Pip the terrier", "text": "Dana has a terrier named Pip.",
					"source_facts": []string{under[1]}},
				{"topic": "Their walk", "text": "Dana walks them both at dawn.",
					"source_facts": []string{under[2]}},
			},
		}, nil
	}
	e := consolidating(t, s, consolidatesWith(c), mnemonic.WithSplitBudget(5))
	got, err := runPasses(t, e, "tenant")
	if err != nil {
		t.Fatalf("Consolidate() = %v", err)
	}
	if got.Split != 1 {
		t.Fatalf("Consolidate() = %+v, want the one split", got)
	}
	if got.Restored != 1 {
		t.Errorf("Consolidate() = %+v, want the fact no part took returned to the set", got)
	}
	// The invariant: no fact is under no observation while it is out of the
	// pending set. Such a fact is read by nothing — a pass reads what is
	// pending, and a recall of observations reaches what an observation holds.
	orphans := count(t, s, `SELECT count(*) FROM facts f
		WHERE NOT EXISTS (SELECT 1 FROM observation_facts l WHERE l.fact_id = f.id)
		  AND f.consolidated_at IS NOT NULL AND f.refused_reason IS NULL`)
	if orphans != 0 {
		t.Errorf("%d facts are under no observation and out of the pending set, want none", orphans)
	}
}

// a textsEmbedder keeps every text it was asked to embed.
type textsEmbedder struct {
	mu    sync.Mutex
	texts []string
}

func (x *textsEmbedder) Format() embedding.Format {
	return embedding.Format{Model: "texts", Dimensions: 3}
}

func (x *textsEmbedder) Embed(_ context.Context, texts []string) (embedding.Result, error) {
	x.mu.Lock()
	x.texts = append(x.texts, texts...)
	x.mu.Unlock()
	vectors := make([][]float32, len(texts))
	for i := range vectors {
		vectors[i] = []float32{1, 0, 0}
	}
	return embedding.Result{Format: x.Format(), Vectors: vectors}, nil
}

// A fact is written with its vector, so the recall that finds the observations
// of a pending fact embeds nothing. A fact that has no vector is matched over
// words alone, and the embedder reads only the text the pass writes.
func TestTheRecallOfAPendingFactEmbedsNothing(t *testing.T) {
	s := open(t, WithCommonTerms(1))
	consolidated(t, s, "Bob moved to Lisbon", "Bob rents a flat in Lisbon")
	x := &textsEmbedder{}
	c := &fakeModel{answer: func(a *ask) (any, error) {
		return actionsOut{Dispositions: opens("CREATED-1", "Bob",
			"Bob lives in Lisbon and rents a flat there.", a.Facts())}, nil
	}}
	e := consolidating(t, s, consolidatesWith(c), mnemonic.WithEmbedder(x))
	if _, err := runPasses(t, e, "tenant"); err != nil {
		t.Fatalf("runPasses() = %v", err)
	}
	for _, text := range x.texts {
		if text == "Bob moved to Lisbon" || text == "Bob rents a flat in Lisbon" {
			t.Errorf("the pass embedded the text of the fact %q, want only the text it wrote", text)
		}
	}
	if len(x.texts) == 0 {
		t.Error("the pass embedded nothing, want the text of the observation it wrote")
	}
}

// A wave runs several batches of one group together. The batches do not read
// each other's writes, so the wave holds every create back and opens the
// observations of all of them in one call. A later wave whose batches each
// change an observation of their own writes them together.
func TestAWaveRunsTheBatchesOfAGroupTogether(t *testing.T) {
	s := withFacts(t, []factOut{
		{Text: "Bob moved to Lisbon", Class: "world", Entities: []string{"Bob"}},
		{Text: "Jane keeps bees", Class: "world", Entities: []string{"Jane"}},
	})
	// An answer that writes the text of the observation a call was shown, and
	// opens one for a fact that matched none.
	c := &fakeModel{answer: func(a *ask) (any, error) {
		if shown := a.Observations(); len(shown) > 0 {
			return actionsOut{Dispositions: writes(shown[0],
				observationText(a.Input, shown[0])+" And more.", a.Facts())}, nil
		}
		return createEach(a)
	}}
	e := consolidating(t, s, consolidatesWith(c),
		mnemonic.WithConsolidationWaves(2), mnemonic.WithConsolidationBatch(1))

	// Neither fact matched an observation, so the wave held both back and one
	// call opened an observation for each.
	got, err := runPasses(t, e, "tenant")
	if err != nil {
		t.Fatalf("Consolidate() = %v", err)
	}
	if got.Facts != 2 || got.Created != 2 {
		t.Errorf("Consolidate() = %+v, want an observation for each of the two facts", got)
	}
	if got.Waves != 1 {
		t.Errorf("the pass ran %d waves, want the one that held both facts", got.Waves)
	}
	if got.OpenFacts != 2 || got.OpenBatches != 1 {
		t.Errorf("the pass opened %d facts in %d calls, want both in one", got.OpenFacts, got.OpenBatches)
	}
	if held := observations(t, s); len(held) != 2 {
		t.Fatalf("the store holds %v, want two observations", held)
	}

	// Two more facts, each about one of those observations. The wave holds a
	// batch for each, and both write.
	for _, text := range []string{"Bob paints in Lisbon", "Jane sells honey"} {
		if err := e.WriteFact(t.Context(), "tenant", scopesOf("tenant"), mnemonic.WrittenFact{
			Text: text, Class: mnemonic.ClassWorld,
		}); err != nil {
			t.Fatalf("WriteFact() = %v", err)
		}
	}
	again, err := runPasses(t, e, "tenant")
	if err != nil {
		t.Fatalf("Consolidate() = %v", err)
	}
	if again.Facts != 2 || again.Batches < 2 {
		t.Errorf("the second pass = %+v, want a batch for each of the two facts", again)
	}
	if again.Waves != 1 {
		t.Errorf("the second pass ran %d waves, want the one that held both batches", again.Waves)
	}
	if again.Updated != 2 || again.Created != 0 {
		t.Errorf("the second pass wrote %d observations again and opened %d, want two written and none opened",
			again.Updated, again.Created)
	}
}

// runPasses queues a partition's passes, runs them, and adds up what
// each recorded. It is what an application does: an engine runs no work and
// waits for none, so a caller that wants its observations plans the passes,
// drains the queue and reads the records the passes wrote.
func runPasses(t *testing.T, e *mnemonic.Engine, p mnemonic.Partition) (*mnemonic.ConsolidationResult, error) {
	t.Helper()
	return runPassesOver(t, e, p, scopesOf(p))
}

// errPassStopped reports a pass of runPassesOver that stopped before it read
// everything that was pending. The engine reports a stopped pass in the record
// of that pass, which these tests read, so this is the helper's own error and
// not one of the library.
var errPassStopped = errors.New("a consolidation pass stopped")

// runPassesOver is runPasses over the scopes given.
func runPassesOver(t *testing.T, e *mnemonic.Engine, p mnemonic.Partition,
	scopes []mnemonic.Scope,
) (*mnemonic.ConsolidationResult, error) {
	t.Helper()
	var out mnemonic.ConsolidationResult
	// The runs this call reads are the ones it writes, so the records that were
	// there before it are noted and left out below.
	before := map[mnemonic.RunID]bool{}
	for _, r := range everyRun(t, e, p) {
		before[r.ID] = true
	}
	if err := e.PlanConsolidate(t.Context(), p, scopes); err != nil {
		return &out, err
	}
	for {
		items, err := e.TakeWork(t.Context(), 4, mnemonic.WorkFilter{
			Types:      []mnemonic.WorkType{mnemonic.WorkTypeConsolidate},
			Partitions: []mnemonic.Partition{p},
		})
		if err != nil || len(items) == 0 {
			break
		}
		for _, item := range items {
			item.Run(t.Context(), scopes)
		}
	}

	var stopped []error
	held := map[mnemonic.ScopeID]bool{}
	for _, r := range everyRun(t, e, p) {
		if before[r.ID] {
			continue
		}
		out.Add(r.ConsolidationResult)
		held[r.Scope] = true
		if r.Error != "" {
			stopped = append(stopped, errors.New(r.Error))
		}
	}
	out.Scopes = len(held)
	if len(stopped) > 0 {
		return &out, fmt.Errorf("%w: %d passes stopped: %w",
			errPassStopped, len(stopped), errors.Join(stopped...))
	}
	return &out, nil
}

// everyRun is every consolidation run a partition holds.
func everyRun(t *testing.T, e *mnemonic.Engine, p mnemonic.Partition) []mnemonic.ConsolidationRun {
	t.Helper()
	var out []mnemonic.ConsolidationRun
	cursor := ""
	for {
		held, err := e.ConsolidationRuns(t.Context(), p, mnemonic.RunSearch{
			Parameters: page.Parameters[mnemonic.RunSort]{Cursor: cursor, Limit: 200},
		})
		if err != nil {
			t.Fatalf("ConsolidationRuns() = %v", err)
		}
		out = append(out, held.Records...)
		if held.Last || held.Cursor == "" {
			return out
		}
		cursor = held.Cursor
	}
}
