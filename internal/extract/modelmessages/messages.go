// Package modelmessages holds the requests that extraction sends to a model and
// the answers it reads back.
//
// A request is one of two: read a batch of chunks into the facts they hold, or
// decide which facts of a window another fact of it replaces. Each has the Go
// types of what it says, the text a model reads, the schema of the answer, and
// the reader that turns the answer into those types.
//
// The schema and the reader are here and not in each provider, so that two
// providers ask one model for the same shape and read one answer into the same
// facts. A provider supplies the way to make its own service answer in a
// schema, and nothing else about the shape.
package modelmessages

import "time"

// A Role says whether a speaker is an agent. A claim about an agent is an
// experience fact, and every other claim is a world fact.
type Role string

const (
	// RoleAgent marks the agent that owns the memory, or one of its
	// sub-agents.
	RoleAgent Role = "agent"

	// RoleExternal marks anybody else.
	RoleExternal Role = "external"
)

// A Speaker is who produced the document that a chunk came from.
type Speaker struct {
	// Name identifies the speaker. It is empty when the application named
	// none.
	Name string
	Role Role
}

// A Claim is one entry of the inventory that an extraction call writes before
// it writes any fact: what the source text says, in the order it says it.
//
// Mnemonic stores none of them. A model that lists what it read before it
// decides what to keep covers more of what it read, and the claims that each
// fact names are what says the list was covered.
type Claim struct {
	// ID names the claim in the call, such as k1, and Chunk names the chunk it
	// came from.
	ID    string
	Chunk string

	// Text is the claim as a short phrase.
	Text string
}

// A Class is what a claim is about.
type Class string

const (
	// ClassWorld is a claim about anything but an agent.
	ClassWorld Class = "world"

	// ClassExperience is a claim about an agent.
	ClassExperience Class = "experience"
)

// A Label is one attribute that a scope declares, and the values it may take.
// Extraction puts labels on the facts of that scope.
//
// The vocabulary is controlled: extraction returns a value of Values or no
// value, and never a value that is absent from it. A provider is free to put
// Values in the schema of its response, so that the model cannot answer
// outside the vocabulary.
type Label struct {
	// Key names the attribute, such as "topic" or "sentiment".
	Key string

	// Description states what the attribute means. The application writes it
	// for the model to read, and it is optional.
	Description string

	// Values are the values this attribute takes.
	Values []LabelValue

	// Multiple states whether one fact takes more than one of Values. A fact
	// takes one value at most when it is false.
	Multiple bool
}

// A LabelValue is one value of a controlled vocabulary.
type LabelValue struct {
	Value string

	// Description states when this value applies. It is optional.
	Description string
}

// An Assignment is one label that extraction put on a fact. A fact that takes
// several values of one key holds one Assignment for each of them.
type Assignment struct {
	Key   string
	Value string
}

// EntityName returns the name of the entity that this label makes. Mnemonic
// looks that name up and writes it as an entity of the fact.
//
// The key qualifies the value, so two vocabularies that hold one value stay
// apart: a fact labelled sentiment "positive" links to a different entity than
// a fact labelled outcome "positive", and a search over the graph does not
// connect the two. A label also links to no entity that a name in the content
// produced.
func (a Assignment) EntityName() string { return a.Key + ":" + a.Value }

// A Chunk is one part of the text of a document, as an extraction call reads
// it.
type Chunk struct {
	// ID names this chunk in the call, such as c1. A fact names the chunks it
	// came from, and mnemonic keeps the facts that name [Request.Source].
	ID string

	// Text is the content of the chunk.
	Text string

	// Speaker is who produced the document this chunk came from. A document
	// that holds a whole conversation names nobody, because who said what is
	// stated inside the text and nowhere else.
	Speaker Speaker

	// Observed is the time of that document. A relative expression in the
	// text, such as "last week", resolves against this time and not against
	// the time the call runs.
	Observed time.Time
}

// A Request is one extraction call over one chunk.
type Request struct {
	// Instructions is the part of the prompt that mnemonic writes. It states
	// what a claim is, and what each field of a returned fact holds.
	//
	// It is one text for every call, so a provider whose service caches a
	// prompt caches it one time and reads it back for every chunk.
	Instructions string

	// Guidance is the part of the prompt that the scope supplies, which the
	// application wrote. It states what this scope attends to, and it is empty
	// for a scope that supplies none.
	//
	// Instructions is enough on its own, and Guidance is added to it. What
	// Guidance says takes precedence over what Instructions says, so a scope
	// refines and can contradict the general rules.
	//
	// It differs for each scope, so a provider that caches a prompt keeps this
	// part outside the cached one.
	Guidance string

	// Labels is the controlled vocabulary that the scope declares. It is empty
	// for a scope that declares none, and extraction then puts no label on a
	// fact.
	Labels []Label

	// Background are the chunks that come before Source in the same
	// conversation, oldest first. They are there so that Source reads
	// correctly: a turn that says "yep!" means something only beside the turn
	// before it.
	//
	// The whole window is content, and a claim anywhere in it is a claim to
	// return. The call over the batch that ends in these chunks read them as
	// its own source and wrote what it found there, so two calls can write two
	// versions of one claim; [FactMerger] is what keeps the fuller of them.
	// Background is empty for a batch with nothing before it.
	Background []Chunk

	// Source are the chunks to extract from, oldest first. One call reads a
	// batch of them, so a claim that runs over several turns is whole in the
	// call rather than split across calls that each hold part of it.
	//
	// A fact names the chunks it came from. A fact that names a chunk of
	// Background may be a second version of a claim that the call over that
	// chunk wrote, and `ingest.md` gives the merge that decides between them.
	Source []Chunk

	// Agent is the name of the agent whose memory this is. It is optional, and
	// it is empty when the application named none.
	//
	// A claim about the agent is an experience fact. The role of a speaker
	// states which chunks the agent produced, and this states which name in
	// the text is the agent: "I asked Ada to book the flight" leaves a model to
	// guess whether Ada is the agent or somebody else.
	Agent string
}

// A Fact is one claim that extraction found.
//
// Mnemonic fills in what it knows itself: the time of observation, the source
// chunk, the tags, the scope, and an origin of inferred. A model states only
// what the content holds.
type Fact struct {
	// Text is the claim, written so that it reads correctly away from the
	// chunk it came from. What the chunk refers to is resolved: "he moved
	// there" becomes "Bob moved to San Francisco". The time the claim holds
	// for is in the text as well, in the words the content used.
	//
	// Mnemonic stores it, indexes it, and embeds it, so a recall matches
	// against these words and against nothing else.
	Text string

	Class Class

	// Start and End are when the claim holds. Both are optional: "Bob speaks
	// Portuguese" has neither, "Bob was in Rome last week" has both, and "Bob
	// moved to San Francisco in March" has a start and no end.
	//
	// A search reads them, so they hold the widest span the claim could cover.
	// The range is approximate. It holds no granularity and no timezone,
	// because the content is rarely more exact than the range.
	Start, End time.Time

	// Entities are the names of the things the claim is about. Mnemonic
	// resolves each name to an entity. A scope that declares a vocabulary
	// still gets entities, because the graph reaches a fact through them.
	Entities []string

	// Labels are the values that extraction chose from the vocabulary of
	// [Request.Labels]. It is empty when the scope declares no vocabulary, or
	// when no value of it applies.
	//
	// Mnemonic turns each one into an entity of the fact. The vocabulary is
	// controlled, so the name is exact and a direct lookup finds the entity
	// that a previous fact created. Resolution runs for Entities and not for
	// these.
	Labels []Assignment

	// Claims are the ids of the entries of the inventory that this fact holds,
	// as the model named them. Mnemonic stores none of them: they are what
	// says the inventory was covered, for a person reading an answer.
	Claims []string

	// Sources are the labels of the turns this claim came from, for a call over
	// a window. It is empty for every other call.
	//
	// Mnemonic reads it to tell a claim of the chunk that was read from a claim
	// that an earlier chunk also holds, which is the claim a call over that
	// earlier chunk wrote already.
	Sources []string
}

// A MergeFact is one fact that a merge call reads. Mnemonic assigns the key
// and matches an answer back to the fact by it.
type MergeFact struct {
	// Key names this fact in the answer. It is unique inside one call.
	Key string

	// Text is the claim, as extraction wrote it.
	Text string

	// Observed is when the content that produced this fact was said.
	Observed time.Time
}

// A MergeRequest is one call over the facts of a window of chunks.
//
// An extraction call reads a chunk beside the chunks before it, so a later turn
// can add detail to a claim that an earlier turn already produced. Both calls
// write a fact, and this call states which of the two the other one replaces.
type MergeRequest struct {
	// Instructions is the part of the prompt that mnemonic writes. It states
	// when one fact replaces another and what the answer holds.
	//
	// It is one text for every call, so a provider whose service caches a
	// prompt caches it one time and reads it back for every window.
	Instructions string

	// Facts are the facts of the window, oldest first. They share one scope,
	// so every fact of a call can be compared with every other.
	Facts []MergeFact
}

// A Merged states that one fact says less than another fact of the same call.
type Merged struct {
	// Fact is the key of the fact to mark merged. Recall returns it no more.
	Fact string

	// Into is the key of the fact that is kept: the one that holds the most
	// detail and is the most accurate.
	Into string

	// Reason says what the kept fact holds that this one does not.
	Reason string
}

// A MergeResponse is what one merge call returned. A window whose facts each
// stand on their own returns none.
type MergeResponse struct {
	Merged []Merged
}
