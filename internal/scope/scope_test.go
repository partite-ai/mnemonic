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
	global  store.ScopeID = 4
)

func scopes() []store.Scope {
	return []store.Scope{
		{ID: user, Key: "user", Enabled: true},
		{ID: project, Key: "project", Enabled: true},
		{ID: team, Key: "team", Enabled: true},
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
	got := New(scopes()).Passes(example())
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
	for _, p := range New(scopes()).Passes(example()) {
		if p.Scope != user && p.Scope != project && p.Scope != team {
			t.Errorf("Passes() returned a pass for scope %d", p.Scope)
		}
	}
}

func TestGlobalScopeTakesEveryDocument(t *testing.T) {
	all := append(scopes(), store.Scope{ID: global, Key: store.ScopeTagKey, Enabled: true})

	// A document that carries no tag of any declared scope still gets the
	// global pass, and only that one.
	got := New(all).Passes(tags("manager", "jim"))
	want := []store.ScopePass{{Scope: global, Value: store.ScopeGlobal}}
	if !slices.Equal(got, want) {
		t.Errorf("Passes() = %v, want %v", got, want)
	}

	// It sits beside the passes the tags select.
	if got, want := len(New(all).Passes(example())), 5; got != want {
		t.Errorf("Passes() = %d passes, want %d", got, want)
	}
}

func TestNoScopesGiveNoPasses(t *testing.T) {
	if got := New(nil).Passes(example()); len(got) != 0 {
		t.Errorf("Passes() = %v, want none", got)
	}
}

func TestARepeatedTagGivesOnePass(t *testing.T) {
	got := New(scopes()).Passes(tags("team", "ui", "team", "ui"))
	want := []store.ScopePass{{Scope: team, Value: "ui"}}
	if !slices.Equal(got, want) {
		t.Errorf("Passes() = %v, want %v", got, want)
	}
}

func TestPassesDoNotDependOnTheOrderOfTheInput(t *testing.T) {
	shuffled := []store.Scope{
		{ID: team, Key: "team", Enabled: true},
		{ID: user, Key: "user", Enabled: true},
		{ID: project, Key: "project", Enabled: true},
	}
	reversed := slices.Clone(example())
	slices.Reverse(reversed)

	if a, b := New(scopes()).Passes(example()), New(shuffled).Passes(reversed); !slices.Equal(a, b) {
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

func TestGlobalTagsCarryTheScopeTag(t *testing.T) {
	all := append(scopes(), store.Scope{ID: global, Key: store.ScopeTagKey, Enabled: true})
	got := New(all).Tags(example(), store.ScopePass{Scope: global, Value: store.ScopeGlobal})

	want := store.Tag{Key: store.ScopeTagKey, Value: store.ScopeGlobal}
	if !slices.Contains(got, want) {
		t.Errorf("Tags() = %v, want %v added", got, want)
	}
	if len(got) != len(example())+1 {
		t.Errorf("Tags() = %d tags, want the six source tags and the scope tag", len(got))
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
