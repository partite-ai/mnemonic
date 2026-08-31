package anthropic

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/partite-ai/mnemonic/provider/jsonschema"
	"github.com/partite-ai/mnemonic/provider/model"
)

// A model that answers in a strict schema fills the fields in the order the
// schema states them, so the request has to carry that order. A Go map would
// reach the service sorted by name.
func TestTheSchemaReachesTheServiceInTheOrderItWasWritten(t *testing.T) {
	var body string
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		held, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read the request: %v", err)
		}
		body = string(held)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"content":[{"type":"text","text":"{\"zebra\":\"z\",`+
			`\"apple\":\"a\",\"middle\":\"m\"}"}],"stop_reason":"end_turn","usage":{}}`)
	}))
	defer service.Close()

	m, err := New("a-key", "a-model", WithBaseURL(service.URL), WithMaxRetries(0))
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	// The names are written out of alphabetical order, so a sort is visible.
	var into struct {
		Zebra  string `json:"zebra"`
		Apple  string `json:"apple"`
		Middle string `json:"middle"`
	}
	_, err = m.Ask(context.Background(), &model.Request{
		Instructions: "do the thing",
		Input:        "the content",
		AnswerSchema: model.Schema{
			Name: "ordered",
			Fields: jsonschema.Object{
				{Name: "zebra", Value: map[string]any{"type": "string"}},
				{Name: "apple", Value: map[string]any{"type": "string"}},
				{Name: "middle", Value: map[string]any{"type": "string"}},
			},
		},
	}, &into)
	if err != nil {
		t.Fatalf("Ask() = %v", err)
	}

	properties := propertiesOf(t, body)
	if properties != `"zebra","apple","middle"` {
		t.Errorf("the request names the fields %s, want them in the order the schema was written",
			properties)
	}
}

// propertiesOf returns the names of the properties of the answer schema, in the
// order the request holds them. It reads the raw body, because reading it into
// a Go map is the very thing that loses the order.
func propertiesOf(t *testing.T, body string) string {
	t.Helper()
	if body == "" {
		t.Fatal("the service saw no request")
	}
	at := strings.Index(body, `"properties":{`)
	if at < 0 {
		t.Fatalf("the request holds no properties: %s", body)
	}
	rest := body[at+len(`"properties":{`):]
	end := strings.Index(rest, "}}")
	if end < 0 {
		t.Fatalf("the properties do not end: %s", body)
	}
	var names []string
	for _, field := range strings.Split(rest[:end], `},`) {
		name := field[:strings.Index(field, ":")]
		names = append(names, name)
	}
	return strings.Join(names, ",")
}

// The request is one JSON document, so a schema that cannot be written is a
// request that cannot be made.
func TestTheSchemaIsValidJSON(t *testing.T) {
	held, err := json.Marshal(shapeOf(model.Schema{
		Name: "ordered",
		Fields: jsonschema.Object{
			{Name: "zebra", Value: map[string]any{"type": "string"}},
			{Name: "apple", Value: map[string]any{"type": "string"}},
		},
	}))
	if err != nil {
		t.Fatalf("write the schema: %v", err)
	}
	var back map[string]any
	if err := json.Unmarshal(held, &back); err != nil {
		t.Fatalf("the schema is not valid JSON: %v", err)
	}
	for _, name := range []string{"type", "properties", "required", "additionalProperties"} {
		if _, ok := back[name]; !ok {
			t.Errorf("the schema holds no %q: %s", name, held)
		}
	}
}
