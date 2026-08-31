package extract

import (
	"strings"
	"testing"
)

// TestTheExtractionPromptIsWhole checks the text that every extraction call
// reads. It is embedded from a file that is edited by hand, so this states what
// the code depends on being in it.
func TestTheExtractionPromptNamesTheFieldsOfAFact(t *testing.T) {
	for _, want := range []string{"text", "class", "start", "end", "entities", "sources", "labels"} {
		if !strings.Contains(extractionInstructions, want) {
			t.Errorf("the prompt names no %q field", want)
		}
	}
	for _, gone := range []string{`"what"`, `"expression"`, "| When:", "| Who:"} {
		if strings.Contains(extractionInstructions, gone) {
			t.Errorf("the prompt still holds %q, which the fact shape dropped", gone)
		}
	}
}
