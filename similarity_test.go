package mnemonic

import (
	"testing"
)

func TestTheSimilarityThresholdDefaultsAndValidates(t *testing.T) {
	e, err := New(&fakeStore{}, WithoutWork())
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	defer e.Close(false)
	if e.similar != DefaultMinSimilarity {
		t.Errorf("similarity = %v, want the default %v", e.similar, DefaultMinSimilarity)
	}

	// A threshold of zero is one an application can choose.
	zero, err := New(&fakeStore{}, WithoutWork(), WithMinSimilarity(0))
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	defer zero.Close(false)
	if zero.similar != 0 {
		t.Errorf("similarity = %v, want the zero an application asked for", zero.similar)
	}

	for _, bad := range []float64{-1.5, 1.5} {
		if _, err := New(&fakeStore{}, WithoutWork(), WithMinSimilarity(bad)); err == nil {
			t.Errorf("a similarity of %v was taken, want an error", bad)
		}
	}
}
