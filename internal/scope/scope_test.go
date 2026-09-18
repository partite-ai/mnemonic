package scope

import (
	"slices"
	"testing"

	"github.com/partite-ai/mnemonic/store"
)

// The scopes and the tags of the example in partitioning.md.
const (
	user    store.ScopeID = 1
	project store.ScopeID = 2
	team    store.ScopeID = 3
	all     store.ScopeID = 4
)

// unsliced returns an unsliced scope of one match prefix. It applies scope:all.
func unsliced(match string) store.Scope {
	return store.Scope{
		ID: all, Kind: store.ScopeUnsliced,
		Key: "scope", Value: "all", Match: match, ExtractionEnabled: true, ConsolidationEnabled: true,
	}
}

func scopes() []store.Scope {
	return []store.Scope{
		{ID: user, Key: "user", ExtractionEnabled: true, ConsolidationEnabled: true},
		{ID: project, Key: "project", ExtractionEnabled: true, ConsolidationEnabled: true},
		{ID: team, Key: "team", ExtractionEnabled: true, ConsolidationEnabled: true},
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
			t.Errorf("Passes() returned a pass for scope %d", p.Scope)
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
		{ID: team, Key: "team", ExtractionEnabled: true, ConsolidationEnabled: true},
		{ID: user, Key: "user", ExtractionEnabled: true, ConsolidationEnabled: true},
		{ID: project, Key: "project", ExtractionEnabled: true, ConsolidationEnabled: true},
	}
	reversed := slices.Clone(example())
	slices.Reverse(reversed)

	if a, b := New(scopes()).ExtractionPasses(example()), New(shuffled).ExtractionPasses(reversed); !slices.Equal(a, b) {
		t.Errorf("Passes() = %v and %v, want the same order", a, b)
	}
}

func TestTagsKeepTheSourceWhenTheKeyHasOneValue(t *testing.T) {
	s := New(scopes())
	for _, p := range []store.ScopePass{
		{Scope: user, Value: "bob"},
		{Scope: project, Value: "localization"},
	} {
		got := s.Tags(example(), p)
		if !slices.Equal(got, example()) {
			t.Errorf("Tags(%v) = %v, want all six source tags", p, got)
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

func TestAnUnslicedPassCarriesTheScopeTagAndDropsNothing(t *testing.T) {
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

// A match prefix selects a document by its tags, and it is compared with the
// key of a tag, a colon and the value, so one prefix covers all the content, a
// whole key, or one pair.
func TestAMatchPrefixSelectsByTag(t *testing.T) {
	cases := []struct {
		match string
		tags  []store.Tag
		want  bool
	}{
		{"", tags("manager", "jim"), true},
		{"", nil, true},
		{"team:", example(), true},
		{"team:", tags("user", "bob"), false},
		{"team:", nil, false},
		{"team:eng", example(), true},
		{"team:engineering", example(), true},
		{"team:engineers", example(), false},
		{"team", tags("teamwork", "friday"), true},
		{"user:bob", example(), true},
		{"user:bobby", example(), false},
	}
	for _, c := range cases {
		got := New([]store.Scope{unsliced(c.match)}).ExtractionPasses(c.tags)
		if selected := len(got) == 1; selected != c.want {
			t.Errorf("a match prefix of %q over %v selected %v, want %v",
				c.match, c.tags, selected, c.want)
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
	if got := New(scopes()).Tags(example(), store.ScopePass{Scope: 99, Value: "x"}); got != nil {
		t.Errorf("Tags() = %v, want nil", got)
	}
}
