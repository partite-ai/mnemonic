package backoff_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/partite-ai/mnemonic/provider"
	"github.com/partite-ai/mnemonic/provider/backoff"
	"github.com/partite-ai/mnemonic/provider/model"
)

// A busy is a model that reports a rate limit for its first n calls, and
// answers the calls after those.
type busy struct {
	mu    sync.Mutex
	calls []time.Time
	limit int
	after time.Duration
	err   error
}

func (b *busy) Ask(ctx context.Context, r *model.Request, into any) (model.Usage, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.calls = append(b.calls, time.Now())
	if b.err != nil {
		return model.Usage{}, b.err
	}
	if len(b.calls) <= b.limit {
		return model.Usage{}, &provider.RateLimit{After: b.after, Reason: "over the limit"}
	}
	return model.Usage{Output: 1}, nil
}

func (b *busy) count() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.calls)
}

func ask(t *testing.T, m model.Model) error {
	t.Helper()
	_, err := m.Ask(t.Context(), &model.Request{Instructions: "say a thing"}, new(struct{}))
	return err
}

func TestACallWaitsOutTheTimeTheServiceNamedAndAsksAgain(t *testing.T) {
	b := &busy{limit: 1, after: 20 * time.Millisecond}
	m := backoff.Model(b)

	at := time.Now()
	if err := ask(t, m); err != nil {
		t.Fatalf("Ask() = %v, want the answer of the call that followed the wait", err)
	}
	if took := time.Since(at); took < 20*time.Millisecond {
		t.Errorf("the call took %s, want the %s the service asked for", took, 20*time.Millisecond)
	}
	if b.count() != 2 {
		t.Errorf("the model was asked %d times, want the one that met the limit and the one that followed", b.count())
	}
}

// A window is a service that will take no work for a time. The first call
// starts that time, and every call that arrives before it ends is refused with
// what is left of it.
type window struct {
	mu       sync.Mutex
	busyFor  time.Duration
	until    time.Time
	refusals int
	answers  int
}

func (w *window) Ask(ctx context.Context, r *model.Request, into any) (model.Usage, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	now := time.Now()
	if w.until.IsZero() {
		w.until = now.Add(w.busyFor)
	}
	if now.Before(w.until) {
		w.refusals++
		return model.Usage{}, &provider.RateLimit{
			After:  w.until.Sub(now),
			Reason: "over the limit",
		}
	}
	w.answers++
	return model.Usage{Output: 1}, nil
}

func TestTheCallsOfOneServiceWaitForEachOther(t *testing.T) {
	// The service takes no work for 50ms. Nine calls run at once, so a layer
	// that held no wait between them would send each of them into that window
	// again and again until its attempts ran out.
	//
	// The wait is recorded when the first limit arrives, so a call that is
	// already in flight at that moment meets the limit as well. What the wait
	// states is that no call meets it a second time.
	w := &window{busyFor: 50 * time.Millisecond}
	m := backoff.Model(w)

	var wg sync.WaitGroup
	var failed atomic.Int64
	for range 9 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := ask(t, m); err != nil {
				failed.Add(1)
			}
		}()
	}
	wg.Wait()

	if n := failed.Load(); n != 0 {
		t.Errorf("%d calls failed, want none", n)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.answers != 9 {
		t.Errorf("the service answered %d calls, want all nine", w.answers)
	}
	if w.refusals > 9 {
		t.Errorf("the service refused %d calls, want no call to meet the limit twice", w.refusals)
	}
}

func TestALimitThatOutlastsTheWaitsIsReturned(t *testing.T) {
	b := &busy{limit: 100, after: time.Millisecond}
	m := backoff.Model(b, backoff.WithAttempts(2))

	err := ask(t, m)
	if _, limited := provider.Limited(err); !limited {
		t.Fatalf("Ask() = %v, want the rate limit the service reported", err)
	}
	if b.count() != 3 {
		t.Errorf("the model was asked %d times, want the first and the two attempts", b.count())
	}
}

func TestALimitLongerThanTheSettingIsNotWaitedFor(t *testing.T) {
	b := &busy{limit: 1, after: time.Hour}
	m := backoff.Model(b, backoff.WithMaxWait(time.Second))

	at := time.Now()
	err := ask(t, m)
	if _, limited := provider.Limited(err); !limited {
		t.Fatalf("Ask() = %v, want the rate limit the service reported", err)
	}
	if took := time.Since(at); took > time.Second {
		t.Errorf("the call took %s, want it to return rather than wait for the hour", took)
	}
	if b.count() != 1 {
		t.Errorf("the model was asked %d times, want the one that met the limit", b.count())
	}
}

func TestAServiceThatNamedNoTimeWaitsTheTimeOfTheLayer(t *testing.T) {
	b := &busy{limit: 1}
	m := backoff.Model(b, backoff.WithWait(20*time.Millisecond))

	at := time.Now()
	if err := ask(t, m); err != nil {
		t.Fatalf("Ask() = %v", err)
	}
	if took := time.Since(at); took < 20*time.Millisecond {
		t.Errorf("the call took %s, want the wait of the layer", took)
	}
}

func TestEveryOtherFailureIsReturnedAsItIs(t *testing.T) {
	refusal := &provider.Refusal{Reason: "the content is too long"}
	b := &busy{err: refusal}
	m := backoff.Model(b)

	err := ask(t, m)
	if !errors.Is(err, error(refusal)) {
		t.Fatalf("Ask() = %v, want the refusal", err)
	}
	if b.count() != 1 {
		t.Errorf("the model was asked %d times, want one: a refusal is the same however many times it runs", b.count())
	}
}

func TestAWaitEndsWhenTheCallerStops(t *testing.T) {
	b := &busy{limit: 1, after: 10 * time.Second}
	m := backoff.Model(b)

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		_, err := m.Ask(ctx, &model.Request{}, new(struct{}))
		done <- err
	}()
	// The first call has to reach the model before the wait can start.
	for b.count() == 0 {
		time.Sleep(time.Millisecond)
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("Ask() = %v, want the error of the context", err)
		}
	case <-time.After(2 * time.Second):
		t.Error("the call held on after the caller stopped")
	}
}

func TestANilModelStaysNil(t *testing.T) {
	if m := backoff.Model(nil); m != nil {
		t.Errorf("Model(nil) = %v, want nil", m)
	}
	if e := backoff.Embedder(nil); e != nil {
		t.Errorf("Embedder(nil) = %v, want nil", e)
	}
}
