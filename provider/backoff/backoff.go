// Package backoff waits out a service that is rate limiting mnemonic.
//
// A model of a service takes so much work at a time. The call that goes over
// that limit is refused with a time to wait, and mnemonic makes many calls at
// once: a consolidation pass runs a wave of them, and the batcher that embeds
// keeps several in flight. Each of those calls meets the same limit, so a
// service that pushed one call back pushes all of them back.
//
// A model that this package wraps holds the time that one service asked for.
// The call that meets the limit waits for that time and asks again, and every
// other call to that service waits with it and makes no request at all. So a
// wave of twelve meets the limit one time rather than twelve times.
//
// This layer is optional, and a provider that carries its own retry needs none
// of it for a single call. What it adds is the one wait that covers the calls
// that run beside each other, and a bound on how long a call waits at all.
//
// An application that adds it takes the retry of the provider out of the way,
// with [github.com/partite-ai/mnemonic/provider/openai.WithMaxRetries] or the
// one of its own provider, so that one layer does the waiting. The SDK of a
// service waits for the time a rate limit names and puts no ceiling on it, so
// a service that asks for an hour holds the call for an hour and [WithMaxWait]
// never sees it. What the provider then no longer runs again is a fault of the
// system, such as a timeout or a connection that closed, and the queue answers
// those: the job fails and the backoff of a retry holds it.
//
// A limit that outlasts the waits here is returned to the caller as it
// arrived. It is a fault that passes, so the work goes back in the queue and
// the failure policy of the engine holds it back in the ordinary way.
package backoff

import (
	"context"
	"math/rand/v2"
	"sync"
	"time"

	"github.com/partite-ai/mnemonic/provider"
	"github.com/partite-ai/mnemonic/provider/embedding"
	"github.com/partite-ai/mnemonic/provider/model"
)

const (
	// DefaultAttempts is how many times a call is made again by default.
	DefaultAttempts = 3

	// DefaultWait is how long a call waits by default when the service named
	// no time. It doubles with each attempt.
	DefaultWait = 5 * time.Second

	// DefaultMaxWait is the longest a call waits by default.
	DefaultMaxWait = time.Minute
)

// A config is what a wrapper was made with.
type config struct {
	attempts int
	wait     time.Duration
	maxWait  time.Duration
}

// An Option is one setting of a wrapper.
type Option func(*config)

// WithAttempts sets how many times a call that meets a rate limit is made
// again. It defaults to [DefaultAttempts], and zero returns the limit to the
// caller without a wait.
func WithAttempts(n int) Option {
	return func(c *config) { c.attempts = max(n, 0) }
}

// WithWait sets how long to wait when the service named no time. It doubles
// with each attempt, and it defaults to [DefaultWait].
//
// A service that names a time is waited for that time, whatever this holds.
func WithWait(d time.Duration) Option {
	return func(c *config) { c.wait = d }
}

// WithMaxWait sets the longest a call waits. It defaults to [DefaultMaxWait].
//
// A service that asks for longer than this is not waited for: the call returns
// the limit, the work goes back in the queue, and the process runs other work
// in the meantime. A wait that holds a worker for the whole of a long limit
// would leave the queue busy with nothing running.
func WithMaxWait(d time.Duration) Option {
	return func(c *config) { c.maxWait = d }
}

// Model returns a model that waits out the rate limits of the model given.
//
// The calls of one returned model wait for each other, and the calls of two of
// them do not. So an application wraps one time for one service, and gives
// that one model to every option that takes one: an extraction model and a
// consolidation model that are one service then hold one wait between them.
//
// It returns nil for a nil model, so an engine with none stays an engine with
// none.
func Model(m model.Model, opts ...Option) model.Model {
	if m == nil {
		return nil
	}
	return &limitedModel{model: m, wait: newWait(opts)}
}

// Embedder returns an embedder that waits out the rate limits of the embedder
// given. It works in the way [Model] does.
//
// An embedder is wrapped on its own unless it shares a limit with a model of
// the same service. Most services count the two apart.
//
// It returns nil for a nil embedder, so an engine with none stays an engine
// with none.
func Embedder(e embedding.Embedder, opts ...Option) embedding.Embedder {
	if e == nil {
		return nil
	}
	return &limitedEmbedder{embedder: e, wait: newWait(opts)}
}

// A limitedModel is a model whose calls wait out a rate limit together.
type limitedModel struct {
	model model.Model
	wait  *waiting
}

func (l *limitedModel) Ask(ctx context.Context, r *model.Request, into any) (model.Usage, error) {
	var used model.Usage
	err := l.wait.run(ctx, func(ctx context.Context) error {
		var err error
		used, err = l.model.Ask(ctx, r, into)
		return err
	})
	return used, err
}

// A limitedEmbedder is an embedder whose calls wait out a rate limit together.
type limitedEmbedder struct {
	embedder embedding.Embedder
	wait     *waiting
}

func (l *limitedEmbedder) Format() embedding.Format { return l.embedder.Format() }

func (l *limitedEmbedder) Embed(ctx context.Context, texts []string) (embedding.Result, error) {
	var out embedding.Result
	err := l.wait.run(ctx, func(ctx context.Context) error {
		var err error
		out, err = l.embedder.Embed(ctx, texts)
		return err
	})
	return out, err
}

// A waiting is the time one service asked for, and what every call to that
// service waits for.
type waiting struct {
	cfg config

	mu    sync.Mutex
	until time.Time
}

// newWait returns the waiting that the options describe.
func newWait(opts []Option) *waiting {
	c := config{attempts: DefaultAttempts, wait: DefaultWait, maxWait: DefaultMaxWait}
	for _, opt := range opts {
		opt(&c)
	}
	if c.wait <= 0 {
		c.wait = DefaultWait
	}
	if c.maxWait <= 0 {
		c.maxWait = DefaultMaxWait
	}
	return &waiting{cfg: c}
}

// run makes the call, and makes it again for as long as the service is busy
// and the attempts hold out.
func (w *waiting) run(ctx context.Context, call func(context.Context) error) error {
	for attempt := 0; ; attempt++ {
		if err := w.hold(ctx); err != nil {
			return err
		}
		err := call(ctx)
		after, limited := provider.Limited(err)
		if !limited || attempt >= w.cfg.attempts {
			return err
		}
		if !w.busy(after, attempt) {
			// Longer than this layer waits. The caller decides what becomes of
			// the work.
			return err
		}
	}
}

// busy records that the service will take no work before a time, and reports
// whether that time is one to wait for. A service that asks for longer than
// the setting allows is not recorded, so the calls that follow this one are
// not held back by a wait that this one would not take.
func (w *waiting) busy(after time.Duration, attempt int) bool {
	if after <= 0 {
		// The service named no time, so the wait is the one of this layer and
		// it doubles with each attempt.
		after = w.cfg.wait << min(attempt, 16)
	}
	if after > w.cfg.maxWait {
		return false
	}
	until := time.Now().Add(after)
	w.mu.Lock()
	defer w.mu.Unlock()
	if until.After(w.until) {
		w.until = until
	}
	return true
}

// hold waits for the time the service asked for, and returns at once when the
// service asked for none. A call that met the limit while this one waited puts
// the time out further, so the wait is taken again until none is left.
//
// Each call waits a little longer than the time itself. Calls that run beside
// each other meet one limit and wait for one time, and a wave of them released
// in one moment is the next limit.
func (w *waiting) hold(ctx context.Context) error {
	for {
		w.mu.Lock()
		until := w.until
		w.mu.Unlock()

		left := time.Until(until)
		if left <= 0 {
			return nil
		}
		left += rand.N(left/4 + time.Millisecond)

		timer := time.NewTimer(left)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}
