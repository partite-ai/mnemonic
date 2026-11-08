package mnemonic

import "testing"

func TestTagsMatch(t *testing.T) {
	tags := []Tag{{Key: "user", Value: "ada"}, {Key: "product", Value: "widget"}, {Key: "product", Value: "gadget"}}
	for name, tc := range map[string]struct {
		matches []TagMatch
		want    bool
	}{
		"no matches":                {nil, true},
		"one key":                   {[]TagMatch{MatchTag("user", "ada")}, true},
		"one of several values":     {[]TagMatch{MatchTag("user", "bob", "ada")}, true},
		"every key":                 {[]TagMatch{MatchTag("user", "ada"), MatchTag("product", "gadget")}, true},
		"another value":             {[]TagMatch{MatchTag("user", "bob")}, false},
		"a key the record lacks":    {[]TagMatch{MatchTag("team", "x")}, false},
		"one key of two that fails": {[]TagMatch{MatchTag("user", "ada"), MatchTag("product", "gizmo")}, false},
		"a match with no values":    {[]TagMatch{MatchTag("user")}, false},
	} {
		if got := TagsMatch(tags, tc.matches); got != tc.want {
			t.Errorf("%s: TagsMatch = %v, want %v", name, got, tc.want)
		}
	}
}
