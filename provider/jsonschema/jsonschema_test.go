package jsonschema

import (
	"encoding/json"
	"reflect"
	"testing"
)

// The order a schema is written in is the order a model fills it in, so it must
// survive marshalling. A Go map does not keep it.
func TestObjectKeepsTheOrderItWasWrittenIn(t *testing.T) {
	b, err := json.Marshal(Object{
		{Name: "topic", Value: map[string]any{"description": "what it is about"}},
		{Name: "text", Value: map[string]any{"description": "the claim"}},
		{Name: "class", Value: map[string]any{"type": "string"}},
	})
	if err != nil {
		t.Fatalf("Marshal() = %v", err)
	}
	want := `{"topic":{"description":"what it is about"},` +
		`"text":{"description":"the claim"},` +
		`"class":{"type":"string"}}`
	if string(b) != want {
		t.Errorf("Marshal() = %s\nwant %s", b, want)
	}
}

func TestAnObjectWithNoFieldsIsAnEmptyObject(t *testing.T) {
	b, err := json.Marshal(Object{})
	if err != nil {
		t.Fatalf("Marshal() = %v", err)
	}
	if string(b) != "{}" {
		t.Errorf("Marshal() = %s, want {}", b)
	}
}

func TestNamesFollowTheFields(t *testing.T) {
	o := Object{{Name: "text"}, {Name: "class"}, {Name: "start"}}
	if got, want := o.Names(), []string{"text", "class", "start"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Names() = %v, want %v", got, want)
	}
	if len(Object(nil).Names()) != 0 {
		t.Error("an object with no fields named some")
	}
}
