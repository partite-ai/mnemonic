package store

import "time"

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
)

// A Tag is a key and a value that the application applies to a document.
// Mnemonic copies the tags of a document to its chunks, and to the facts that
// extraction takes from them.
//
// Mnemonic does not interpret tags. It matches them and passes them to policy.
// A tag key also declares a [Scope] when a scope names it.
type Tag struct {
	Key   string
	Value string
}

// SystemTagPrefix marks a tag key that belongs to mnemonic. An application must not
// write a tag with this prefix, so the tags mnemonic adds never collide with
// the tags an application chose.
const SystemTagPrefix = "$$"

// ScopeTagKey is the key of the tag that every scope applies to the records it
// produces. The global scope applies the value [ScopeGlobal].
const (
	ScopeTagKey = SystemTagPrefix + "scope"
	ScopeGlobal = "global"
)

// A ConsolidationGroup is the facts and observations of one scope that hold
// one scope tag and one class. An observation holds one of each, so a pass
// over one group writes no observation of another, and the groups of a scope
// consolidate apart.
type ConsolidationGroup struct {
	Scope ScopeID
	Tag   Tag
	Class Class
}

// A TimeWindow is a stretch of time that a recall asks about. It is what a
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

// A FactState says whether a fact still stands on its own.
//
// A window reads a chunk beside the chunks before it, so a later turn can add
// detail to a claim that an earlier turn already produced. Both calls write a
// fact, and the merge job then keeps the fuller one and marks the other one
// merged.
//
// The zero FactState means unspecified. A store writes [FactActive] for a fact
// that names none.
type FactState string

const (
	// FactActive marks a fact that recall returns.
	FactActive FactState = "active"

	// FactMerged marks a fact that another fact replaces. The row remains, and
	// no arm of a recall returns it.
	FactMerged FactState = "merged"
)

// A RecordType names one of the kinds of record a recall can return.
type RecordType string

const (
	RecordChunk       RecordType = "chunk"
	RecordFact        RecordType = "fact"
	RecordObservation RecordType = "observation"

	// RecordScope names a scope, which is the subject of the consolidation
	// pass over that scope.
	RecordScope RecordType = "scope"
)

// A SpeakerRole records whether the agent or somebody else produced a
// document. It covers the main agent and each sub-agent, and extraction reads
// it to decide which claims are experience.
type SpeakerRole string

const (
	SpeakerAgent    SpeakerRole = "agent"
	SpeakerExternal SpeakerRole = "external"
)

// A Speaker is who produced a document.
type Speaker struct {
	// Name identifies the speaker to extraction, which resolves it to an
	// entity.
	Name string
	Role SpeakerRole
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

// Cover returns the range that covers r and o. A zero bound is unset, so it
// takes the bound of the other range, and the range that covers two ranges with
// no bound at all has none.
func (r TimeRange) Cover(o TimeRange) TimeRange {
	out := r
	if !o.Start.IsZero() && (out.Start.IsZero() || o.Start.Before(out.Start)) {
		out.Start = o.Start
	}
	if !o.End.IsZero() && (out.End.IsZero() || o.End.After(out.End)) {
		out.End = o.End
	}
	return out
}

// An EmbeddingFormat is the model that produced an embedding and the number of
// dimensions it produced. Embeddings are compared only within one format, so a
// partition that holds two formats returns correct results for both and never
// mixes them.
type EmbeddingFormat struct {
	Model      string
	Dimensions int
}

// An Embedding is a vector representing the meaning of a text, with the format
// that produced it.
type Embedding struct {
	Format EmbeddingFormat
	Vector []float32
}
