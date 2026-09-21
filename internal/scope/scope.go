// Package scope works out what a partition's scopes select.
//
// A scope selects by one tag key and tags what it produces with another. A
// document falls in a scope when it has a tag with the key of that scope's
// match; an unsliced scope with no match takes every document. A sliced scope
// processes the document once for each value of that key, an unsliced scope
// once, under its own fixed value.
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

// Scope returns the scope for an ID, and reports whether the Set holds
// it. A scope that was removed while work waited is absent.
func (s *Set) Scope(id store.ScopeID) (store.Scope, bool) {
	sc, ok := s.byID[id]
	return sc, ok
}

// ExtractionPasses returns the passes that the tags select. It is what a
// planning run and a backfill queue work for.
//
// The Set holds the scopes the application supplied for that layer, so a scope
// with extraction turned off is not in it.
func (s *Set) ExtractionPasses(tags []store.Tag) []store.ScopePass {
	return s.passes(tags, func(store.Scope) bool { return true })
}

// ConsolidationPasses returns the passes that the tags select. A fact written
// by an agent skips extraction, so this is what gives it a row: consolidation
// is the layer that reads it.
//
// The Set holds the scopes for that layer, as with ExtractionPasses.
func (s *Set) ConsolidationPasses(tags []store.Tag) []store.ScopePass {
	return s.passes(tags, func(store.Scope) bool { return true })
}

// passes returns the passes that the tags select among the scopes that take
// takes, ordered by scope and then by value.
//
// A sliced scope gives one pass for each distinct value of its match key, so a
// document tagged team:engineering and team:ui gets two passes under a scope
// that matches team. A document with no tag under that key gets no pass.
//
// An unsliced scope gives one pass, with its own value, for a document its
// match selects. With no match it selects every document.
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
			if t.Key != sc.Match || seen[t.Value] {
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
// of its source.
//
// The record keeps every tag of its source except those with the key of its
// scope, which the pass's tag replaces. A fact from the engineering pass
// of a scope keyed team is tagged team:engineering whatever the document had
// under team, and keeps user:bob, so a recall on user:bob still finds it.
//
// Both kinds work the same way.
//
// It returns nil for a pass whose scope the Set does not hold.
func (s *Set) Tags(source []store.Tag, p store.ScopePass) []store.Tag {
	sc, ok := s.byID[p.Scope]
	if !ok {
		return nil
	}
	own := store.Tag{Key: sc.Key, Value: p.Value}
	out := make([]store.Tag, 0, len(source)+1)
	seen := make(map[store.Tag]bool, len(source)+1)
	for _, t := range source {
		if seen[t] || t.Key == sc.Key {
			continue
		}
		seen[t] = true
		out = append(out, t)
	}
	out = append(out, own)
	return out
}
