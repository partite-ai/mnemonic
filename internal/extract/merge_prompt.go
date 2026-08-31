package extract

import _ "embed"

// factMergeInstructions is mnemonic's part of the prompt of the call that
// states which facts of a window another fact replaces. It is not the prompt
// that decides between two observations, which consolidation holds.
//
// It is one text for every call, and no scope adds to it. A merge call decides
// between two versions of one claim, which is the same question whatever the
// scope attends to.
//
// The file it comes from is written for a model to follow, not for a person to
// read. That register is deliberate and differs from the rest of this code base.
//
//go:embed merge_prompt.md
var factMergeInstructions string
