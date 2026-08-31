package openai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/partite-ai/mnemonic/provider/jsonschema"
	"github.com/partite-ai/mnemonic/provider/model"
)

// sentMessages makes one call and returns the messages of the request the
// service received.
func sentMessages(t *testing.T, opts ...Option) []map[string]any {
	t.Helper()
	var body []byte
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		held, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read the request: %v", err)
		}
		body = held
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"content":"{\"answer\":\"a\"}"},"finish_reason":"stop"}],"usage":{}}`)
	}))
	defer service.Close()

	m, err := New("a-key", "a-model", append([]Option{WithBaseURL(service.URL), WithMaxRetries(0)}, opts...)...)
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	var into struct {
		Answer string `json:"answer"`
	}
	if _, err := m.Ask(context.Background(), &model.Request{
		Instructions: "do the thing",
		Input:        "the content",
		AnswerSchema: model.Schema{
			Name:   "answer",
			Fields: jsonschema.Object{{Name: "answer", Value: map[string]any{"type": "string"}}},
		},
	}, &into); err != nil {
		t.Fatalf("Ask() = %v", err)
	}
	var request struct {
		Messages []map[string]any `json:"messages"`
	}
	if err := json.Unmarshal(body, &request); err != nil {
		t.Fatalf("read the request %s: %v", body, err)
	}
	return request.Messages
}

// textOf returns the text of a message, whether its content is a string or a
// list of text parts.
func textOf(t *testing.T, message map[string]any) string {
	t.Helper()
	switch content := message["content"].(type) {
	case string:
		return content
	case []any:
		var out string
		for _, part := range content {
			out += part.(map[string]any)["text"].(string)
		}
		return out
	}
	t.Fatalf("a message holds content %v", message["content"])
	return ""
}

// The instructions go in the system message and the input in the user message,
// with the cache breakpoint on the system message when there is one.
func TestTheInstructionsGoInTheSystemMessage(t *testing.T) {
	for name, opts := range map[string][]Option{
		"no breakpoint":   nil,
		"with breakpoint": {WithCacheBreakpoint()},
	} {
		t.Run(name, func(t *testing.T) {
			messages := sentMessages(t, opts...)
			if len(messages) != 2 {
				t.Fatalf("the request holds %d messages, want a system message and a user message", len(messages))
			}
			if messages[0]["role"] != "system" || textOf(t, messages[0]) != "do the thing" {
				t.Errorf("the first message is %v, want the system message with the instructions", messages[0])
			}
			if messages[1]["role"] != "user" || textOf(t, messages[1]) != "the content" {
				t.Errorf("the second message is %v, want the user message with the input", messages[1])
			}
			if len(opts) > 0 {
				parts, _ := messages[0]["content"].([]any)
				if len(parts) != 1 || parts[0].(map[string]any)["prompt_cache_breakpoint"] == nil {
					t.Errorf("the system message is %v, want the breakpoint on its text", messages[0])
				}
			}
		})
	}
}
