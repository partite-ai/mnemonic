// Package trace records what a call did, as a tree of spans.
//
// It is off unless a caller asks for it. [With] returns a context that collects
// a trace, and the code under that context writes to it. Under any other
// context, every call in this package reads one value from the context and
// returns.
//
// Nothing here names a part of mnemonic. Code opens a span with whatever name
// suits it and records whatever numbers it holds, so a new part is traced by
// opening a span in it, and a reader of a trace needs no change to see it.
//
//	ctx, tr := trace.With(ctx)
//	got, err := engine.Recall(ctx, partition, query)
//	fmt.Println(tr)
package trace

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// A Trace is the account of one call.
type Trace struct {
	root *Span
}

// Root returns the span that every other span of the trace is under.
func (t *Trace) Root() *Span {
	if t == nil {
		return nil
	}
	return t.root
}

// String returns the trace as a tree, one span to a line, with the time each
// span took and the numbers it recorded.
func (t *Trace) String() string {
	if t == nil || t.root == nil {
		return ""
	}
	var b strings.Builder
	t.root.write(&b, "", true, true)
	return b.String()
}

// A Span is one part of a call: what it was, how long it took, the numbers it
// recorded, and the spans opened under it.
//
// Every method is safe to call from several goroutines, because the parts of
// one call often run at the same time.
type Span struct {
	name    string
	started time.Time

	mu    sync.Mutex
	took  time.Duration
	done  bool
	stats []Stat
	spans []*Span
}

// A Stat is one number, or one other value, that a span recorded.
type Stat struct {
	Key   string
	Value any
}

// Name returns what the span is.
func (s *Span) Name() string { return s.name }

// Started returns when the span opened.
func (s *Span) Started() time.Time { return s.started }

// Took returns how long the span lasted, and how long it has lasted so far for
// a span that is still open.
func (s *Span) Took() time.Duration {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.done {
		return time.Since(s.started)
	}
	return s.took
}

// Stats returns the numbers the span recorded, in the order they were recorded.
func (s *Span) Stats() []Stat {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Stat(nil), s.stats...)
}

// Spans returns the spans opened under this one, in the order they opened.
func (s *Span) Spans() []*Span {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := append([]*Span(nil), s.spans...)
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].started.Before(out[j].started)
	})
	return out
}

// key is what a context holds the open span under.
type key struct{}

// With returns a context that collects a trace, and the trace it collects into.
//
// The trace is filled as the work runs, so a caller that reads it before the
// work returns sees what has been done so far.
func With(ctx context.Context) (context.Context, *Trace) {
	root := &Span{name: "trace", started: time.Now()}
	return context.WithValue(ctx, key{}, root), &Trace{root: root}
}

// Named is [With] with a name for the root span.
func Named(ctx context.Context, name string) (context.Context, *Trace) {
	ctx, t := With(ctx)
	t.root.name = name
	return ctx, t
}

// Start opens a span under the span of the context, and returns a context for
// the work inside it and a function that closes it.
//
// It does nothing under a context that collects no trace, so code calls it
// without asking whether anybody is listening.
//
//	ctx, done := trace.Start(ctx, "search the words")
//	defer done()
func Start(ctx context.Context, name string) (context.Context, func()) {
	parent, ok := ctx.Value(key{}).(*Span)
	if !ok || parent == nil {
		return ctx, func() {}
	}
	child := &Span{name: name, started: time.Now()}
	parent.mu.Lock()
	parent.spans = append(parent.spans, child)
	parent.mu.Unlock()

	return context.WithValue(ctx, key{}, child), func() {
		child.mu.Lock()
		if !child.done {
			child.took, child.done = time.Since(child.started), true
		}
		child.mu.Unlock()
	}
}

// Add records a number, or another value, on the span of the context. It does
// nothing under a context that collects no trace.
func Add(ctx context.Context, key string, value any) {
	if s := spanOf(ctx); s != nil {
		s.mu.Lock()
		s.stats = append(s.stats, Stat{Key: key, Value: value})
		s.mu.Unlock()
	}
}

// Addf records a value that costs something to work out. The function runs only
// under a context that collects a trace, so a caller pays nothing to record a
// number that nobody reads.
//
// The function runs before the span is locked, so it can record on the same
// context and it holds up no other reader of the trace.
func Addf(ctx context.Context, key string, value func() any) {
	if spanOf(ctx) != nil {
		Add(ctx, key, value())
	}
}

// On reports whether the context collects a trace. Code reads it to skip work
// that only a trace would use.
func On(ctx context.Context) bool { return spanOf(ctx) != nil }

// spanOf returns the open span of a context, and nil when it collects no trace.
func spanOf(ctx context.Context) *Span {
	s, _ := ctx.Value(key{}).(*Span)
	return s
}

// write puts one span and everything under it into a builder.
func (s *Span) write(b *strings.Builder, prefix string, last, root bool) {
	if !root {
		b.WriteString(prefix)
		if last {
			b.WriteString("└─ ")
		} else {
			b.WriteString("├─ ")
		}
	}
	b.WriteString(s.name)
	b.WriteString("  ")
	b.WriteString(took(s.Took()))
	for _, st := range s.Stats() {
		fmt.Fprintf(b, "  %s=%v", st.Key, st.Value)
	}
	b.WriteString("\n")

	under := s.Spans()
	for i, child := range under {
		next := prefix
		if !root {
			if last {
				next += "   "
			} else {
				next += "│  "
			}
		}
		child.write(b, next, i == len(under)-1, false)
	}
}

// took writes a duration at a width that suits how long it is.
func took(d time.Duration) string {
	switch {
	case d >= time.Second:
		return fmt.Sprintf("%.2fs", d.Seconds())
	case d >= time.Millisecond:
		return fmt.Sprintf("%.1fms", float64(d)/float64(time.Millisecond))
	default:
		return fmt.Sprintf("%dµs", d.Microseconds())
	}
}
