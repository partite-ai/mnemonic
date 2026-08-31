// Package mnemonic is a memory engine for agents.
//
// An application ingests documents, and mnemonic distills them into facts,
// observations and conclusions. A recall returns the records that answer a
// query, within a token budget. What the application does with them is up to
// it: mnemonic writes no prompt.
//
// Storage, models and policies are extension points. An application supplies a
// store and little else to start.
//
// A storage provider implements the interface in
// [github.com/partite-ai/mnemonic/store]. An application that uses a provider
// somebody else wrote needs nothing from that package.
package mnemonic

import "time"

// A Partition is a hard logical boundary, and the unit of multi-tenancy. No
// operation crosses one. Mnemonic creates a partition when it first ingests
// into it, so an application declares none in advance.
type Partition string

// A ConversationID groups the documents of one conversation. The application
// chooses it.
type ConversationID string

// Identities of the records that mnemonic assigns. They are unique within a
// partition.
//
// Document identities are ordered: a document that arrives later holds a higher
// identity than one that arrived before it. The order has gaps. Nothing else is
// promised about the value of an identity.
type (
	DocumentID    int64
	ChunkID       int64
	FactID        int64
	ObservationID int64
	EntityID      int64
	ScopeID       int64
	RunID         int64
)

// A Class divides a claim by what it is about, which separates the two
// questions an agent asks of its memory: "what have I done" reads experience,
// and "what is true of Bob" reads world.
//
// The zero Class means unspecified, which selects both in a recall.
type Class string

const (
	// ClassWorld is a claim about anything but the agent.
	ClassWorld Class = "world"
	// ClassExperience is a claim about the agent, including a sub-agent.
	ClassExperience Class = "experience"
)

// An Origin records where a claim came from. A stated claim takes precedence
// over an inferred one when the two disagree, and recall ranks it higher.
//
// The zero Origin means unspecified.
type Origin string

const (
	// OriginStated marks a claim the application wrote itself.
	OriginStated Origin = "stated"
	// OriginInferred marks a claim extraction concluded from content.
	OriginInferred Origin = "inferred"
)

// A RecordType names one of the kinds of record a recall can return.
type RecordType string

const (
	RecordChunk       RecordType = "chunk"
	RecordFact        RecordType = "fact"
	RecordObservation RecordType = "observation"
)

// A RecordRef names one record by its kind and its identity.
type RecordRef struct {
	Type RecordType
	ID   int64
}

// A TimeRange is the period a claim holds for. Either bound can be zero: a zero
// Start means the claim has no known beginning, and a zero End means it has not
// been observed to stop.
//
// A range is only as exact as the content that produced it. "I moved in March
// of 2015" gives no day, and mnemonic stores neither a granularity nor a
// timezone beside the bounds.
type TimeRange struct {
	Start time.Time
	End   time.Time
}

// IsZero reports whether the range holds no time at all.
func (r TimeRange) IsZero() bool { return r.Start.IsZero() && r.End.IsZero() }

// A TimeWindow is a stretch of time that a caller asks about. It is what a
// caller states, where a [TimeRange] is what a record holds.
//
// The window holds From and stops short of Before, so two windows that meet at
// one moment hold every record between them and hold none of them twice. A zero
// end is open: a window with a From alone takes everything from then on, and one
// with a Before alone everything up to it.
type TimeWindow struct {
	From   time.Time
	Before time.Time
}

// IsZero reports whether the window narrows nothing.
func (w TimeWindow) IsZero() bool { return w.From.IsZero() && w.Before.IsZero() }

// A Tag is a key and a value that the application applies to a document.
// Mnemonic copies the tags of a document to its chunks, and to the facts that
// it distills from them.
//
// Mnemonic does not interpret tags. It matches them on a recall and passes
// them to policy. A tag key also declares a scope when a scope names it.
type Tag struct {
	Key   string
	Value string
}

// SystemTagPrefix marks a tag key that belongs to mnemonic. An application must not
// write a tag with this prefix, and an ingest that holds one fails, so the tags
// mnemonic adds never collide with the tags an application chose.
const SystemTagPrefix = "$$"

// A SpeakerRole records whether the agent or somebody else produced a
// document. It covers the main agent and each sub-agent, so a claim about a
// sub-agent counts as something the agent did.
type SpeakerRole string

const (
	SpeakerAgent    SpeakerRole = "agent"
	SpeakerExternal SpeakerRole = "external"
)

// A Speaker is who produced a document.
type Speaker struct {
	// Name identifies the speaker. Mnemonic resolves it to an entity, so the
	// same person named the same way across documents stays one entity.
	Name string
	Role SpeakerRole
}

// A Format tells mnemonic how to read the content of a document. The
// application declares it, and mnemonic guesses nothing from the bytes.
type Format uint8

const (
	// FormatText is unstructured content. Mnemonic splits it on the best
	// boundary the text offers: a paragraph break, then a line break, then a
	// sentence end, and so on down to a word.
	FormatText Format = iota

	// FormatJSON is one JSON value. An array is split into whole elements, and
	// any other value is kept whole up to the structured budget.
	FormatJSON

	// FormatJSONLines is one JSON value on each line. Whole lines are packed
	// together up to the chunk budget. No line is cut unless it is above the
	// structured budget on its own, and such a line is split as text.
	FormatJSONLines
)

// Indexing decides how the chunks of a document can be found.
//
// The zero value puts them in the lexical index and gives them an embedding,
// which is what a turn needs for a recall that searches its conversation. Use
// [IndexNone] for a document ingested for the facts it holds: its chunks feed
// extraction, and they cost no index entry and no embedding call.
//
// No search returns a chunk of such a document, so a recall that names a query
// never holds one. A recall that names a conversation and no query reads that
// conversation in the order it was said, and it searches nothing, so it returns
// those chunks like any other. That is what an application reads when it keeps
// the turns of a conversation and pays for nothing else.
type Indexing uint8

const (
	IndexAll Indexing = iota
	IndexTextOnly
	IndexEmbeddingOnly
	IndexNone
)

// Text reports whether the chunks of a document go in the lexical index.
func (i Indexing) Text() bool { return i == IndexAll || i == IndexTextOnly }

// Embedding reports whether the chunks of a document take an embedding.
func (i Indexing) Embedding() bool { return i == IndexAll || i == IndexEmbeddingOnly }
