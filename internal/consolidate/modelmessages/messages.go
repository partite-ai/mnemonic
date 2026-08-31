// Package modelmessages holds the requests that consolidation sends to a model
// and the answers it reads back.
//
// A request is one of three: consolidate the facts of a batch into
// observations, split an observation that holds more than one thing, or state
// whether two observations are one. Each has the Go types of what it says, the
// text a model reads, the schema of the answer, and the reader that turns the
// answer into those types.
//
// The schema and the reader are here and not in each provider, so that two
// providers ask one model for the same shape and turn one answer into the same
// actions. A provider supplies the way to make its own service answer in a
// schema, and nothing else about the shape.
package modelmessages

import "time"

// A Class is what the claims of a batch are about. An observation holds only
// one class, so every fact of one call carries the same one.
type Class string

const (
	// ClassWorld is a claim about anything but an agent.
	ClassWorld Class = "world"

	// ClassExperience is a claim about an agent.
	ClassExperience Class = "experience"
)

// An Origin records where a claim came from. A stated claim outranks an
// inferred one when the two disagree.
type Origin string

const (
	// OriginStated marks a claim that a participant made.
	OriginStated Origin = "stated"

	// OriginInferred marks a claim that extraction concluded.
	OriginInferred Origin = "inferred"
)

// A Fact is one claim that a call reads. Mnemonic assigns the key and matches
// an answer back to the fact by it.
type Fact struct {
	// Key names this fact in the answer. It is unique inside one call.
	Key string

	// Text is the claim, as extraction wrote it.
	Text string

	Origin Origin

	// Observed is when the content that produced this fact was said.
	Observed time.Time

	// Start and End are when the claim holds. Both are optional. A call reads
	// them and never writes them: the period of an observation is the union
	// over the facts under it, which mnemonic computes.
	Start, End time.Time
}

// An Observation is one observation that a call reads. Mnemonic assigns the
// key.
type Observation struct {
	// Key names this observation in the answer. It is unique inside one call.
	Key string

	// Topic is the one thing this observation is about. It never changes, so a
	// call that would have to change it splits the observation or merges it
	// with another instead.
	Topic string

	// Text is the claim as it now stands.
	Text string

	// Start and End are when the claim holds. They are the union of the
	// periods of the facts under it, so mnemonic computes them and a call
	// never writes them.
	Start, End time.Time

	// Facts are the keys of the facts under this observation. The facts
	// themselves are in [Request.Existing], because one fact can be under
	// several observations and each call reads it one time.
	Facts []string
}

// A Request is one consolidation call over one batch of facts.
type Request struct {
	// Instructions is the part of the prompt that mnemonic writes. It states
	// what an observation is, what each action does, and the rules that decide
	// between them.
	//
	// It differs only with the shape of the call, so a handful of texts serve
	// every call and a provider whose service caches a prompt can cache each of
	// them.
	Instructions string

	// Guidance is the part of the prompt that the scope supplies, which the
	// application wrote. It is empty for a scope that supplies none, and what
	// it says takes precedence over Instructions.
	//
	// It differs for each scope, so a provider that caches a prompt keeps this
	// part outside the cached one.
	Guidance string

	// Class is what the claims of this batch are about. Every fact of the batch
	// carries it, and so does every observation the call writes.
	Class Class

	// Facts are the new facts to consolidate.
	Facts []Fact

	// Observations are the observations that the recall returned for the new
	// facts.
	Observations []Observation
}

// A Response is what one consolidation call returned: one disposition for each
// new fact of the request, in the order the request gave them.
//
// Mnemonic computes the scope, the class and the period itself, so a call
// states the topic, the text and the facts and nothing else.
type Response struct {
	Dispositions []Disposition

	// Usage is what the call cost.
	Usage Usage
}

// A Usage is what one call cost.
//
// A provider that does not report what a call cost leaves this zero, and a
// count over such calls is zero rather than wrong.
type Usage struct {
	// Input is how many tokens the prompt came to, and Cached is how many of
	// those the service read from a cache rather than read afresh. Output is
	// how many tokens the answer came to.
	Input  int
	Cached int
	Output int
}

// add gathers what one call cost into a total.
func (u *Usage) add(o Usage) {
	u.Input += o.Input
	u.Cached += o.Cached
	u.Output += o.Output
}

// A Disposition is what one new fact leads to. A fact reaches an observation
// through its own actions, so the answer reads as a record of each fact in
// turn rather than of each observation.
type Disposition struct {
	// Fact is the key of the new fact.
	Fact string

	// Actions are what to do for it, in order. A disposition holds at least
	// one.
	Actions []Action
}

// An ActionKind is one kind of action.
type ActionKind string

const (
	// ActionEdit changes the text of an observation in place, and leaves the
	// rest of it as it is.
	ActionEdit ActionKind = "edit_observation"

	// ActionCreate opens an observation.
	ActionCreate ActionKind = "create_observation"

	// ActionMerge joins observations that collect the facts about one thing.
	ActionMerge ActionKind = "merge_observations"
)

// An Action is one thing to do for one fact. The fields a kind does not use
// are empty.
type Action struct {
	Kind ActionKind

	// Reason is why the fact led to this action. Nothing in mnemonic reads it.
	// It is recorded with the batch, for a person reading a trace.
	Reason string

	// Observation is the observation to change: the key of one the call was
	// shown, or a key this answer opened. It is the observation to split for a
	// split, the one to keep for a merge, and the one that already says it for
	// a duplicate.
	Observation string

	// Topic is the one thing a new observation is about. Only a create carries
	// one, because an observation keeps the topic it was created with.
	Topic string

	// Text is the whole text for a create and a merge. An edit carries none,
	// because its changes are in Edits.
	Text string

	// Edits are the changes an edit makes to the text of an observation, in
	// the order it makes them.
	Edits []Edit

	// Merged are the keys of the observations that a merge folds into
	// Observation. Their facts come with them.
	Merged []string
}

// An EditOp is one kind of change to the text of an observation.
type EditOp string

const (
	// EditAppend adds text to the end.
	EditAppend EditOp = "append"

	// EditInsert writes text at an anchor: in front of the text of Before, or
	// behind the text of After.
	EditInsert EditOp = "insert"

	// EditSubstitute writes over the text of Old.
	EditSubstitute EditOp = "substitute"

	// EditCut removes the text of Match.
	EditCut EditOp = "cut"

	// EditRewrite writes the whole text again. It is correct where so much of
	// what the observation says is wrong that changing it in place would take
	// more changes than writing it out.
	EditRewrite EditOp = "rewrite"
)

// An Edit is one change to the text of an observation. The fields its operation
// does not use are empty.
//
// The text of an anchor is matched as the observation writes it, one time. An
// edit whose anchor is absent from the text changes nothing, so a text that has
// moved on since the call read it is left as it is rather than written wrongly.
type Edit struct {
	Op EditOp

	// Match is the text a cut removes.
	Match string

	// Old is the text a substitution writes over, and New is what it writes.
	Old, New string

	// Before and After are the anchors of an insert. One of them is set: the
	// text goes in front of Before, or behind After.
	Before, After string

	// Text is what an append adds, what an insert writes, and the whole new
	// text of a rewrite.
	Text string
}

// A NewObservation is one of the observations that a split writes. A split is
// a call of its own: consolidation never splits, so that a call over one fact
// reads the observations it might belong to and nothing else.
type NewObservation struct {
	// Key names it in the rest of the answer, so a later fact can amend it.
	Key string

	// Topic is the one thing it is about.
	Topic string

	// Text is the claim.
	Text string

	// Facts are the keys of the facts it holds: the facts of the observation
	// that was split, and the new fact of this disposition where it belongs
	// here.
	Facts []string
}

// A SplitRequest asks whether one observation can be split, and how.
//
// Mnemonic makes this call for an observation that has grown by the budget it
// was given. The call reads that observation and the facts under it and does
// nothing else, so the decision is made with the whole of the observation in
// front of it and no other work to attend to.
type SplitRequest struct {
	Instructions string
	Guidance     string

	// Observation is the observation to split. It carries its topic, its text
	// and the keys of the facts under it.
	Observation Observation

	// Facts are the facts under it, oldest first.
	Facts []Fact
}

// A Split is what one split call decided.
type Split struct {
	// Split states whether the observation can be split. Mnemonic keeps it
	// whole when this is false, and fills its budget again so that the
	// question is asked one time for each budget the observation spends.
	Split bool

	// Reason is why it can be split, or why it cannot. Nothing in mnemonic
	// reads it.
	Reason string

	// Observations are the observations that take its place. Each one names
	// the facts it holds. It is empty when Split is false.
	Observations []NewObservation

	// Usage is what the call cost.
	Usage Usage
}

// A MergeRequest asks whether two observations that read almost the same say
// one claim.
//
// Mnemonic makes this call for a new or rewritten observation that lies within
// a small cosine distance of another, because a model writes a near duplicate
// even with the observation that matches in front of it.
type MergeRequest struct {
	Instructions string

	// A and B are the two observations to compare. Neither one holds its facts,
	// because this call reads the two texts and nothing else.
	A, B Observation
}

// A Merge is what one merge call decided.
type Merge struct {
	// Merge states whether the two say one claim. Mnemonic keeps both when it
	// is false.
	Merge bool

	// Text is the claim of the observation that survives. It is read only when
	// Merge is true.
	Text string

	Reason string

	// Usage is what the call cost.
	Usage Usage
}
