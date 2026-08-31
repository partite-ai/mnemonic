package extract

import _ "embed"

// extractionInstructions is mnemonic's part of the extraction prompt. A scope
// adds its own text after it, and what the scope says takes precedence.
//
// It is one text for every call. An earlier version left out the rules that a
// call could not follow — the rules for labels when the scope declared no
// vocabulary, and so on — which made a handful of texts where one now serves.
// One text is one cache entry for a service that caches a prompt, and one thing
// to edit.
//
// The file it comes from is written for a model to follow, not for a person to
// read. That register is deliberate and differs from the rest of this code base.
//
//go:embed extract_prompt.md
var extractionInstructions string
