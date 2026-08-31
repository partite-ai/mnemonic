package extract

import (
	"strings"
	"testing"

	"github.com/partite-ai/mnemonic/internal/extract/modelmessages"
	"github.com/partite-ai/mnemonic/provider/jsonschema"
)

// fields returns the fields of an answer by name. A schema states its fields in
// order, and a test that asks which fields there are does not care about the
// order.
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

// The prompt asks for the fields that the schema allows, and the schema allows
// the fields that mnemonic reads. A prompt that asked for a field the schema
// refuses would send a model after something it cannot return.
func TestTheMergePromptNamesTheFieldsOfAnAnswer(t *testing.T) {
	got := factMergeInstructions
	schema := modelmessages.MergeMessage(modelmessages.MergeRequest{}).AnswerSchema.Fields
	memories := fields(schema)["memories"].(map[string]any)
	shapes := memories["items"].(map[string]any)["anyOf"].([]map[string]any)

	if !strings.Contains(got, "memories") {
		t.Error("the prompt does not name the array that an answer holds")
	}
	for _, shape := range shapes {
		held := nested(shape)
		name := held["classification"].(map[string]any)["enum"].([]string)[0]
		if !strings.Contains(got, "`"+name+"`") {
			t.Errorf("the prompt names no %q classification", name)
		}
		for field := range held {
			if !strings.Contains(got, "`"+field+"`") {
				t.Errorf("the prompt names no %q field, which %s uses", field, name)
			}
		}
	}
}
