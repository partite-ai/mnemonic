package scope

import (
	"slices"
	"testing"

	"github.com/partite-ai/mnemonic/store"
)

// The scopes and the tags of the example in partitioning.md.
const (
	user    store.ScopeID = "1"
	project store.ScopeID = "2"
	team    store.ScopeID = "3"
	all     store.ScopeID = "4"
)

// unsliced returns an unsliced scope that selects by one match key. It applies
// scope:all.
func unsliced(match string) store.Scope {
	return store.Scope{
		ID: all, Kind: store.ScopeUnsliced,
		Key: "scope", Value: "all", Match: match}
}

// scopes are three sliced scopes, each selecting and tagging by one key.
func scopes() []store.Scope {
	return []store.Scope{
		{ID: user, Key: "user", Match: "user"},
		{ID: project, Key: "project", Match: "project"},
		{ID: team, Key: "team", Match: "team"},
	}
}

func tags(kv ...string) []store.Tag {
	var out []store.Tag
	for i := 0; i < len(kv); i += 2 {
		out = append(out, store.Tag{Key: kv[i], Value: kv[i+1]})
	}
	return out
}

func example() []store.Tag {
	return tags(
		"user", "bob",
		"project", "localization",
		"team", "engineering",
		"team", "ui",
		"manager", "jim",
		"cost-center", "foo",
	)
}

func TestPassesFanOutOverTheValuesOfAKey(t *testing.T) {
	got := New(scopes()).ExtractionPasses(example())
	want := []store.ScopePass{
		{Scope: user, Value: "bob"},
		{Scope: project, Value: "localization"},
		{Scope: team, Value: "engineering"},
		{Scope: team, Value: "ui"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("Passes() = %v, want %v", got, want)
	}
}

func TestKeysThatDeclareNoScopeCauseNoPass(t *testing.T) {
	for _, p := range New(scopes()).ExtractionPasses(example()) {
		if p.Scope != user && p.Scope != project && p.Scope != team {
			t.Errorf("Passes() returned a pass for scope %s", p.Scope)
		}
	}
}

func TestAnUnslicedScopeWithNoMatchTakesEveryDocument(t *testing.T) {
	every := append(scopes(), unsliced(""))

	// A document that carries no tag of any declared scope still gets the
	// unsliced pass, and only that one.
	got := New(every).ExtractionPasses(tags("manager", "jim"))
	want := []store.ScopePass{{Scope: all, Value: "all"}}
	if !slices.Equal(got, want) {
		t.Errorf("Passes() = %v, want %v", got, want)
	}

	// A document that carries no tag at all gets it as well.
	if got := New(every).ExtractionPasses(nil); !slices.Equal(got, want) {
		t.Errorf("Passes() of a document with no tag = %v, want %v", got, want)
	}

	// It sits beside the passes the tags select.
	if got, want := len(New(every).ExtractionPasses(example())), 5; got != want {
		t.Errorf("Passes() = %d passes, want %d", got, want)
	}
}

func TestNoScopesGiveNoPasses(t *testing.T) {
	if got := New(nil).ExtractionPasses(example()); len(got) != 0 {
		t.Errorf("Passes() = %v, want none", got)
	}
}

func TestARepeatedTagGivesOnePass(t *testing.T) {
	got := New(scopes()).ExtractionPasses(tags("team", "ui", "team", "ui"))
	want := []store.ScopePass{{Scope: team, Value: "ui"}}
	if !slices.Equal(got, want) {
		t.Errorf("Passes() = %v, want %v", got, want)
	}
}

func TestPassesDoNotDependOnTheOrderOfTheInput(t *testing.T) {
	shuffled := []store.Scope{
		{ID: team, Key: "team", Match: "team"},
		{ID: user, Key: "user", Match: "user"},
		{ID: project, Key: "project", Match: "project"},
	}
	reversed := slices.Clone(example())
	slices.Reverse(reversed)

	if a, b := New(scopes()).ExtractionPasses(example()), New(shuffled).ExtractionPasses(reversed); !slices.Equal(a, b) {
		t.Errorf("Passes() = %v and %v, want the same order", a, b)
	}
}

// A pass over a key that the source holds one value of keeps every source tag,
// because the tag the pass writes is the one it replaced.
func TestTagsKeepTheSourceWhenTheKeyHasOneValue(t *testing.T) {
	s := New(scopes())
	for _, p := range []store.ScopePass{
		{Scope: user, Value: "bob"},
		{Scope: project, Value: "localization"},
	} {
		got := s.Tags(example(), p)
		if len(got) != len(example()) {
			t.Errorf("Tags(%v) = %v, want all six source tags", p, got)
		}
		for _, want := range example() {
			if !slices.Contains(got, want) {
				t.Errorf("Tags(%v) = %v, want %v kept", p, got, want)
			}
		}
	}
}

func TestTagsDropTheOtherValuesOfTheirOwnKey(t *testing.T) {
	s := New(scopes())

	got := s.Tags(example(), store.ScopePass{Scope: team, Value: "engineering"})
	if slices.Contains(got, store.Tag{Key: "team", Value: "ui"}) {
		t.Errorf("Tags() = %v, want team:ui dropped", got)
	}
	if !slices.Contains(got, store.Tag{Key: "team", Value: "engineering"}) {
		t.Errorf("Tags() = %v, want team:engineering kept", got)
	}
	// A recall on user:bob still reaches a fact from the Team pass.
	if !slices.Contains(got, store.Tag{Key: "user", Value: "bob"}) {
		t.Errorf("Tags() = %v, want user:bob kept", got)
	}

	other := s.Tags(example(), store.ScopePass{Scope: team, Value: "ui"})
	if slices.Contains(other, store.Tag{Key: "team", Value: "engineering"}) {
		t.Errorf("Tags() = %v, want team:engineering dropped", other)
	}
}

// The key of an unsliced scope is its own, so a source that holds nothing under
// that key keeps every tag it holds beside the scope tag.
func TestAnUnslicedPassCarriesTheScopeTagAndKeepsTheRest(t *testing.T) {
	every := append(scopes(), unsliced(""))
	got := New(every).Tags(example(), store.ScopePass{Scope: all, Value: "all"})

	want := store.Tag{Key: "scope", Value: "all"}
	if !slices.Contains(got, want) {
		t.Errorf("Tags() = %v, want %v added", got, want)
	}
	if len(got) != len(example())+1 {
		t.Errorf("Tags() = %d tags, want the six source tags and the scope tag", len(got))
	}
	// An unsliced scope slices nothing, so both values of team stay.
	for _, keep := range []store.Tag{{Key: "team", Value: "engineering"}, {Key: "team", Value: "ui"}} {
		if !slices.Contains(got, keep) {
			t.Errorf("Tags() = %v, want %v kept", got, keep)
		}
	}
}

// What a source holds under the scope's key goes, whichever kind the scope
// is, because the pass's tag is what identifies the record's scope.
func TestATagOfTheScopeKeyIsReplaced(t *testing.T) {
	held := store.Scope{ID: all, Kind: store.ScopeUnsliced, Key: "scope", Value: "all"}
	got := New([]store.Scope{held}).Tags(
		tags("scope", "something else", "user", "bob"),
		store.ScopePass{Scope: all, Value: "all"})

	want := []store.Tag{{Key: "user", Value: "bob"}, {Key: "scope", Value: "all"}}
	if !slices.Equal(got, want) {
		t.Errorf("Tags() = %v, want %v", got, want)
	}
}

// A match selects a document that holds a tag with that key. The value of the
// tag is not read, and a scope with no match selects every document.
func TestAMatchSelectsByTheKeyOfATag(t *testing.T) {
	cases := []struct {
		match string
		tags  []store.Tag
		want  bool
	}{
		{"", tags("manager", "jim"), true},
		{"", nil, true},
		{"team", example(), true},
		{"team", tags("user", "bob"), false},
		{"team", nil, false},
		{"team", tags("teamwork", "friday"), false},
		{"user", example(), true},
		{"cost-center", example(), true},
		{"absent", example(), false},
	}
	for _, c := range cases {
		got := New([]store.Scope{unsliced(c.match)}).ExtractionPasses(c.tags)
		if selected := len(got) == 1; selected != c.want {
			t.Errorf("a match of %q over %v selected %v, want %v",
				c.match, c.tags, selected, c.want)
		}
	}
}

// A scope selects by one key and tags by another, so a scope that matches team
// and is keyed audience writes audience:engineering over what the source held.
func TestAScopeMayTagByAKeyItDoesNotMatch(t *testing.T) {
	held := store.Scope{ID: team, Key: "audience", Match: "team"}
	set := New([]store.Scope{held})

	got := set.ExtractionPasses(example())
	want := []store.ScopePass{{Scope: team, Value: "engineering"}, {Scope: team, Value: "ui"}}
	if !slices.Equal(got, want) {
		t.Errorf("Passes() = %v, want %v", got, want)
	}

	tagged := set.Tags(example(), got[0])
	if !slices.Contains(tagged, store.Tag{Key: "audience", Value: "engineering"}) {
		t.Errorf("Tags() = %v, want the tag of the key the scope writes", tagged)
	}
	// The key it matched is not its own, so both values of it stay.
	for _, keep := range []store.Tag{{Key: "team", Value: "engineering"}, {Key: "team", Value: "ui"}} {
		if !slices.Contains(tagged, keep) {
			t.Errorf("Tags() = %v, want %v kept", tagged, keep)
		}
	}
}

func TestTagsDropADuplicate(t *testing.T) {
	got := New(scopes()).Tags(tags("user", "bob", "user", "bob"), store.ScopePass{Scope: user, Value: "bob"})
	if len(got) != 1 {
		t.Errorf("Tags() = %v, want one tag", got)
	}
}

func TestTagsForAScopeTheSetDoesNotHold(t *testing.T) {
	if got := New(scopes()).Tags(example(), store.ScopePass{Scope: "99", Value: "x"}); got != nil {
		t.Errorf("Tags() = %v, want nil", got)
	}
}
