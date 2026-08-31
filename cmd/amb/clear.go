package main

import (
	"context"
	"fmt"
)

// A clearResult is what one clear removed and returned.
type clearResult struct {
	// Observations is how many observations the clear removed, and Facts is how
	// many facts went back to the pending set.
	Observations int `json:"observations"`
	Facts        int `json:"facts"`
}

// clear removes every observation of a partition and returns its facts to the
// pending set.
//
// It is how one set of facts is consolidated more than one time. A run copies a
// store that holds facts and observations, clears the copy, and consolidates it
// again under a different prompt or different code. Both stores then hold the
// same facts, so what the two passes wrote can be compared.
//
// The facts are unchanged. A clear removes the mark that says consolidation
// read a fact, and the mark that says a model refused it, so the next pass
// reads every fact the store holds. A fact that a merge folded into another one
// goes back with the rest, because consolidation reads merged facts.
//
// Extraction is not run again, so a clear costs nothing but the write.
func (s *server) clear(ctx context.Context, unit string) (*clearResult, error) {
	e, err := s.ready()
	if err != nil {
		return nil, err
	}
	p := partitionOf(unit)

	got, err := e.Reconsolidate(ctx, p)
	if err != nil {
		return nil, fmt.Errorf("clear the observations of %s: %w", unit, err)
	}

	s.logf("cleared %s: %d observations removed, %d facts pending again",
		unit, got.Observations, got.Facts)
	return &clearResult{Observations: got.Observations, Facts: got.Facts}, nil
}
