// Package anthropic calls a model of the Anthropic API.
//
// It supplies a model that answers in a schema. Embeddings come from another
// provider, because the API serves no embedding model.
package anthropic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"
	"github.com/partite-ai/optional"

	"github.com/partite-ai/mnemonic/provider"
	"github.com/partite-ai/mnemonic/provider/model"
	"github.com/partite-ai/mnemonic/trace"
)

// DefaultMaxTokens is the largest answer a call asks for when the application
// names no other size. A limit that is too low stops the answer part way and
// loses the whole of it.
const DefaultMaxTokens = 8192

// A Model answers in a schema, so the answer holds the fields that were asked
// for and nothing else.
type Model struct {
	client    anthropic.Client
	model     string
	maxTokens int64
}

// An Option configures a [Model].
type Option func(*config)

type config struct {
	baseURL    string
	client     *http.Client
	maxTokens  int64
	maxRetries optional.Optional[int]
}

// WithBaseURL sends the calls somewhere other than the Anthropic API.
func WithBaseURL(url string) Option {
	return func(c *config) { c.baseURL = url }
}

// WithHTTPClient sets the client that carries the calls.
func WithHTTPClient(h *http.Client) Option {
	return func(c *config) { c.client = h }
}

// WithMaxTokens sets the largest answer a call asks for. It defaults to
// [DefaultMaxTokens].
func WithMaxTokens(n int64) Option {
	return func(c *config) { c.maxTokens = n }
}

// WithMaxRetries sets how many times the SDK runs a call again on a fault it
// can retry: a timeout, a rate limit, or a fault of the service. It waits
// longer after each one, and it waits for the time a rate limit names.
//
// It defaults to two. Zero makes every call one time, which is what an
// application sets when a layer above the model does the waiting, such as
// [github.com/partite-ai/mnemonic/provider/backoff]. The SDK waits for the
// time a rate limit names and puts no ceiling on it, so a service that asks
// for an hour holds the call for an hour.
func WithMaxRetries(n int) Option {
	return func(c *config) { c.maxRetries = optional.Of(n) }
}

// New returns a model that calls name with key.
func New(key, name string, opts ...Option) (*Model, error) {
	if name == "" {
		return nil, errors.New("anthropic: the model is empty")
	}
	var c config
	for _, opt := range opts {
		opt(&c)
	}
	request := []option.RequestOption{option.WithAPIKey(key)}
	if c.baseURL != "" {
		request = append(request, option.WithBaseURL(c.baseURL))
	}
	if c.client != nil {
		request = append(request, option.WithHTTPClient(c.client))
	}
	if c.maxRetries.HasValue() {
		request = append(request, option.WithMaxRetries(c.maxRetries.Value()))
	}
	if c.maxTokens == 0 {
		c.maxTokens = DefaultMaxTokens
	}
	return &Model{
		client:    anthropic.NewClient(request...),
		model:     name,
		maxTokens: c.maxTokens,
	}, nil
}

// Ask makes one call and reads the answer into into.
//
// The instructions go in the system prompt and nothing else does, because they
// are the same for every call of one shape. The mark for the cache sits on that
// block and so falls at the end of the instructions: everything up to it is
// read from the cache, and everything after it, which is what changes with each
// call, is not. A run over many calls of one shape pays for the instructions
// one time.
func (m *Model) Ask(ctx context.Context, r *model.Request, into any) (model.Usage, error) {
	res, err := m.client.Messages.New(ctx, anthropic.MessageNewParams{
		Model:     anthropic.Model(m.model),
		MaxTokens: m.maxTokens,
		System: []anthropic.TextBlockParam{{
			Text:         r.Instructions,
			CacheControl: anthropic.NewCacheControlEphemeralParam(),
		}},
		Messages: []anthropic.MessageParam{
			anthropic.NewUserMessage(anthropic.NewTextBlock(r.Input)),
		},
		OutputConfig: anthropic.OutputConfigParam{
			Format: anthropic.JSONOutputFormatParam{Schema: shapeOf(r.AnswerSchema)},
		},
	})
	if err != nil {
		return model.Usage{}, translate(err)
	}
	used := model.Usage{
		Input:  int(res.Usage.InputTokens),
		Cached: int(res.Usage.CacheReadInputTokens),
		Output: int(res.Usage.OutputTokens),
	}
	if err := stopped(res); err != nil {
		return used, err
	}
	var text strings.Builder
	for _, block := range res.Content {
		if block.Type == "text" {
			text.WriteString(block.Text)
		}
	}
	if text.Len() == 0 {
		// The answer is held to a schema, so an answer that ended where the
		// model chose to end and holds no text is not a fault that passes.
		return used, &provider.Refusal{Reason: "the answer holds no text"}
	}
	trace.Add(ctx, "answer", text.String())
	trace.Addf(ctx, "usage", func() any { return used })

	if err := json.Unmarshal([]byte(text.String()), into); err != nil {
		return used, fmt.Errorf("anthropic: read the answer: %w", err)
	}
	return used, nil
}

// stopped returns the error for an answer that the model did not finish, and
// nil for one it did.
//
// Each of these stops the same way when the same content is asked again, so
// each is a refusal. An answer that reached a token limit, of the call or of
// the context window of the model, also holds [model.ErrTruncated].
func stopped(res *anthropic.Message) error {
	switch res.StopReason {
	case anthropic.StopReasonMaxTokens:
		return &provider.Refusal{
			Reason: "the answer reached the largest answer the call asked for",
			Err:    model.ErrTruncated,
		}
	case anthropic.StopReasonModelContextWindowExceeded:
		return &provider.Refusal{
			Reason: "the answer reached the context window of the model",
			Err:    model.ErrTruncated,
		}
	case anthropic.StopReasonRefusal:
		reason := "the model refused the content"
		if c := res.StopDetails.Category; c != "" {
			reason += fmt.Sprintf(" (%s)", c)
		}
		if e := res.StopDetails.Explanation; e != "" {
			reason += ": " + e
		}
		return &provider.Refusal{Reason: reason}
	default:
		return nil
	}
}

// shapeOf turns the fields of an answer into the object the service holds a
// model to: every field required, and no field that the schema does not name.
//
// The fields go in as the [jsonschema.Object] they are, and not as a Go map.
// A model that answers in a strict schema fills the fields in the order the
// schema states them, and a map would reach the service sorted by name.
func shapeOf(s model.Schema) map[string]any {
	return map[string]any{
		"type":                 "object",
		"properties":           s.Fields,
		"required":             s.Fields.Names(),
		"additionalProperties": false,
	}
}

// translate turns an error of the API into one that mnemonic can act on. A
// request that this content will never satisfy is a refusal, and everything
// else is a fault that may pass.
func translate(err error) error {
	var apiErr *anthropic.Error
	if !errors.As(err, &apiErr) {
		return err
	}
	switch apiErr.StatusCode {
	case http.StatusBadRequest, http.StatusRequestEntityTooLarge,
		http.StatusUnprocessableEntity:
		return &provider.Refusal{
			Reason: fmt.Sprintf("the service refused the request: %s", apiErr.Error()),
			Err:    err,
		}
	case http.StatusTooManyRequests, statusOverloaded:
		// The service is over its limit, or it has more work than it can take.
		// Either one passes, and the answer to both is to wait.
		return &provider.RateLimit{
			After:  retryAfter(apiErr.Response),
			Reason: fmt.Sprintf("the service is busy: %s", apiErr.Error()),
			Err:    err,
		}
	default:
		return err
	}
}

// statusOverloaded is what the Anthropic API answers when it has more work
// than it can take. It is not a status of the HTTP standard.
const statusOverloaded = 529

// retryAfter is how long a service asked mnemonic to wait, and zero when it
// asked for no time. The API states it in milliseconds, and the HTTP standard
// in seconds or as the moment to wait for.
func retryAfter(res *http.Response) time.Duration {
	if res == nil {
		return 0
	}
	if ms := res.Header.Get("Retry-After-Ms"); ms != "" {
		if n, err := strconv.Atoi(ms); err == nil && n > 0 {
			return time.Duration(n) * time.Millisecond
		}
	}
	after := res.Header.Get("Retry-After")
	if after == "" {
		return 0
	}
	if n, err := strconv.Atoi(after); err == nil {
		if n <= 0 {
			return 0
		}
		return time.Duration(n) * time.Second
	}
	at, err := http.ParseTime(after)
	if err != nil {
		return 0
	}
	return max(time.Until(at), 0)
}
