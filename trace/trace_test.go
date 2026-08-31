package trace

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestAnUntracedContextCostsNothing(t *testing.T) {
	ctx := context.Background()
	if On(ctx) {
		t.Error("a plain context reports that it collects a trace")
	}
	// Every call is a no-op, and none of them panics or changes the context.
	inner, done := Start(ctx, "a span")
	if inner != ctx {
		t.Error("an untraced context was replaced")
	}
	Add(inner, "a number", 1)
	Addf(inner, "a costly number", func() any { t.Error("the value was worked out"); return nil })
	done()
}

func TestATraceHoldsTheSpansUnderIt(t *testing.T) {
	ctx, tr := Named(context.Background(), "recall")

	one, done := Start(ctx, "search the words")
	Add(one, "found", 12)
	done()

	two, done := Start(ctx, "search the meaning")
	Add(two, "found", 30)
	under, deeper := Start(two, "embed the query")
	Add(under, "dimensions", 1536)
	deeper()
	done()

	root := tr.Root()
	if root.Name() != "recall" {
		t.Errorf("the root is %q, want recall", root.Name())
	}
	spans := root.Spans()
	if len(spans) != 2 {
		t.Fatalf("the root holds %d spans, want 2", len(spans))
	}
	if spans[0].Name() != "search the words" || spans[1].Name() != "search the meaning" {
		t.Errorf("the spans are %q and %q, want them in the order they opened",
			spans[0].Name(), spans[1].Name())
	}
	if stats := spans[0].Stats(); len(stats) != 1 || stats[0].Key != "found" || stats[0].Value != 12 {
		t.Errorf("the first span recorded %v, want found=12", stats)
	}
	if inner := spans[1].Spans(); len(inner) != 1 || inner[0].Name() != "embed the query" {
		t.Errorf("the second span holds %v, want the span opened under it", inner)
	}
}

func TestASpanRecordsHowLongItTook(t *testing.T) {
	ctx, tr := With(context.Background())
	_, done := Start(ctx, "slow")
	time.Sleep(2 * time.Millisecond)
	done()
	if got := tr.Root().Spans()[0].Took(); got < time.Millisecond {
		t.Errorf("the span took %v, want at least a millisecond", got)
	}
}

func TestSpansOpenedAtOnceAreAllKept(t *testing.T) {
	ctx, tr := With(context.Background())
	var wg sync.WaitGroup
	for i := range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			inner, done := Start(ctx, "arm")
			Add(inner, "which", i)
			done()
		}()
	}
	wg.Wait()
	if got := len(tr.Root().Spans()); got != 50 {
		t.Errorf("the root holds %d spans, want all 50", got)
	}
}

func TestATraceReadsAsATree(t *testing.T) {
	ctx, tr := Named(context.Background(), "recall")
	one, done := Start(ctx, "measure")
	Add(one, "records", 283)
	done()
	two, done := Start(ctx, "search the meaning")
	_, deeper := Start(two, "embed the query")
	deeper()
	done()

	got := tr.String()
	for _, want := range []string{"recall", "├─ measure", "records=283", "└─ search the meaning", "embed the query"} {
		if !strings.Contains(got, want) {
			t.Errorf("the tree holds no %q:\n%s", want, got)
		}
	}
}

func TestAddfRunsOnlyForATrace(t *testing.T) {
	ctx, tr := With(context.Background())
	ran := false
	Addf(ctx, "counted", func() any { ran = true; return 7 })
	if !ran {
		t.Error("a traced context did not work out the value")
	}
	if stats := tr.Root().Stats(); len(stats) != 1 || stats[0].Value != 7 {
		t.Errorf("the root recorded %v, want counted=7", stats)
	}
}

// The function of Addf runs with the span unlocked, so it can record on the
// same context, and a reader of the trace does not wait for it.
func TestAddfCanRecordFromItsFunction(t *testing.T) {
	ctx, tr := With(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		Addf(ctx, "outer", func() any {
			Add(ctx, "inner", 1)
			_ = tr.String()
			return 2
		})
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Addf did not return, want the function free to use the span")
	}
	stats := tr.Root().Stats()
	if len(stats) != 2 || stats[0].Key != "inner" || stats[1].Key != "outer" {
		t.Errorf("the root recorded %v, want inner and then outer", stats)
	}
}
