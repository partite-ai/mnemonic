package postgres

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/partite-ai/mnemonic/internal/extract/modelmessages"
	"github.com/partite-ai/mnemonic/provider/model"
)

// A fakeModel answers with what a test set, and records what it was asked.
//
// It answers the way a service does: the value the test supplies is marshalled
// and read back into the shape the call asked for, so a test that writes a
// field the schema does not hold finds out here rather than in the store.
//
// The calls of one wave run together, so the record is locked.
type fakeModel struct {
	mu sync.Mutex

	// answer returns what to answer one call with. The name of the schema says
	// which call it is: an engine asks for "facts", "consolidation", "split",
	// "merge" and "classified_memories".
	answer func(a *ask) (any, error)

	// merge decides every pair of observations that read almost the same, and
	// split decides every observation that has grown by its budget. Each of
	// them answers its own call, and answer answers the rest.
	merge func(a *ask) (any, error)
	split func(a *ask) (any, error)

	saw []*ask
}

// An ask is one call, as the model saw it.
type ask struct {
	Name         string
	Instructions string
	Input        string
}

// Facts returns the identities of the new facts the call reads, in the order it
// reads them.
//
// A model reads them out of the message, and so does this: the request holds no
// list of its own once it is written for a model.
func (a *ask) Facts() []string { return idsOf(newFacts, a.Input) }

// Observations returns the identities of the observations the call was shown.
func (a *ask) Observations() []string { return idsOf(shownObservations, a.Input) }

// SourceFacts returns the facts under the observation a split call reads.
func (a *ask) SourceFacts() []string {
	held := sourceFacts.FindStringSubmatch(a.Input)
	if len(held) < 2 {
		return nil
	}
	var out []string
	for _, id := range strings.Split(held[1], ",") {
		out = append(out, strings.TrimSpace(id))
	}
	return out
}

// Topic returns the topic of the observation a split call reads.
func (a *ask) Topic() string {
	held := shownTopic.FindStringSubmatch(a.Input)
	if len(held) < 2 {
		return ""
	}
	return held[1]
}

var (
	sourceFacts       = regexp.MustCompile(`source_facts="([^"]*)"`)
	shownTopic        = regexp.MustCompile(`<existing_observation topic="([^"]*)"`)
	newFacts          = regexp.MustCompile(`<new_fact id="([^"]+)"`)
	shownObservations = regexp.MustCompile(`<existing_observation id="([^"]+)"`)
)

func idsOf(of *regexp.Regexp, in string) []string {
	var out []string
	for _, m := range of.FindAllStringSubmatch(in, -1) {
		out = append(out, m[1])
	}
	return out
}

// Ask answers one call.
func (f *fakeModel) Ask(_ context.Context, r *model.Request, into any) (model.Usage, error) {
	held := &ask{
		Name:         r.AnswerSchema.Name,
		Instructions: r.Instructions,
		Input:        r.Input,
	}
	f.mu.Lock()
	f.saw = append(f.saw, held)
	f.mu.Unlock()

	with := f.answer
	switch held.Name {
	case "merge":
		with = f.merge
	case "split":
		with = f.split
	}
	if with == nil {
		return model.Usage{}, nil
	}
	got, err := with(held)
	if err != nil || got == nil {
		return model.Usage{}, err
	}
	return answerWith(got, into)
}

// answerWith reads a value into the shape a call asked for, the way a service
// does: a test that writes a field the schema does not hold finds out here
// rather than in the store.
//
// A field the shape does not hold fails the read. The schema of every call
// allows the fields it names and no others, so an answer that holds one more is
// an answer no service could return.
func answerWith(got, into any) (model.Usage, error) {
	b, err := json.Marshal(got)
	if err != nil {
		return model.Usage{}, fmt.Errorf("write the answer of a fake model: %w", err)
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(into); err != nil {
		return model.Usage{}, fmt.Errorf("read the answer of a fake model: %w", err)
	}
	return model.Usage{}, nil
}

// merges returns the calls that decided between two observations, and splits
// the calls that decided whether one could be taken apart.
func (f *fakeModel) merges() []*ask { return f.asked("merge") }
func (f *fakeModel) splits() []*ask { return f.asked("split") }

// asked returns the calls of one schema, in the order they were made.
func (f *fakeModel) asked(name string) []*ask {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*ask
	for _, held := range f.saw {
		if held.Name == name {
			out = append(out, held)
		}
	}
	return out
}

// The shapes an answer takes, as a model writes them.
type (
	// factsOut is an answer to a call that reads a chunk into facts.
	factsOut struct {
		Facts []factOut `json:"facts"`
	}

	factOut struct {
		Text     string         `json:"text"`
		Class    string         `json:"class"`
		Start    string         `json:"start,omitempty"`
		End      string         `json:"end,omitempty"`
		Entities []string       `json:"entities"`
		Sources  []string       `json:"sources"`
		Labels   map[string]any `json:"labels,omitempty"`
	}

	// actionsOut is an answer to a call that folds facts into observations.
	actionsOut struct {
		Dispositions []dispositionOut `json:"fact_dispositions"`
	}

	dispositionOut struct {
		Fact    string      `json:"fact_id"`
		Actions []actionOut `json:"actions"`
	}

	actionOut struct {
		Type        string    `json:"type"`
		Reason      string    `json:"reason"`
		Observation string    `json:"observation_id,omitempty"`
		Topic       string    `json:"topic,omitempty"`
		Text        string    `json:"text,omitempty"`
		Edits       []editOut `json:"edits,omitempty"`
		Merged      []string  `json:"merged_observation_ids,omitempty"`
	}

	editOut struct {
		Op   string `json:"op"`
		Text string `json:"text,omitempty"`
		Old  string `json:"old,omitempty"`
		New  string `json:"new,omitempty"`
	}
)

// world returns a fact of the world, said at no particular time.
func world(text string, entities ...string) factOut {
	return factOut{
		Text: text, Class: "world", Entities: entities, Sources: []string{},
	}
}

// answering returns a model that answers every call the same way.
func answering(t *testing.T, with func(a *ask) (any, error)) *fakeModel {
	t.Helper()
	return &fakeModel{answer: with}
}

// day writes a date the way a model writes one.
func day(t time.Time) string { return t.Format("2006-01-02") }

// The fake model reads an answer into the shape the call asked for, and a field
// that shape does not hold fails the read. The schema of every call allows the
// fields it names and no others, so a fixture that writes one more describes an
// answer that no service could return.
func TestTheFakeModelRefusesAFieldTheSchemaDoesNotHold(t *testing.T) {
	var into modelmessages.FactsAnswer
	fact := map[string]any{"text": "a claim", "class": "world"}
	if _, err := answerWith(map[string]any{"facts": []any{fact}}, &into); err != nil {
		t.Fatalf("answerWith() of the fields the schema holds = %v", err)
	}
	fact["temporality"] = "timeless"
	if _, err := answerWith(map[string]any{"facts": []any{fact}}, &into); err == nil {
		t.Error("answerWith() took a field the schema does not hold, want an error")
	}
}
