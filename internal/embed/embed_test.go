package embed

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/partite-ai/mnemonic/provider/embedding"
)

// an answer is an embedder that returns what a test set, whatever it is asked.
// It states the format of that answer, so the check of the format passes and
// the checks under test are the ones that run.
type answer struct{ res embedding.Result }

func (a answer) Format() embedding.Format { return a.res.Format }

func (a answer) Embed(context.Context, []string) (embedding.Result, error) {
	return a.res, nil
}

func TestAResponseThatDoesNotAnswerTheTextsIsAFault(t *testing.T) {
	for name, res := range map[string]embedding.Result{
		"more vectors than texts": {
			Format:  embedding.Format{Model: "fake", Dimensions: 1},
			Vectors: [][]float32{{1}, {2}, {3}},
		},
		"vectors under the format": {
			Format:  embedding.Format{Model: "fake", Dimensions: 3},
			Vectors: [][]float32{{1}, {2}},
		},
		"a format of no dimensions": {
			Format: embedding.Format{Model: "fake"},
		},
	} {
		got, err := Checked(answer{res}).Embed(t.Context(), []string{"one", "two"})
		if err == nil {
			t.Errorf("%s: Embed() = %v, want a fault", name, got)
		}
	}
}

func TestAResponseThatAnswersTheTextsComesBackWhole(t *testing.T) {
	res := embedding.Result{
		Format:  embedding.Format{Model: "fake", Dimensions: 2},
		Vectors: [][]float32{{1, 2}, {3, 4}},
	}
	got, err := Checked(answer{res}).Embed(t.Context(), []string{"one", "two"})
	if err != nil {
		t.Fatalf("Embed() = %v, want a response that answers the texts to pass", err)
	}
	if len(got.Vectors) != 2 || got.Format.Dimensions != 2 {
		t.Errorf("Embed() = %v, want the response as it came", got)
	}
}

// An engine with no embedder stays an engine with no embedder.
func TestCheckedOfNoEmbedderIsNoEmbedder(t *testing.T) {
	if got := Checked(nil); got != nil {
		t.Errorf("Checked(nil) = %v, want nil", got)
	}
}

// a claimant is an embedder that states one format and answers with another.
type claimant struct {
	states embedding.Format
	res    embedding.Result
}

func (c claimant) Format() embedding.Format { return c.states }

func (c claimant) Embed(context.Context, []string) (embedding.Result, error) {
	return c.res, nil
}

func TestAResultInAnotherFormatThanTheEmbedderStatesIsAFault(t *testing.T) {
	em := claimant{
		states: embedding.Format{Model: "new", Dimensions: 2},
		res: embedding.Result{
			Format:  embedding.Format{Model: "old", Dimensions: 2},
			Vectors: [][]float32{{1, 2}},
		},
	}
	if got, err := Checked(em).Embed(t.Context(), []string{"one"}); err == nil {
		t.Errorf("Embed() = %v, want a fault", got)
	}
}

// a requests embedder keeps the texts of each request, and fails the request
// whose place is fail, counted from one.
type requests struct {
	fail int
	sent [][]string
}

func (r *requests) Format() embedding.Format { return embedding.Format{Model: "fake", Dimensions: 1} }

func (r *requests) Embed(_ context.Context, texts []string) (embedding.Result, error) {
	r.sent = append(r.sent, slices.Clone(texts))
	if len(r.sent) == r.fail {
		return embedding.Result{}, errors.New("the service is down")
	}
	vectors := make([][]float32, len(texts))
	for i, text := range texts {
		vectors[i] = []float32{float32(len(text))}
	}
	return embedding.Result{Format: r.Format(), Vectors: vectors}, nil
}

// Texts sends the texts in requests of the size given, and each embedding
// comes back in the place of its text.
func TestTextsSendsRequestsOfTheSize(t *testing.T) {
	em := &requests{}
	texts := []string{"a", "bb", "ccc", "dddd", "eeeee"}
	got, err := Texts(t.Context(), em, texts, 2)
	if err != nil {
		t.Fatalf("Texts() = %v", err)
	}
	want := [][]string{{"a", "bb"}, {"ccc", "dddd"}, {"eeeee"}}
	if !slices.EqualFunc(em.sent, want, slices.Equal) {
		t.Errorf("the requests held %v, want %v", em.sent, want)
	}
	for i, text := range texts {
		if len(got[i].Vector) != 1 || got[i].Vector[0] != float32(len(text)) {
			t.Errorf("the embedding of %q is %v, want the vector of that text", text, got[i].Vector)
		}
	}
}

// A request that fails leaves its texts with no embedding, and the requests
// after it still run.
func TestARequestThatFailsLeavesOnlyItsTextsWithNoEmbedding(t *testing.T) {
	em := &requests{fail: 2}
	got, err := Texts(t.Context(), em, []string{"a", "bb", "ccc", "dddd", "eeeee"}, 2)
	if err == nil {
		t.Error("Texts() = nil, want the error of the request that failed")
	}
	if len(em.sent) != 3 {
		t.Errorf("sent %d requests, want all 3", len(em.sent))
	}
	for i, want := range []bool{true, true, false, false, true} {
		if held := len(got[i].Vector) > 0; held != want {
			t.Errorf("text %d holds an embedding: %v, want %v", i, held, want)
		}
	}
}
