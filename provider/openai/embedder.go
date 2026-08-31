package openai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/partite-ai/mnemonic/provider"
	"github.com/partite-ai/mnemonic/provider/embedding"
)

// DefaultBaseURL is where an embedder sends its requests when the application
// names no other place.
const DefaultBaseURL = "https://api.openai.com/v1"

// bodyLimit bounds what an embedder reads from an error response, so a service
// that answers with a web page does not fill memory.
const bodyLimit = 8 << 10

// EmbedderConfig says which service an embedder calls and what it asks for.
type EmbedderConfig struct {
	// Model is the name the service knows the model by, such as
	// text-embedding-3-small. It is required.
	Model string

	// Dimensions asks the service for vectors of a size, for a model that can
	// give more than one. The embedder sends it with each request, and it is
	// the size that [Embedder.Format] states.
	//
	// Set it for a model that can be asked for fewer dimensions than it
	// produces by default, such as the third generation of the OpenAI models.
	// A service that does not know the parameter refuses a request that
	// carries it, so set ModelDimensions for every other model.
	Dimensions int

	// ModelDimensions states the size that the model produces when it is not
	// asked for one. The embedder sends nothing for it, and it is the size
	// that [Embedder.Format] states.
	//
	// Set it for a model with a size of its own, which is most of them. A
	// request that carried the size would be refused by a service that does
	// not know the parameter, and mnemonic needs the size before it makes a
	// request: a re-embed queues the records that hold no embedding in a
	// format, and it reads that format from the embedder.
	//
	// One of this and Dimensions is required, and setting both is a fault:
	// they state the same thing, and a service that is asked for a size
	// answers with it.
	ModelDimensions int

	// APIKey is sent as a bearer token. A service that needs none takes an
	// empty key.
	APIKey string

	// BaseURL is the address of the API, up to but not including the path of
	// the call. It defaults to [DefaultBaseURL].
	BaseURL string

	// HTTPClient sends the requests. It defaults to [http.DefaultClient], and
	// an application that wants a timeout or a proxy supplies its own.
	HTTPClient *http.Client
}

// An Embedder turns text into vectors through a service that speaks the
// OpenAI API.
type Embedder struct {
	cfg  EmbedderConfig
	url  string
	http *http.Client
}

var _ embedding.Embedder = (*Embedder)(nil)

// NewEmbedder returns an embedder over the service the configuration names.
func NewEmbedder(cfg EmbedderConfig) (*Embedder, error) {
	if cfg.Model == "" {
		return nil, fmt.Errorf("openai: no model")
	}
	if cfg.Dimensions < 0 || cfg.ModelDimensions < 0 {
		return nil, fmt.Errorf("openai: a negative number of dimensions")
	}
	if cfg.Dimensions > 0 && cfg.ModelDimensions > 0 {
		return nil, fmt.Errorf("openai: %d dimensions to ask for and %d that the model produces,"+
			" want one of the two", cfg.Dimensions, cfg.ModelDimensions)
	}
	if cfg.Dimensions == 0 && cfg.ModelDimensions == 0 {
		return nil, fmt.Errorf("openai: no dimensions: set Dimensions for a model that takes a" +
			" size, and ModelDimensions for a model with a size of its own")
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = DefaultBaseURL
	}
	client := cfg.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}
	return &Embedder{
		cfg:  cfg,
		url:  strings.TrimSuffix(cfg.BaseURL, "/") + "/embeddings",
		http: client,
	}, nil
}

// Format returns the model and the size that this embedder produces, which is
// the size the configuration states.
func (e *Embedder) Format() embedding.Format {
	size := e.cfg.Dimensions
	if size == 0 {
		size = e.cfg.ModelDimensions
	}
	return embedding.Format{Model: e.cfg.Model, Dimensions: size}
}

type embedRequest struct {
	Model      string   `json:"model"`
	Input      []string `json:"input"`
	Dimensions int      `json:"dimensions,omitempty"`
}

type embedResponse struct {
	Data []struct {
		Index     int       `json:"index"`
		Embedding []float32 `json:"embedding"`
	} `json:"data"`
}

type errorResponse struct {
	Error struct {
		Message string `json:"message"`
		Type    string `json:"type"`
		Code    string `json:"code"`
	} `json:"error"`
}

// Embed returns one vector for each text, in the order the texts were given,
// with the format that produced them.
//
// It reports a [provider.Refusal] when the service refused the content, which
// it answers with 400, 413 or 422, and a [provider.RateLimit] when the service
// is over its limit or has more work than it can take, which it answers with
// 429 or 503. Every other failure may pass, so mnemonic runs that work
// again.
func (e *Embedder) Embed(ctx context.Context, texts []string) (embedding.Result, error) {
	var none embedding.Result
	if len(texts) == 0 {
		return none, nil
	}
	body, err := json.Marshal(embedRequest{
		Model:      e.cfg.Model,
		Input:      texts,
		Dimensions: e.cfg.Dimensions,
	})
	if err != nil {
		return none, fmt.Errorf("openai: write request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.url, bytes.NewReader(body))
	if err != nil {
		return none, fmt.Errorf("openai: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if e.cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+e.cfg.APIKey)
	}

	res, err := e.http.Do(req)
	if err != nil {
		return none, fmt.Errorf("openai: embed: %w", err)
	}
	defer res.Body.Close()

	if res.StatusCode != http.StatusOK {
		return none, e.failure(res)
	}
	var parsed embedResponse
	if err := json.NewDecoder(res.Body).Decode(&parsed); err != nil {
		return none, fmt.Errorf("openai: read response: %w", err)
	}
	if len(parsed.Data) != len(texts) {
		return none, fmt.Errorf("openai: %d embeddings for %d texts", len(parsed.Data), len(texts))
	}

	// One call gives one format, so every vector holds the same number of
	// dimensions and the first of them settles the size.
	size := len(parsed.Data[0].Embedding)
	if size == 0 {
		return none, fmt.Errorf("openai: an embedding of no dimensions")
	}
	// A service is free to pass over a size it was asked for, and a model can
	// be configured with a size that is not the one it produces. An embedding
	// of the wrong size would compare against nothing.
	if want := e.Format().Dimensions; size != want {
		return none, fmt.Errorf("openai: embeddings of %d dimensions, want the %d the format states",
			size, want)
	}
	// The API states that the order of the data is not promised, so the index
	// of each entry decides where its vector goes. An index outside the texts,
	// or one that two entries hold, would pair a vector with another text. The
	// count is checked above, so an answer that passes both checks fills every
	// place.
	out := make([][]float32, len(texts))
	for _, d := range parsed.Data {
		if d.Index < 0 || d.Index >= len(texts) {
			return none, fmt.Errorf("openai: an embedding at index %d for %d texts", d.Index, len(texts))
		}
		if out[d.Index] != nil {
			return none, fmt.Errorf("openai: two embeddings at index %d", d.Index)
		}
		if len(d.Embedding) != size {
			return none, fmt.Errorf("openai: embeddings of %d and %d dimensions in one answer",
				size, len(d.Embedding))
		}
		out[d.Index] = d.Embedding
	}
	return embedding.Result{Format: e.Format(), Vectors: out}, nil
}

// failure reads what the service said and reports whether it refused the
// content or failed to answer.
func (e *Embedder) failure(res *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(res.Body, bodyLimit))
	message := strings.TrimSpace(string(body))
	var parsed errorResponse
	if json.Unmarshal(body, &parsed) == nil && parsed.Error.Message != "" {
		message = parsed.Error.Message
	}
	switch res.StatusCode {
	case http.StatusBadRequest, http.StatusRequestEntityTooLarge, http.StatusUnprocessableEntity:
		// The service read the request and would not take the content. Running
		// this again produces the same answer.
		return &provider.Refusal{Reason: message}
	case http.StatusTooManyRequests, http.StatusServiceUnavailable:
		// The service is over its limit, or it has more work than it can take.
		// Either one passes, and the answer to both is to wait.
		return &provider.RateLimit{
			After:  retryAfter(res),
			Reason: fmt.Sprintf("the service is busy: %s", message),
		}
	default:
		return fmt.Errorf("openai: embed: %s: %s", res.Status, message)
	}
}
