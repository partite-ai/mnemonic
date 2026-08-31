package modelmessages

import (
	"regexp"
	"strings"

	"github.com/partite-ai/mnemonic/provider/jsonschema"
	"github.com/partite-ai/mnemonic/provider/model"
)

// MergeName is the name of the schema of a merge call, for services that ask
// for one.
const mergeName = "classified_memories"

// mergeSchema returns the JSON schema of an answer to a merge call. Every field
// is required and no other field is allowed, which is what a service needs to
// hold a model to the shape exactly.
//
// The answer holds one entry for each memory of the call, and each entry says
// whether that memory is one of a kind or a duplicate of others. A shape that
// held the duplicates alone would leave a model with nowhere to say that a
// memory says something of its own, which is the ordinary answer.
func mergeSchema() jsonschema.Object {
	properties := jsonschema.Object{
		{Name: "memories", Value: map[string]any{
			"type":        "array",
			"description": "One entry for each memory of the call, in the order they were given.",
			"items": map[string]any{"anyOf": []map[string]any{
				classification("unique",
					"The memory says something that no other memory of this call says.",
					nil),
				classification("duplicate",
					"Another memory of this call says everything this memory says.",
					jsonschema.Object{
						{Name: "duplicate_of", Value: map[string]any{
							"type":        "array",
							"items":       map[string]any{"type": "string"},
							"description": "The ids of the memories that say everything this one says. At least one.",
						}},
					}),
			}},
		}},
	}
	return properties
}

// classification returns the shape of a memory of one classification: the
// fields every memory carries, and the fields that only this classification
// uses.
//
// A model names the memory before it classifies it, so that the classification
// it writes is about the memory it named.
func classification(name, what string, only jsonschema.Object) map[string]any {
	properties := jsonschema.Object{
		{Name: "memory", Value: str("The id of the memory, such as f1.")},
		{Name: "classification", Value: map[string]any{
			"type":        "string",
			"enum":        []string{name},
			"description": what,
		}},
	}
	properties = append(properties,
		jsonschema.Field{Name: "reason", Value: str("One sentence saying why.")})
	properties = append(properties, only...)
	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties":           properties,
		"required":             properties.Names(),
	}
}

// MergeAnswer is the shape a model returns for a merge call.
type MergeAnswer struct {
	Memories []classifiedMemory `json:"memories"`
}

// A classifiedMemory is what one memory of the call was decided to be.
type classifiedMemory struct {
	Memory         string   `json:"memory"`
	Classification string   `json:"classification"`
	Reason         string   `json:"reason"`
	DuplicateOf    []string `json:"duplicate_of"`
}

// Read returns the answer of a merge call.
//
// A memory that is one of a kind writes nothing: the answer records it so that
// a model can say so, and mnemonic keeps every memory it is not told to merge.
//
// A duplicate that names itself, or that names no other memory, is dropped:
// each of those states that a memory replaces itself, which removes a claim
// and puts nothing in its place.
func (a MergeAnswer) Read() MergeResponse {
	var out MergeResponse
	for _, m := range a.Memories {
		if strings.ToLower(strings.TrimSpace(m.Classification)) != "duplicate" {
			continue
		}
		fact := strings.TrimSpace(m.Memory)
		if fact == "" {
			continue
		}
		for _, id := range m.DuplicateOf {
			into := strings.TrimSpace(id)
			if into == "" || into == fact {
				continue
			}
			out.Merged = append(out.Merged, Merged{
				Fact:   fact,
				Into:   into,
				Reason: strings.TrimSpace(m.Reason),
			})
		}
	}
	return out
}

// mergeInput returns the part of the prompt that changes with each merge call:
// the memories of the window, oldest first.
//
// It is separate from the instructions, which are the same for every call. A
// service that caches a prompt caches those and pays for these each time.
func mergeInput(req MergeRequest) string {
	var b strings.Builder
	for _, f := range req.Facts {
		b.WriteString(`<memory id="`)
		b.WriteString(attribute(f.Key))
		b.WriteString(`">` + "\n")
		b.WriteString(escapeMemoryTags(f.Text))
		b.WriteString("\n</memory>\n\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// memoryTags matches the tag that a merge message is built from, opening or
// closing. It reads any case, because a model reads a tag by its name and not
// by the case a text wrote it in.
var memoryTags = regexp.MustCompile(`(?i)<(/?)(memory)`)

// escapeMemoryTags takes the bite out of that tag where it appears in the text
// of a fact.
//
// The text of a fact is what a model wrote from content, and the content can
// hold the tag. A closing tag inside a memory would end that memory early and
// leave the rest of it reading as a memory that mnemonic never wrote.
func escapeMemoryTags(text string) string {
	return memoryTags.ReplaceAllString(text, "&lt;${1}${2}")
}

// MergeMessage returns the request that asks a model which facts of a window
// another fact of it replaces.
func MergeMessage(req MergeRequest) *model.Request {
	return &model.Request{
		Instructions: req.Instructions,
		Input:        mergeInput(req),
		AnswerSchema: model.Schema{Name: mergeName, Fields: mergeSchema()},
	}
}
