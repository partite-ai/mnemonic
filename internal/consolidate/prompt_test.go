package consolidate

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"github.com/partite-ai/mnemonic/internal/consolidate/modelmessages"
	"github.com/partite-ai/mnemonic/provider/jsonschema"
)

// TestTheConsolidationPromptIsWhole checks the text that every consolidation
// call reads, a rebuild included. It is embedded from a file that is edited by
// hand, so this states what the code depends on being in it.
func TestTheConsolidationPromptNamesTheTagsOfACall(t *testing.T) {
	message := modelmessages.ConsolidationMessage(modelmessages.Request{
		Facts: []modelmessages.Fact{{Key: "F1", Text: "a new claim"}},
		Observations: []modelmessages.Observation{
			{Key: "O1", Topic: "a topic", Text: "as it stands", Facts: []string{"E1"}},
		},
	}).Input
	prompt := consolidationInstructions
	for _, tag := range []string{"existing_observation", "new_fact"} {
		if !strings.Contains(message, "<"+tag) {
			t.Errorf("a call writes no <%s> tag", tag)
		}
		if !strings.Contains(prompt, "<"+tag) {
			t.Errorf("the prompt does not name the <%s> tag that a call writes", tag)
		}
	}
}

// The text of a fact is what a model wrote from ingested content, so it can
// hold the tags of a split message. A fact that closes its own tag and opens a
// The prompt asks for the fields that the schema allows, and the schema allows
// the fields that mnemonic reads. A prompt that asked for a field the schema
// refuses would send a model after something it cannot return.
func TestTheConsolidationPromptNamesTheFieldsOfAnAnswer(t *testing.T) {
	got := consolidationInstructions
	dispositions := fields(modelmessages.ConsolidationMessage(modelmessages.Request{}).AnswerSchema.Fields)["fact_dispositions"].(map[string]any)
	entry := nested(dispositions["items"].(map[string]any))

	if !strings.Contains(got, "fact_dispositions") {
		t.Error("the prompt does not name the array that an answer holds")
	}
	for field := range entry {
		if !strings.Contains(got, "`"+field+"`") {
			t.Errorf("the prompt names no %q field", field)
		}
	}

	// One shape for each kind of action, and the prompt names every kind and
	// every field of it.
	kinds := entry["actions"].(map[string]any)["items"].(map[string]any)["anyOf"].([]map[string]any)
	for _, kind := range kinds {
		held := nested(kind)
		name := held["type"].(map[string]any)["enum"].([]string)[0]
		if !strings.Contains(got, `"type": "`+name+`"`) {
			t.Errorf("the prompt names no %q action", name)
		}
		for field := range held {
			if field == "type" {
				continue
			}
			if !strings.Contains(got, "`"+field+"`") {
				t.Errorf("the prompt names no %q field, which %s uses", field, name)
			}
		}
	}
}

// fields returns the properties of a schema by name. A schema states its
// properties in order, and a test that asks which fields there are does not
// care about the order.
func fields(held jsonschema.Object) map[string]any {
	out := make(map[string]any, len(held))
	for _, f := range held {
		out[f.Name] = f.Value
	}
	return out
}

// nested returns the fields of an object inside a schema, which a provider
// wraps with its type and its required list.
func nested(shape map[string]any) map[string]any {
	return fields(shape["properties"].(jsonschema.Object))
}

// answers matches the JSON of each worked example in the prompt.
var answers = regexp.MustCompile(`(?ms)^\{"fact_dispositions".*?^\]\}$`)

// The worked examples are what a model follows when the prose and the example
// differ, so each of them has to read back as the actions it shows.
func TestTheWorkedExamplesReadBackAsActions(t *testing.T) {
	got := consolidationInstructions
	examples := answers.FindAllString(got, -1)
	if len(examples) < 5 {
		t.Fatalf("the prompt holds %d worked answers, want one for each example", len(examples))
	}

	shown := make(map[modelmessages.ActionKind]int)
	for _, example := range examples {
		res := parseActionsJSON(t, []byte(example))
		if len(res.Dispositions) == 0 {
			t.Errorf("the answer %q reads back as no disposition", example)
		}
		for _, d := range res.Dispositions {
			if len(d.Actions) == 0 {
				t.Errorf("the disposition of %s in %q reads back as no action", d.Fact, example)
			}
			for _, a := range d.Actions {
				shown[a.Kind]++
				if a.Reason == "" {
					t.Errorf("an action of %s in %q gives no reason", d.Fact, example)
				}
				if a.Kind == modelmessages.ActionCreate && a.Topic == "" {
					t.Errorf("the create %q names no topic", a.Text)
				}
			}
		}
	}
	// Every kind of action the schema holds is shown at least one time.
	for _, kind := range []modelmessages.ActionKind{
		modelmessages.ActionEdit,
		modelmessages.ActionCreate, modelmessages.ActionMerge,
	} {
		if shown[kind] == 0 {
			t.Errorf("no example shows %s", kind)
		}
	}
}

// parseActionsJSON reads an answer as a provider would, and turns it into what
// the engine reads.
func parseActionsJSON(t *testing.T, data []byte) modelmessages.Response {
	t.Helper()
	var a modelmessages.ConsolidationAnswer
	if err := json.Unmarshal(data, &a); err != nil {
		t.Fatalf("read the answer: %v", err)
	}
	return a.Read()
}

// The merge prompt names the tag that a merge message writes, so a model reads
// the observations under the name the instructions give them.
func TestTheMergePromptNamesTheObservationTag(t *testing.T) {
	if !strings.Contains(mergeInstructions, "<observation>") {
		t.Error("the merge prompt does not name the <observation> tag that a call writes")
	}
}
