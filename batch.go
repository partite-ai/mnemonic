package mnemonic

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/partite-ai/mnemonic/provider"
	"github.com/partite-ai/mnemonic/provider/embedding"
)

// DefaultEmbedBatch is the largest number of texts that an engine sends to an
// embedder in one request when the application names no other number.
const DefaultEmbedBatch = 32

// lingerFraction divides the time the last request took to give the time a
// batch stays open. A batch therefore waits for a small fraction of what the
// calls in it are about to spend waiting on the provider.
const lingerFraction = 8

// An embedBatch puts the texts of several pieces of work into one request.
//
// It holds the work that ingest left behind. A query does not come through
// here: nothing waits on a piece of work, so a wait of a few milliseconds for
// a larger request is free, and that is not true of a recall.
//
// One goroutine builds the batches and hands each one to a request. How long
// a batch waits depends on what else is running, so that batching costs little
// where it gains little:
//
//   - With a request free, the batch is sent at once. A call that arrives on
//     its own waits for nothing, and neither does a call to a provider fast
//     enough that no request of it is ever in flight.
//   - With no request free, the batch stays open until one frees up. Those
//     calls have to wait for that request in any case.
//   - With a request free while another is in flight, the batch stays open for
//     a fraction of the time that request is taking. Calls arrive in bursts,
//     because the pieces of work a batch answers all reach their next text at
//     about the same moment, and this wait is what collects a burst.
type embedBatch struct {
	embedder embedding.Embedder
	size     int

	// calls carries a text to the goroutine that builds the batches. It has no
	// buffer, so a call blocks here until that goroutine takes it.
	calls chan *embedCall

	// slots holds one token for each request that may be in flight.
	slots chan struct{}

	// flight counts the requests in flight, and rtt holds how long the last
	// request that answered took. A request that failed sets nothing, and
	// neither does a batch as a whole: a batch that is split sends several
	// requests, and each of those is timed on its own.
	flight atomic.Int64
	rtt    atomic.Int64

	// stopped closes when the engine that opened this batcher closes.
	stopped <-chan struct{}
}

// An embedCall is one text waiting for its vector.
type embedCall struct {
	text string

	// ready closes once the fields below hold the answer.
	ready  chan struct{}
	format embedding.Format
	vector []float32
	err    error
}

func (c *embedCall) finish(f embedding.Format, v []float32, err error) {
	c.format, c.vector, c.err = f, v, err
	close(c.ready)
}

// newEmbedBatch starts a batcher that keeps up to requests calls in flight,
// and that runs until ctx ends.
func newEmbedBatch(ctx context.Context, em embedding.Embedder, size, requests int) *embedBatch {
	b := &embedBatch{
		embedder: em,
		size:     size,
		calls:    make(chan *embedCall),
		slots:    make(chan struct{}, requests),
		stopped:  ctx.Done(),
	}
	go b.gather(ctx)
	return b
}

// requests is how many calls a batcher keeps in flight. Two at least, so that
// the work behind one batch can write to the store while another batch waits
// on the provider, and more when the workers of an engine do not fit in one
// batch.
func requests(workers, size int) int {
	return min(workers, max(2, (workers+size-1)/size))
}

// embed returns the vector of one text, and the format that produced it.
func (b *embedBatch) embed(ctx context.Context, text string) (embedding.Format, []float32, error) {
	c := &embedCall{text: text, ready: make(chan struct{})}
	select {
	case <-ctx.Done():
		return embedding.Format{}, nil, ctx.Err()
	case <-b.stopped:
		return embedding.Format{}, nil, errors.New("mnemonic: the engine is closed")
	case b.calls <- c:
	}
	select {
	case <-ctx.Done():
		return embedding.Format{}, nil, ctx.Err()
	case <-c.ready:
		return c.format, c.vector, c.err
	}
}

// gather builds one batch at a time and hands each to a request.
func (b *embedBatch) gather(ctx context.Context) {
	for {
		var batch []*embedCall
		select {
		case <-ctx.Done():
			return
		case c := <-b.calls:
			batch = append(batch, c)
		}

		// The batch stays open while it waits for a request to free up. That
		// wait costs the calls in it nothing, because they are waiting for the
		// same request.
		batch, ok := b.waitForRequest(ctx, batch)
		if !ok {
			finishAll(batch, ctx.Err())
			return
		}

		// With a request in hand the batch stays open a moment longer, for
		// the calls that are on their way to it, while another request is in
		// flight. The hold is read after the wait: a request that finished
		// during the wait is no longer in flight, and the batch already holds
		// every call that arrived during it.
		if hold := b.linger(); hold > 0 {
			batch = b.holdOpen(ctx, batch, hold)
		}
		b.flight.Add(1)
		go func() {
			defer func() {
				b.flight.Add(-1)
				<-b.slots
			}()
			b.send(ctx, batch)
		}()
	}
}

// linger is how long a batch stays open once it holds a request. It is zero
// while nothing is in flight, so an idle batcher sends at once, and zero until
// one request has been timed.
func (b *embedBatch) linger() time.Duration {
	if b.flight.Load() == 0 {
		return 0
	}
	return time.Duration(b.rtt.Load()) / lingerFraction
}

// waitForRequest takes a slot for a request and adds the calls that arrive
// while it waits. It reports false when the batcher stopped first.
func (b *embedBatch) waitForRequest(ctx context.Context, batch []*embedCall) ([]*embedCall, bool) {
	for {
		if len(batch) >= b.size {
			select {
			case <-ctx.Done():
				return batch, false
			case b.slots <- struct{}{}:
				return batch, true
			}
		}
		select {
		case <-ctx.Done():
			return batch, false
		case b.slots <- struct{}{}:
			return batch, true
		case c := <-b.calls:
			batch = append(batch, c)
		}
	}
}

// holdOpen keeps a batch open for a time, so that later calls join it.
func (b *embedBatch) holdOpen(ctx context.Context, batch []*embedCall, hold time.Duration) []*embedCall {
	timer := time.NewTimer(hold)
	defer timer.Stop()
	for len(batch) < b.size {
		select {
		case c := <-b.calls:
			batch = append(batch, c)
		case <-timer.C:
			return batch
		case <-ctx.Done():
			return batch
		}
	}
	return batch
}

// send makes one request and answers every call in it. A batch the provider
// refuses is split in half and retried, so that only the text which caused the
// refusal is marked as refused.
func (b *embedBatch) send(ctx context.Context, batch []*embedCall) {
	texts := make([]string, len(batch))
	for i, c := range batch {
		texts[i] = c.text
	}

	started := time.Now()
	res, err := b.embedder.Embed(ctx, texts)
	switch {
	case err == nil:
		// One request that answered is what the linger reads.
		b.rtt.Store(int64(time.Since(started)))
	case len(batch) > 1 && provider.Refused(err):
		half := len(batch) / 2
		b.send(ctx, batch[:half])
		b.send(ctx, batch[half:])
		return
	}
	if err != nil {
		finishAll(batch, err)
		return
	}
	for i, c := range batch {
		c.finish(res.Format, res.Vectors[i], nil)
	}
}

// finishAll fails every call in a batch with the same error.
func finishAll(batch []*embedCall, err error) {
	for _, c := range batch {
		c.finish(embedding.Format{}, nil, err)
	}
}
