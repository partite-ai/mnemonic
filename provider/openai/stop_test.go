package openai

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
// aside rather than run again. An answer that reached the token limit also
// holds ErrTruncated.
func TestAnAnswerTheModelDidNotFinishIsARefusal(t *testing.T) {
	tests := []struct {
		name      string
		answer    string
		truncated bool
	}{
		{
			name:   "refusal",
			answer: `{"choices":[{"message":{"content":"","refusal":"no"},"finish_reason":"stop"}],"usage":{}}`,
		},
		{
			name:      "length",
			answer:    `{"choices":[{"message":{"content":"{\"a\":"},"finish_reason":"length"}],"usage":{}}`,
			truncated: true,
		},
		{
			name:   "content filter",
			answer: `{"choices":[{"message":{"content":""},"finish_reason":"content_filter"}],"usage":{}}`,
		},
		{
			name:   "no text",
			answer: `{"choices":[{"message":{"content":""},"finish_reason":"stop"}],"usage":{}}`,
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
	err := ask(t, `{"choices":[{"message":{"content":"{\"a\":\"b\"}"},"finish_reason":"stop"}],"usage":{}}`)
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
