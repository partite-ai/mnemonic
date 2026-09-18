// Package scope works out what the scopes of a partition select.
//
// A sliced scope declares one tag key. A document falls in that scope when it
// carries a tag with the key, and it is processed one time for each value of
// the key. An unsliced scope declares a match prefix and one fixed tag. A
// document falls in that scope when one of its tags starts with the prefix, and
// it is processed one time.
package scope

import (
	"cmp"
	"slices"

	"github.com/partite-ai/mnemonic/store"
)

// A Set holds the scopes of one partition.
//
// A Set keeps no state between calls. Build one from what the store returned,
// use it, and let it go.
type Set struct {
	scopes []store.Scope
	byID   map[store.ScopeID]store.Scope
}

// New returns a Set over the scopes given.
func New(scopes []store.Scope) *Set {
	s := &Set{scopes: scopes, byID: make(map[store.ScopeID]store.Scope, len(scopes))}
	for _, sc := range scopes {
		s.byID[sc.ID] = sc
	}
	return s
}

// Scope returns the scope of an identity, and reports whether the Set holds
// it. A scope that was removed while work waited is absent.
func (s *Set) Scope(id store.ScopeID) (store.Scope, bool) {
	sc, ok := s.byID[id]
	return sc, ok
}

// ExtractionPasses returns the passes that the tags select for the scopes whose
// extraction is enabled. It is what an ingest and a backfill queue work for.
func (s *Set) ExtractionPasses(tags []store.Tag) []store.ScopePass {
	return s.passes(tags, func(sc store.Scope) bool { return sc.ExtractionEnabled })
}

// ConsolidationPasses returns the passes that the tags select for the scopes
// whose consolidation is enabled. It is what a written fact takes a row for: a
// written fact reaches no extraction, and consolidation is the layer that reads
// it.
func (s *Set) ConsolidationPasses(tags []store.Tag) []store.ScopePass {
	return s.passes(tags, func(sc store.Scope) bool { return sc.ConsolidationEnabled })
}

// passes returns the passes that the tags select among the scopes that take
// takes, ordered by scope and then by value.
//
// A sliced scope contributes one pass for each distinct value its key holds in
// the tags, so a document tagged team:engineering and team:ui gets two passes
// under the Team scope. A key that declares no scope contributes none.
//
// An unsliced scope contributes one pass, of its own value, for a document that
// its match prefix selects. A prefix that is empty selects every document.
func (s *Set) passes(tags []store.Tag, takes func(store.Scope) bool) []store.ScopePass {
	var out []store.ScopePass
	for _, sc := range s.scopes {
		if !takes(sc) {
			continue
		}
		if sc.Kind == store.ScopeUnsliced {
			if sc.Selects(tags) {
				out = append(out, store.ScopePass{Scope: sc.ID, Value: sc.Value})
			}
			continue
		}
		seen := make(map[string]bool)
		for _, t := range tags {
			if t.Key != sc.Key || seen[t.Value] {
				continue
			}
			seen[t.Value] = true
			out = append(out, store.ScopePass{Scope: sc.ID, Value: t.Value})
		}
	}
	slices.SortFunc(out, func(a, b store.ScopePass) int {
		return cmp.Or(cmp.Compare(a.Scope, b.Scope), cmp.Compare(a.Value, b.Value))
	})
	return out
}

// Tags returns the tags that a record produced by one pass takes from the tags
// of its source. The tag of the pass itself is always added.
//
// A sliced scope drops what its slice leaves out: the record keeps every tag of
// its source, minus the tags that hold the key of that scope with another
// value. A fact from the team:engineering pass therefore drops team:ui and
// keeps user:bob, so a recall on user:bob still finds it.
//
// An unsliced scope drops nothing. It divides its content by no key, so every
// tag of the source holds for the record whatever key it carries.
//
// It returns nil for a pass whose scope the Set does not hold.
func (s *Set) Tags(source []store.Tag, p store.ScopePass) []store.Tag {
	sc, ok := s.byID[p.Scope]
	if !ok {
		return nil
	}
	sliced := sc.Kind == store.ScopeSliced
	own := store.Tag{Key: sc.Key, Value: p.Value}
	out := make([]store.Tag, 0, len(source)+1)
	seen := make(map[store.Tag]bool, len(source)+1)
	for _, t := range source {
		if seen[t] || (sliced && t.Key == sc.Key && t.Value != p.Value) {
			continue
		}
		seen[t] = true
		out = append(out, t)
	}
	if !seen[own] {
		out = append(out, own)
	}
	return out
}
