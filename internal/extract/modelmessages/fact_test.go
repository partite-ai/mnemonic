package modelmessages

import (
	"bytes"
	"encoding/json"

	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/partite-ai/mnemonic/provider/jsonschema"
)

var vocab = []Label{
	{Key: "topic", Values: []LabelValue{{Value: "work"}, {Value: "home"}}},
	{Key: "mood", Multiple: true, Values: []LabelValue{{Value: "glad"}, {Value: "cross"}}},
}

func TestParseReadsEveryField(t *testing.T) {
	got := parseFactsJSON(t, []byte(`{"facts":[{
		"text":"Bob moved to Lisbon in April 2025 to join Figma",
		"class":"world",
		"start":"2025-04-01",
		"end":"2025-04-30",
		"entities":["Bob","Lisbon"],
		"labels":{"topic":"home","mood":["glad"]}
	}]}`), vocab)
	if len(got) != 1 {
		t.Fatalf("read %d facts, want 1", len(got))
	}
	want := Fact{
		Text:     "Bob moved to Lisbon in April 2025 to join Figma",
		Class:    ClassWorld,
		Start:    time.Date(2025, 4, 1, 0, 0, 0, 0, time.UTC),
		End:      time.Date(2025, 4, 30, 0, 0, 0, 0, time.UTC),
		Entities: []string{"Bob", "Lisbon"},
		Labels: []Assignment{
			{Key: "topic", Value: "home"},
			{Key: "mood", Value: "glad"},
		},
	}
	if !reflect.DeepEqual(got[0], want) {
		t.Errorf("parseFactsJSON() = %#v\nwant %#v", got[0], want)
	}
}

func TestParseDropsWhatTheVocabularyDoesNotDeclare(t *testing.T) {
	got := parseFactsJSON(t, []byte(`{"facts":[{
		"text":"something",
		"class":"world",
		"labels":{"topic":"invented","mood":["glad","furious"],"colour":"blue"}
	}]}`), vocab)
	want := []Assignment{{Key: "mood", Value: "glad"}}
	if !reflect.DeepEqual(got[0].Labels, want) {
		t.Errorf("labels = %#v, want only the value the scope declared", got[0].Labels)
	}
}

func TestParseSurvivesWhatAModelGetsWrong(t *testing.T) {
	got := parseFactsJSON(t, []byte(`{"facts":[
		{"text":"  ","class":"world"},
		{"text":"a fact","class":"EXPERIENCE","start":"not a date","end":"2025-13-45",
		 "entities":["Bob","","  "]},
		{"text":"another","class":"nonsense"}
	]}`), nil)
	if len(got) != 2 {
		t.Fatalf("read %d facts, want the empty one dropped", len(got))
	}
	if got[0].Class != ClassExperience {
		t.Errorf("class = %q, want experience however it was cased", got[0].Class)
	}
	if !got[0].Start.IsZero() || !got[0].End.IsZero() {
		t.Errorf("dates = %v..%v, want none from a date that does not read", got[0].Start, got[0].End)
	}
	if !reflect.DeepEqual(got[0].Entities, []string{"Bob"}) {
		t.Errorf("entities = %v, want the empty names dropped", got[0].Entities)
	}
	if got[1].Class != ClassWorld {
		t.Errorf("class = %q, want world for a class that is neither", got[1].Class)
	}
}

func TestSchemaFixesTheValuesOfEveryLabel(t *testing.T) {
	b, err := json.Marshal(factsSchema(Request{Labels: vocab}))
	if err != nil {
		t.Fatalf("Marshal() = %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatalf("Unmarshal() = %v", err)
	}
	fact := got["facts"].(map[string]any)["items"].(map[string]any)
	properties := fact["properties"].(map[string]any)

	if fact["additionalProperties"] != false {
		t.Error("the shape of a fact allows fields it did not name")
	}
	labels := properties["labels"].(map[string]any)
	topic := labels["properties"].(map[string]any)["topic"].(map[string]any)
	if _, ok := topic["enum"]; !ok {
		t.Error("a label that takes one value is not fixed to its values")
	}
	mood := labels["properties"].(map[string]any)["mood"].(map[string]any)
	if mood["type"] != "array" {
		t.Error("a label that takes several values is not an array")
	}
	// Every property is required, which is what a strict schema needs.
	if required := fact["required"].([]any); len(required) != len(properties) {
		t.Errorf("%d required of %d properties, want every one",
			len(required), len(properties))
	}
}

// An answer states what the source text claims before it states what to keep,
// and each fact names the claims it holds.
func TestTheSchemaAsksForTheInventoryBesideTheFacts(t *testing.T) {
	schema := factsSchema(Request{})
	claim := schema[0].Value.(map[string]any)["items"].(map[string]any)
	if keys := keysOf(t, claim["properties"]); !reflect.DeepEqual(keys, []string{"id", "chunk", "text"}) {
		t.Errorf("a claim states its fields %v, want the id, the chunk and the text", keys)
	}
	fact := schema[1].Value.(map[string]any)["items"].(map[string]any)
	properties := fact["properties"].(jsonschema.Object)
	held := make(map[string]any, len(properties))
	for _, f := range properties {
		held[f.Name] = f.Value
	}
	if _, ok := held["claims"]; !ok {
		t.Error("a fact names no claims, so nothing says the inventory was covered")
	}
	// A date that does not apply is null, so a fact of no particular time has
	// a field to leave empty rather than a shape of its own.
	for _, name := range []string{"start", "end"} {
		kinds := held[name].(map[string]any)["type"]
		if !reflect.DeepEqual(kinds, []string{"string", "null"}) {
			t.Errorf("%s takes %v, want a string or null", name, kinds)
		}
	}
}

func TestSchemaWithNoVocabularyAsksForNoLabels(t *testing.T) {
	facts := factsSchema(Request{Labels: nil})[1].Value.(map[string]any)
	fact := facts["items"].(map[string]any)
	if slices.Contains(fact["required"].([]string), "labels") {
		t.Error("the schema asks for labels when the scope declares none")
	}
}

// keysOf returns the names of the fields of a JSON object, in the order they
// are written.
func keysOf(t *testing.T, v any) []string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("Marshal() = %v", err)
	}
	d := json.NewDecoder(bytes.NewReader(b))
	if _, err := d.Token(); err != nil {
		t.Fatalf("Token() = %v", err)
	}
	var names []string
	for d.More() {
		name, err := d.Token()
		if err != nil {
			t.Fatalf("Token() = %v", err)
		}
		names = append(names, name.(string))
		var skip json.RawMessage
		if err := d.Decode(&skip); err != nil {
			t.Fatalf("Decode() = %v", err)
		}
	}
	return names
}

// A model fills the fields of a strict schema in the order the schema states
// them, so the order is part of what the schema asks for. A shape built from a
// Go map states its fields sorted by name, which would put the text after the
// dates and the topic last of all.
func TestAMemoryStatesItsFieldsInTheOrderAModelFillsThem(t *testing.T) {
	facts := factsSchema(Request{Labels: vocab})[1].Value.(map[string]any)
	shape := facts["items"].(map[string]any)
	got := keysOf(t, shape["properties"])
	// The claims come first, so the fact is built from the claims it covers.
	want := []string{"claims", "text", "class", "start", "end",
		"entities", "sources", "labels"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("a memory states its fields %v\nwant %v", got, want)
	}
}

// parseFactsJSON reads an answer as a provider would, and validates it as the
// engine does.
func parseFactsJSON(t *testing.T, data []byte, labels []Label) []Fact {
	t.Helper()
	var a FactsAnswer
	if err := json.Unmarshal(data, &a); err != nil {
		t.Fatalf("read the answer: %v", err)
	}
	return a.ReadFacts(labels)
}
