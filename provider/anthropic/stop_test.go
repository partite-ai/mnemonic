package anthropic

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/partite-ai/mnemonic/provider"
	"github.com/partite-ai/mnemonic/provider/jsonschema"
	"github.com/partite-ai/mnemonic/provider/model"
)

// An answer that the model did not finish stops the same way when the same
// content is asked again, so it is a refusal, and work that reads it is set
// aside rather than run again. An answer that reached a token limit also holds
// ErrTruncated.
func TestAnAnswerTheModelDidNotFinishIsARefusal(t *testing.T) {
	tests := []struct {
		name      string
		answer    string
		truncated bool
	}{
		{
			name:      "max tokens",
			answer:    `{"content":[{"type":"text","text":"{\"a\":"}],"stop_reason":"max_tokens","usage":{}}`,
			truncated: true,
		},
		{
			name:      "context window",
			answer:    `{"content":[{"type":"text","text":"{\"a\":"}],"stop_reason":"model_context_window_exceeded","usage":{}}`,
			truncated: true,
		},
		{
			name: "refusal",
			answer: `{"content":[],"stop_reason":"refusal",` +
				`"stop_details":{"type":"refusal","category":"cyber","explanation":null},"usage":{}}`,
		},
		{
			name:   "no text",
			answer: `{"content":[],"stop_reason":"end_turn","usage":{}}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ask(t, tt.answer)
			if !provider.Refused(err) {
				t.Fatalf("Ask() = %v, want a refusal", err)
			}
			if got := errors.Is(err, model.ErrTruncated); got != tt.truncated {
				t.Errorf("errors.Is(Ask(), ErrTruncated) = %v, want %v", got, tt.truncated)
			}
		})
	}
}

// An answer that ended where the model chose to end is read.
func TestAFinishedAnswerIsRead(t *testing.T) {
	err := ask(t, `{"content":[{"type":"text","text":"{\"a\":\"b\"}"}],"stop_reason":"end_turn","usage":{}}`)
	if err != nil {
		t.Fatalf("Ask() = %v", err)
	}
}

// ask makes one call to a service that returns answer, and returns the error of
// the call.
func ask(t *testing.T, answer string) error {
	t.Helper()
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, answer)
	}))
	defer service.Close()

	m, err := New("a-key", "a-model", WithBaseURL(service.URL), WithMaxRetries(0))
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	var into struct {
		A string `json:"a"`
	}
	_, err = m.Ask(context.Background(), &model.Request{
		Instructions: "do the thing",
		Input:        "the content",
		AnswerSchema: model.Schema{
			Name:   "one",
			Fields: jsonschema.Object{{Name: "a", Value: map[string]any{"type": "string"}}},
		},
	}, &into)
	return err
}
