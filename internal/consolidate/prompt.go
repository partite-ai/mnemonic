package consolidate

import _ "embed"

// consolidationInstructions is mnemonic's part of the consolidation prompt. A
// scope adds its own text after it, and what the scope says takes precedence.
//
// It is one text for every call. The text names no scope, no tag value, no
// entity and no class, so a provider whose service caches a prompt caches it
// one time and reads it back for every batch.
//
// A rebuild reads it as well. An observation that lost a fact goes to a call
// that is shown the facts that remain as its new facts and nothing else, so
// those facts are written into observations in the ordinary way.
//
// The file it comes from is written for a model to follow, not for a person to
// read. That register is deliberate and differs from the rest of this code base.
//
//go:embed consolidate_prompt.md
var consolidationInstructions string

// mergeInstructions is the prompt of the call that decides whether two
// observations that read almost the same say one claim.
//
// The pair reaches this call because their embeddings are within a small
// distance of each other, which is a strong signal and not an answer: two
// claims about one person read alike and say different things.
//
//go:embed consolidate_merge_prompt.md
var mergeInstructions string

// splitInstructions is the prompt of the call that decides whether one
// observation can be split.
//
// An observation reaches this call by growing: every write takes what it added
// out of a budget, and the observation that spends its budget is asked whether
// it holds topics that each stand on their own. The call reads that observation
// and its facts and nothing else, so the decision is made with the whole of the
// text in front of it.
//
// The prompt asks for a move and not for a rewrite. A split that summarizes
// loses what the observation was built to hold, and the text is what a recall
// returns.
//
//go:embed consolidate_split_prompt.md
var splitInstructions string
