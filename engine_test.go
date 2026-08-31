package mnemonic

import (
	"testing"
	"time"
)

// A store that is nil fails New before the engine starts any work, whether the
// nil is the interface itself or a nil pointer of a store type held in it.
func TestNewFailsOnANilStore(t *testing.T) {
	var typed *fakeStore
	if e, err := New(nil); err == nil {
		e.Close(false)
		t.Error("New(nil) returned an engine, want an error")
	}
	if e, err := New(typed); err == nil {
		e.Close(false)
		t.Error("New() of a nil *fakeStore returned an engine, want an error")
	}
}

// Each schedule is set one time. WithoutSweeps sets both, so it fails with
// either of the options that set one, in either order.
func TestASweepCanBeSetOnlyOnce(t *testing.T) {
	s := &fakeStore{tx: &fakeTx{}}
	minute := Schedule{Every: time.Minute}
	cases := []struct {
		name string
		opts []Option
	}{
		{"off, then extraction", []Option{WithoutSweeps(), WithExtractionSweep(minute)}},
		{"extraction, then off", []Option{WithExtractionSweep(minute), WithoutSweeps()}},
		{"off, then consolidation", []Option{WithoutSweeps(), WithConsolidationSweep(minute)}},
		{"consolidation, then off", []Option{WithConsolidationSweep(minute), WithoutSweeps()}},
		{"off twice", []Option{WithoutSweeps(), WithoutSweeps()}},
		{"extraction twice", []Option{WithExtractionSweep(minute), WithExtractionSweep(minute)}},
		{"consolidation twice", []Option{WithConsolidationSweep(minute), WithConsolidationSweep(minute)}},
	}
	for _, c := range cases {
		if e, err := New(s, append(c.opts, WithoutWork())...); err == nil {
			e.Close(false)
			t.Errorf("%s: New() = nil, want an error", c.name)
		}
	}
	e, err := New(s, WithoutWork(), WithExtractionSweep(minute), WithConsolidationSweep(Schedule{}))
	if err != nil {
		t.Fatalf("New() with one of each sweep = %v", err)
	}
	e.Close(false)
}
