package openai

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

// embedderAnswering returns an embedder whose service answers every request
// with the body given.
func embedderAnswering(t *testing.T, body string) *Embedder {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	e, err := NewEmbedder(EmbedderConfig{Model: "m", ModelDimensions: 2, BaseURL: srv.URL})
	if err != nil {
		t.Fatalf("NewEmbedder() = %v", err)
	}
	return e
}

// The service does not promise the order of its answer, so each vector goes to
// the text its index names.
func TestAnEmbeddingGoesToTheTextItsIndexNames(t *testing.T) {
	e := embedderAnswering(t, `{"data":[
		{"index":2,"embedding":[2,2]},
		{"index":0,"embedding":[0,0]},
		{"index":1,"embedding":[1,1]}]}`)
	got, err := e.Embed(t.Context(), []string{"zero", "one", "two"})
	if err != nil {
		t.Fatalf("Embed() = %v", err)
	}
	for i, v := range got.Vectors {
		if want := []float32{float32(i), float32(i)}; !slices.Equal(v, want) {
			t.Errorf("text %d has the vector %v, want %v", i, v, want)
		}
	}
}

// An answer whose indexes do not name each text one time pairs a vector with
// another text, so it is an error.
func TestAnAnswerWhoseIndexesDoNotNameEachTextIsAnError(t *testing.T) {
	for name, body := range map[string]string{
		"a repeated index": `{"data":[
			{"index":0,"embedding":[0,0]},
			{"index":0,"embedding":[1,1]}]}`,
		"an index past the texts": `{"data":[
			{"index":0,"embedding":[0,0]},
			{"index":2,"embedding":[1,1]}]}`,
		"a negative index": `{"data":[
			{"index":-1,"embedding":[0,0]},
			{"index":1,"embedding":[1,1]}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			e := embedderAnswering(t, body)
			if got, err := e.Embed(t.Context(), []string{"zero", "one"}); err == nil {
				t.Errorf("Embed() = %v, want an error", got.Vectors)
			}
		})
	}
}
