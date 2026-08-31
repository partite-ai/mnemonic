package modelmessages

import (
	"context"
	"strings"

	"github.com/partite-ai/mnemonic/trace"
)

// An EditSet is the changes one fact makes to the text of one observation.
type EditSet []Edit

// ApplyTo makes the changes to a text, in the order the answer wrote them.
//
// An anchor is matched one time, as the observation writes it. A change whose
// anchor is absent fails the whole edit, and with it every action of the fact:
// the answer read a text that has since moved on, and writing part of what it
// asked for would leave the observation saying something nobody wrote.
func (edits EditSet) ApplyTo(ctx context.Context, text string) (string, bool) {
	for _, e := range edits {
		got, ok := e.ApplyTo(text)
		if !ok {
			trace.Add(ctx, "an edit whose anchor the text does not hold", e.Anchor())
			return text, false
		}
		text = got
	}
	return singleSpaced(text), true
}

// ApplyTo makes one change, and reports whether the text held what it needed.
func (e Edit) ApplyTo(text string) (string, bool) {
	switch e.Op {
	case EditRewrite:
		return e.Text, true

	case EditAppend:
		if strings.TrimSpace(text) == "" {
			return e.Text, true
		}
		return text + " " + e.Text, true

	case EditCut:
		if !strings.Contains(text, e.Match) {
			return text, false
		}
		return strings.Replace(text, e.Match, "", 1), true

	case EditSubstitute:
		if !strings.Contains(text, e.Old) {
			return text, false
		}
		return strings.Replace(text, e.Old, e.New, 1), true

	case EditInsert:
		if e.Before != "" {
			if !strings.Contains(text, e.Before) {
				return text, false
			}
			return strings.Replace(text, e.Before, e.Text+" "+e.Before, 1), true
		}
		if !strings.Contains(text, e.After) {
			return text, false
		}
		return strings.Replace(text, e.After, e.After+" "+e.Text, 1), true
	}
	return text, false
}

// Anchor returns the text a change looked for, for a trace.
func (e Edit) Anchor() string {
	switch e.Op {
	case EditCut:
		return e.Match
	case EditSubstitute:
		return e.Old
	case EditInsert:
		if e.Before != "" {
			return e.Before
		}
		return e.After
	}
	return ""
}

// singleSpaced returns the text with every run of spaces and tabs written as
// one space, and with no space at either end. It closes the gaps that a cut
// leaves.
func singleSpaced(text string) string {
	var b strings.Builder
	space := false
	for _, r := range text {
		if r == ' ' || r == '\t' {
			space = true
			continue
		}
		if space && b.Len() > 0 {
			b.WriteByte(' ')
		}
		space = false
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}
