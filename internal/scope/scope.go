// Package scope works out what the scopes of a partition select.
//
// A scope declares one tag key. A document falls in that scope when it carries
// a tag with the key, and it is processed one time for each value of the key.
// The global scope takes every document and reads no key.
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

// Passes returns the extraction passes that the tags select, ordered by scope
// and then by value.
//
// A scope contributes one pass for each distinct value its key holds in the
// tags, so a document tagged team:engineering and team:ui gets two passes under
// the Team scope. A key that declares no scope contributes none. The global
// scope contributes one pass whatever the tags say.
//
// A scope that is not enabled contributes no pass.
func (s *Set) Passes(tags []store.Tag) []store.ScopePass {
	var out []store.ScopePass
	for _, sc := range s.scopes {
		if !sc.Enabled {
			continue
		}
		if sc.IsGlobal() {
			out = append(out, store.ScopePass{Scope: sc.ID, Value: store.ScopeGlobal})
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
// of its source.
//
// The record keeps every tag of its source, minus the tags that hold the key of
// its own scope with another value. A fact from the team:engineering pass
// therefore drops team:ui and keeps user:bob, so a recall on user:bob still
// finds it. The tag of the pass itself is always added, which is how the global
// scope tag gets onto the records of the global scope.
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
		if seen[t] || (t.Key == sc.Key && t.Value != p.Value) {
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
