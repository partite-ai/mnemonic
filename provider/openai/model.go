// Package openai calls a chat model of the OpenAI API.
package openai

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/openai/openai-go"
	"github.com/openai/openai-go/option"
	"github.com/openai/openai-go/shared"
	"github.com/partite-ai/optional"

	"github.com/partite-ai/mnemonic/provider"
	"github.com/partite-ai/mnemonic/provider/model"
	"github.com/partite-ai/mnemonic/trace"
)

// A Model answers in a schema, so the answer holds the fields that were asked
// for and nothing else.
type Model struct {
	client     openai.Client
	model      string
	breakpoint bool
	effort     string
	verbosity  string
}

// An Option configures a [Model].
type Option func(*config)

type config struct {
	baseURL    string
	client     *http.Client
	breakpoint bool
	effort     string
	verbosity  string
	maxRetries optional.Optional[int]
}

// WithBaseURL sends the calls somewhere other than OpenAI, such as a service
// that answers the same requests.
func WithBaseURL(url string) Option {
	return func(c *config) { c.baseURL = url }
}

// WithCacheBreakpoint marks the end of the instructions as the point the
// service caches up to.
//
// Without it the service chooses where to break, and it breaks after the last
// message, which holds what one call reads and repeats for no other call. With
// it the cache holds the instructions, which every call of one shape repeats.
//
// The service rejects a request that holds it on a model that cannot take it,
// which is every model before GPT-5.6, and that reads as content the service
// will never accept. So this is off unless an application turns it on, and an
// application turns it on for a model it knows.
func WithCacheBreakpoint() Option {
	return func(c *config) { c.breakpoint = true }
}

// WithReasoningEffort sets how much a model thinks before it answers.
//
// A model that takes this reads its input, works out what it holds, and then
// writes the answer. The work between the two costs time and tokens, and how
// much of it to do is what this sets. The service names the levels, and it
// refuses a level that its model does not hold.
//
// An empty effort sends nothing, and the service uses its own default.
func WithReasoningEffort(effort string) Option {
	return func(c *config) { c.effort = effort }
}

// WithVerbosity sets how long an answer the service aims for: low, medium or
// high. An empty verbosity sends nothing, and the service uses its own
// default.
//
// It is not the same setting as the reasoning effort. The effort is how much
// the model works out before it answers, and this is how much it writes.
func WithVerbosity(verbosity string) Option {
	return func(c *config) { c.verbosity = verbosity }
}

// WithHTTPClient sets the client that carries the calls.
func WithHTTPClient(h *http.Client) Option {
	return func(c *config) { c.client = h }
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
//
// It covers the calls of [Model]. [Embedder] carries its own requests and
// makes each of them one time.
func WithMaxRetries(n int) Option {
	return func(c *config) { c.maxRetries = optional.Of(n) }
}

// New returns a model that calls name with key.
func New(key, name string, opts ...Option) (*Model, error) {
	if name == "" {
		return nil, errors.New("openai: the model is empty")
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
	return &Model{
		client:     openai.NewClient(request...),
		model:      name,
		breakpoint: c.breakpoint,
		effort:     c.effort,
		verbosity:  c.verbosity,
	}, nil
}

// Ask makes one call and reads the answer into into.
//
// The instructions go in the system message and nothing else does, and the
// input goes in the user message. The instructions are the same for every call
// of one shape. The service caches the longest prefix of a prompt it has seen
// before, so putting the stable text first and everything that varies after it
// is what makes the instructions the part that is read from the cache.
//
// The call also names the cache to read, with a key that follows the
// instructions. The service routes a read by that key, so every call of one
// shape reads one cache and no call looks for its prefix in another shape's.
func (m *Model) Ask(ctx context.Context, r *model.Request, into any) (model.Usage, error) {
	params := openai.ChatCompletionNewParams{
		Model: shared.ChatModel(m.model),
		Messages: []openai.ChatCompletionMessageParamUnion{
			openai.SystemMessage(r.Instructions),
			openai.UserMessage(r.Input),
		},
		ResponseFormat: openai.ChatCompletionNewParamsResponseFormatUnion{
			OfJSONSchema: &shared.ResponseFormatJSONSchemaParam{
				JSONSchema: shared.ResponseFormatJSONSchemaJSONSchemaParam{
					Name:   r.AnswerSchema.Name,
					Strict: openai.Bool(true),
					Schema: answerSchema(r.AnswerSchema),
				},
			},
		},
		PromptCacheKey: openai.String(cacheKey(r.Instructions)),
	}
	if m.effort != "" {
		params.ReasoningEffort = shared.ReasoningEffort(m.effort)
	}
	// The SDK states no field for either of these, so they go in as they are.
	// One call sets them together, because a second call would replace what
	// the first one set.
	extra := map[string]any{}
	if m.breakpoint {
		// The mark and the mode go together. The mode says that the service
		// breaks where it is told and nowhere else, so the mode without the
		// mark would leave the prompt with no break and nothing cached.
		//
		// The mark goes on the system message, which holds the instructions.
		// Everything up to the mark is read from the cache, and the input in
		// the user message, which changes with each call, is not.
		head := openai.ChatCompletionContentPartTextParam{Text: r.Instructions}
		head.SetExtraFields(map[string]any{
			"prompt_cache_breakpoint": map[string]any{"mode": "explicit"},
		})
		params.Messages[0] = openai.SystemMessage([]openai.ChatCompletionContentPartTextParam{head})
		extra["prompt_cache_options"] = map[string]any{"mode": "explicit"}
	}
	if m.verbosity != "" {
		extra["verbosity"] = m.verbosity
	}
	if len(extra) > 0 {
		params.SetExtraFields(extra)
	}

	res, err := m.client.Chat.Completions.New(ctx, params)
	if err != nil {
		return model.Usage{}, translate(err)
	}
	if len(res.Choices) == 0 {
		return model.Usage{}, errors.New("openai: the answer holds no choice")
	}
	choice := res.Choices[0]
	used := model.Usage{
		Input:  int(res.Usage.PromptTokens),
		Cached: int(res.Usage.PromptTokensDetails.CachedTokens),
		Output: int(res.Usage.CompletionTokens),
	}
	// Each of these stops the same way when the same content is asked again, so
	// each is a refusal.
	switch {
	case choice.Message.Refusal != "":
		return used, &provider.Refusal{Reason: choice.Message.Refusal}
	case choice.FinishReason == "length":
		return used, &provider.Refusal{
			Reason: "the answer reached the token limit",
			Err:    model.ErrTruncated,
		}
	case choice.FinishReason == "content_filter":
		return used, &provider.Refusal{Reason: "a content filter of the service stopped the answer"}
	case choice.Message.Content == "":
		// The answer is held to a schema, so an answer that ended where the
		// model chose to end and holds no text is not a fault that passes.
		return used, &provider.Refusal{Reason: "the answer holds no text"}
	}
	// The answer as the service returned it. A trace holds it beside what was
	// read out of it, so a reader sees what the model wrote and not only what
	// mnemonic kept of it.
	trace.Add(ctx, "answer", choice.Message.Content)
	trace.Addf(ctx, "usage", func() any { return used })

	if err := json.Unmarshal([]byte(choice.Message.Content), into); err != nil {
		return used, fmt.Errorf("openai: read the answer: %w", err)
	}
	return used, nil
}

// answerSchema is the object a service holds a model to: every field required,
// and no field that the schema does not name.
//
// The fields go in as the [jsonschema.Object] they are, and not as a Go map.
// A model that answers in a strict schema fills the fields in the order the
// schema states them, and a map would reach the service sorted by name.
func answerSchema(s model.Schema) map[string]any {
	return map[string]any{
		"type":                 "object",
		"properties":           s.Fields,
		"required":             s.Fields.Names(),
		"additionalProperties": false,
	}
}

// cacheKey is the key a call of one shape reads its cache under. The
// instructions are what a call of one shape repeats, so the key follows them.
func cacheKey(instructions string) string {
	sum := sha256.Sum256([]byte(instructions))
	return hex.EncodeToString(sum[:8])
}

// translate turns an error of the API into one that mnemonic can act on. A
// request that this content will never satisfy is a refusal, and everything
// else is a fault that may pass.
func translate(err error) error {
	var apiErr *openai.Error
	if !errors.As(err, &apiErr) {
		return err
	}
	switch apiErr.StatusCode {
	case http.StatusBadRequest, http.StatusRequestEntityTooLarge,
		http.StatusUnprocessableEntity:
		return &provider.Refusal{
			Reason: fmt.Sprintf("the service refused the request: %s", apiErr.Message),
			Err:    err,
		}
	case http.StatusTooManyRequests, http.StatusServiceUnavailable:
		// The service is over its limit, or it has more work than it can take.
		// Either one passes, and the answer to both is to wait.
		return &provider.RateLimit{
			After:  retryAfter(apiErr.Response),
			Reason: fmt.Sprintf("the service is busy: %s", apiErr.Message),
			Err:    err,
		}
	default:
		return err
	}
}

// retryAfter is how long a service asked mnemonic to wait, and zero when it
// asked for no time. The HTTP standard states it in seconds or as the moment
// to wait for, and a service can state milliseconds instead.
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
