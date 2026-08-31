package mnemonic

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/partite-ai/mnemonic/provider"
	"github.com/partite-ai/mnemonic/provider/embedding"
)

// a recorder is an embedder that keeps every batch it was given. A batch waits
// on release, when there is one, so that a test can hold a request in flight.
type recorder struct {
	release chan struct{}
	delay   time.Duration
	refuse  string
	err     error

	mu      sync.Mutex
	batches [][]string
}

func (r *recorder) Format() embedding.Format {
	return embedding.Format{Model: "fake", Dimensions: 1}
}

func (r *recorder) Embed(_ context.Context, texts []string) (embedding.Result, error) {
	r.mu.Lock()
	r.batches = append(r.batches, slices.Clone(texts))
	r.mu.Unlock()

	if r.delay > 0 {
		time.Sleep(r.delay)
	}
	if r.release != nil {
		<-r.release
	}
	if r.err != nil {
		return embedding.Result{}, r.err
	}
	if r.refuse != "" && slices.Contains(texts, r.refuse) {
		return embedding.Result{}, &provider.Refusal{Reason: "input is too long"}
	}
	vectors := make([][]float32, len(texts))
	for i := range texts {
		vectors[i] = []float32{float32(i)}
	}
	return embedding.Result{
		Format:  embedding.Format{Model: "fake", Dimensions: 1},
		Vectors: vectors,
	}, nil
}

func (r *recorder) sent() [][]string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.batches)
}

func TestACallOnItsOwnWaitsForNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		const answers = 800 * time.Millisecond
		em := &recorder{delay: answers}
		b := newEmbedBatch(ctx, em, 32, 2)

		// Inside a bubble the clock moves only while every goroutine waits, so
		// a batch that held a call back for company shows up here as time that
		// passed. The second call runs after the batcher has timed a request,
		// which is what it would hold a call back by.
		for _, text := range []string{"first", "second"} {
			start := time.Now()
			if _, _, err := b.embed(ctx, text); err != nil {
				t.Fatalf("embed(%q) = %v", text, err)
			}
			if waited := time.Since(start); waited != answers {
				t.Errorf("%q took %v, want the %v of the embedder and no more", text, waited, answers)
			}
		}
		if got := em.sent(); len(got) != 2 {
			t.Errorf("sent %v, want each call on its own", got)
		}
	})
}

func TestABatchGathersTheCallsBehindItWhileARequestIsInFlight(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		em := &recorder{delay: 800 * time.Millisecond}
		b := newEmbedBatch(ctx, em, 32, 2)

		var running sync.WaitGroup
		call := func(text string) {
			running.Add(1)
			go func() {
				defer running.Done()
				if _, _, err := b.embed(ctx, text); err != nil {
					t.Errorf("embed(%q) = %v", text, err)
				}
			}()
		}

		// The first call times the embedder, so a batch now stays open for an
		// eighth of 800ms.
		if _, _, err := b.embed(ctx, "first"); err != nil {
			t.Fatalf("embed() = %v", err)
		}

		call("second") // Nothing is in flight, so this leaves at once.
		synctest.Wait()
		call("third") // This one takes a request and stays open for 100ms.
		synctest.Wait()
		time.Sleep(50 * time.Millisecond)
		call("fourth") // It arrives inside those 100ms, so it joins.
		running.Wait()

		got := em.sent()
		if len(got) != 3 {
			t.Fatalf("sent %v, want the last two calls together", got)
		}
		if !slices.Equal(got[2], []string{"third", "fourth"}) {
			t.Errorf("the last request carried %v, want the two calls that went in it", got[2])
		}
	})
}

func TestCallsThatArriveDuringARequestGoOutTogether(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		em := &recorder{release: make(chan struct{})}
		b := newEmbedBatch(ctx, em, 32, 1)

		var running sync.WaitGroup
		call := func(text string) {
			running.Add(1)
			go func() {
				defer running.Done()
				if _, _, err := b.embed(ctx, text); err != nil {
					t.Errorf("embed(%q) = %v", text, err)
				}
			}()
		}

		call("first")
		synctest.Wait() // The first text is now in the hands of the embedder.
		call("second")
		call("third")
		call("fourth")
		synctest.Wait() // The other three wait for a request to be free.

		close(em.release)
		running.Wait()

		got := em.sent()
		if len(got) != 2 {
			t.Fatalf("made %d requests for four texts, want 2", len(got))
		}
		if !slices.Equal(got[0], []string{"first"}) {
			t.Errorf("the first request carried %v, want it to leave without waiting", got[0])
		}
		rest := slices.Sorted(slices.Values(got[1]))
		if !slices.Equal(rest, []string{"fourth", "second", "third"}) {
			t.Errorf("the second request carried %v, want the three that waited for it", rest)
		}
	})
}

func TestABatchStaysUnderTheSize(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		em := &recorder{release: make(chan struct{})}
		b := newEmbedBatch(ctx, em, 2, 1)

		var running sync.WaitGroup
		for _, text := range []string{"a", "b", "c", "d", "e", "f", "g"} {
			running.Add(1)
			go func() {
				defer running.Done()
				if _, _, err := b.embed(ctx, text); err != nil {
					t.Errorf("embed(%q) = %v", text, err)
				}
			}()
			synctest.Wait()
		}
		close(em.release)
		running.Wait()

		texts := 0
		for _, batch := range em.sent() {
			if len(batch) > 2 {
				t.Errorf("a request carried %d texts, want no more than the size of 2", len(batch))
			}
			texts += len(batch)
		}
		if texts != 7 {
			t.Errorf("sent %d texts, want all 7", texts)
		}
	})
}

// A batch that waited for a request to free up stays open no longer once it
// has one, when the request it waited for was the only one in flight: the
// wait already gathered the calls that arrived during it.
func TestABatchThatWaitedForARequestIsNotHeldAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		const answers = 800 * time.Millisecond
		em := &recorder{delay: answers}
		b := newEmbedBatch(ctx, em, 32, 1)

		// The first call times the embedder.
		if _, _, err := b.embed(ctx, "first"); err != nil {
			t.Fatalf("embed() = %v", err)
		}

		// The second call holds the one request, and the third waits for it.
		second := make(chan struct{})
		go func() {
			defer close(second)
			if _, _, err := b.embed(ctx, "second"); err != nil {
				t.Errorf("embed(second) = %v", err)
			}
		}()
		synctest.Wait()
		start := time.Now()
		if _, _, err := b.embed(ctx, "third"); err != nil {
			t.Fatalf("embed(third) = %v", err)
		}
		<-second
		if waited := time.Since(start); waited != 2*answers {
			t.Errorf("the third call took %v, want the %v of the request it waited for and of its own",
				waited, 2*answers)
		}
	})
}

// The time the linger reads is one request that answered: not the requests of
// a batch that was split, and not a request that failed.
func TestTheLingerReadsOneRequestThatAnswered(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const answers = 100 * time.Millisecond
		em := &recorder{delay: answers, refuse: "bad"}
		b := &embedBatch{embedder: em, size: 8}

		b.send(t.Context(), []*embedCall{
			waitingCall("one"), waitingCall("bad"), waitingCall("three"), waitingCall("four"),
		})
		if requests := len(em.sent()); requests < 2 {
			t.Fatalf("made %d requests, want the refused batch split", requests)
		}
		if got := time.Duration(b.rtt.Load()); got != answers {
			t.Errorf("the linger reads %v after a split, want the %v of one request", got, answers)
		}

		em.delay, em.err = time.Second, errors.New("connection reset")
		b.send(t.Context(), []*embedCall{waitingCall("five")})
		if got := time.Duration(b.rtt.Load()); got != answers {
			t.Errorf("the linger reads %v after a request failed, want the %v it held", got, answers)
		}
	})
}

// waiting returns a call for a text, as the batcher makes one.
func waitingCall(text string) *embedCall {
	return &embedCall{text: text, ready: make(chan struct{})}
}

func TestARefusalSplitsTheBatchDownToTheTextRefused(t *testing.T) {
	em := &recorder{refuse: "bad"}
	b := &embedBatch{embedder: em, size: 8}
	calls := []*embedCall{waitingCall("one"), waitingCall("bad"), waitingCall("three"), waitingCall("four")}

	b.send(t.Context(), calls)

	for _, c := range calls {
		select {
		case <-c.ready:
		default:
			t.Fatalf("send() left %q without an answer", c.text)
		}
	}
	if !provider.Refused(calls[1].err) {
		t.Errorf("the refused text got %v, want the refusal", calls[1].err)
	}
	for _, c := range []*embedCall{calls[0], calls[2], calls[3]} {
		if c.err != nil {
			t.Errorf("%q got %v, want the refusal of another text to leave it alone", c.text, c.err)
		}
		if len(c.vector) != 1 || c.format.Model != "fake" {
			t.Errorf("%q got format %v and vector %v, want the answer of the model", c.text, c.format, c.vector)
		}
	}
}

func TestAFaultThatMayPassKeepsTheBatchWhole(t *testing.T) {
	em := &recorder{err: errors.New("connection reset")}
	b := &embedBatch{embedder: em, size: 8}
	calls := []*embedCall{waitingCall("one"), waitingCall("two")}

	b.send(t.Context(), calls)

	if got := em.sent(); len(got) != 1 {
		t.Errorf("made %d requests, want the batch tried once and left whole", len(got))
	}
	for _, c := range calls {
		if c.err == nil {
			t.Errorf("%q got no error, want the fault of the request", c.text)
		}
		if provider.Refused(c.err) {
			t.Errorf("%q got a refusal, want a fault that may pass", c.text)
		}
	}
}

func TestTheBatcherKeepsMoreThanOneRequestInFlight(t *testing.T) {
	for _, c := range []struct{ workers, size, want int }{
		{workers: 4, size: 32, want: 2},
		{workers: 16, size: 32, want: 2},
		{workers: 64, size: 32, want: 2},
		{workers: 256, size: 32, want: 8},
		{workers: 64, size: 1, want: 64},
		{workers: 1, size: 100, want: 1},
	} {
		if got := requests(c.workers, c.size); got != c.want {
			t.Errorf("requests(%d, %d) = %d, want %d", c.workers, c.size, got, c.want)
		}
	}
}
