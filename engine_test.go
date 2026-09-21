package mnemonic

import (
	"testing"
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
