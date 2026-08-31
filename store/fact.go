package store

import (
	"context"
	"time"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mnemonic/page"
)

// A Fact is one claim in a distilled form. Extraction reads a chunk and writes
// the claims it finds, resolved so that each claim is self-contained and reads
// correctly away from its chunk. An application can also write a fact
// directly.
type Fact struct {
	ID   FactID
	Text string

	Class  Class
	Origin Origin

	// State says whether this fact still stands on its own. A merged fact is
	// one that another fact replaces, and no arm of a recall returns it.
	State FactState

	// MergedInto is the fact that replaced this one, and MergedReason is what
	// the call that decided it gave for the decision. Both are set for a fact
	// whose state is [FactMerged] and empty for every other fact.
	//
	// A merge replaces one fact with one other, and that fact can be replaced
	// in its turn, so the links form a chain. The end of a chain is the fact a
	// recall returns, and following the links back from it reaches every
	// version of the claim that was written.
	//
	// MergedInto is zero once the fact it named is removed.
	MergedInto   FactID
	MergedReason string

	// ObservedAt is the time of the document this fact came from.
	ObservedAt time.Time

	// Period is when the claim holds. Most facts have none: "Bob speaks
	// Portuguese" has no period, and "Bob was in Rome last week" has one.
	//
	Period TimeRange

	// Chunk is the chunk this fact was extracted from. It is zero for a fact
	// the application wrote.
	Chunk ChunkID

	// Tags are the tags of the source chunk, minus every tag that holds the key
	// of this fact's scope with a different value.
	Tags []Tag

	// Scope is the scope of the pass that produced this fact. It is zero once
	// that scope is removed. The scope tag stays in Tags either way.
	Scope ScopeID

	// Entities are the things this claim names.
	Entities []EntityID

	// Tokens is what this fact costs against a budget, as the token estimate
	// of mnemonic measured it when the fact was written.
	Tokens int
}

// A FactSort is what a list of facts is ordered by.
type FactSort int

const (
	// FactByObserved orders by when the content that states the fact was said,
	// which is the zero value.
	FactByObserved FactSort = iota

	// FactByWritten orders by when mnemonic wrote the fact, which is the order
	// the facts of a partition arrived in.
	FactByWritten
)

// A FactSearch is what a list of facts takes: where the page starts, how many
// facts it holds, what they are ordered by, and what narrows them.
//
// The search matches the text of a fact. A fact states one claim in words of
// its own, so the search reads those words and nothing of the content the claim
// came from.
type FactSearch struct {
	page.Parameters[FactSort]

	// Tag narrows to the facts that carry one tag, Origin to the facts a
	// participant stated or extraction inferred, and State to the facts that
	// stand on their own or the ones another fact replaced. A State that is not
	// set takes every fact, merged ones as well, because a list is how an
	// application reads what memory holds and not what a recall returns.
	Tag    optional.Optional[Tag]
	Origin optional.Optional[Origin]
	State  optional.Optional[FactState]

	// Document narrows to the facts that extraction took from one document, and
	// Conversation to the facts it took from any document of one conversation.
	// A fact an application wrote comes from neither, so it is absent from a
	// list that sets either.
	Document     optional.Optional[DocumentID]
	Conversation optional.Optional[ConversationID]
}

// An UnconsolidatedFact is one fact that consolidation has not read, with the
// embedding it holds in the format the read asked for.
type UnconsolidatedFact struct {
	Fact

	// Embedding is what the fact holds in that format. Its vector is empty for
	// a fact that holds none.
	Embedding Embedding
}

// A FactReader reads facts and the work that is pending on them.
type FactReader interface {
	// Facts returns the facts named, and omits an identity it does not find.
	Facts(ctx context.Context, ids []FactID) ([]Fact, error)

	// UnconsolidatedFacts returns up to limit facts of one consolidation group
	// that consolidation has not read, oldest first, whose id is above after
	// and at or below the watermark. A fact is consolidated one time.
	//
	// Each fact comes back with the embedding it holds in the format given. A
	// pass orders the facts it reads by meaning, so it reads the vector of a
	// fact with the fact. A fact that holds no embedding in that format comes
	// back with an empty one, and a zero format reads none at all.
	//
	// A pass reads it from an after of zero, and again from the highest fact
	// it holds to keep the pool of the group full while it spends the group.
	UnconsolidatedFacts(ctx context.Context, g ConsolidationGroup, after, watermark FactID, limit int, f EmbeddingFormat) ([]UnconsolidatedFact, error)

	// HighestFact returns the largest fact id the scope holds, over every fact
	// and not the pending ones alone. It is the watermark of a consolidation
	// pass: a fact written after the pass began is above it and waits for the
	// next pass, so a pass over a store that is still written to ends.
	HighestFact(ctx context.Context, scope ScopeID) (FactID, error)

	// ListFacts returns one page of the facts of the partition.
	//
	// A store orders them by something unique, so one cursor names one fact and
	// a page neither repeats a fact nor passes one over.
	ListFacts(ctx context.Context, p FactSearch) (page.Set[Fact], error)

	// CountFacts returns how many facts of the partition the search matches,
	// over every page. It reads what narrows the search and nothing else.
	CountFacts(ctx context.Context, p FactSearch) (int, error)

	// FactsOfChunks returns the active facts that were extracted from the
	// chunks named, oldest first. A merged fact is absent: another fact
	// replaces it, so nothing reads it again.
	//
	// The merge job reads it for the chunks of one window, which puts the fact
	// of a turn beside the fact that a later turn added detail to.
	FactsOfChunks(ctx context.Context, chunks []ChunkID) ([]Fact, error)
}

// A ConsolidationReset states which facts return to the pending set. A fact is
// pending until consolidation reads it or a model refuses it, and a reset
// removes those marks.
type ConsolidationReset int

const (
	// ResetRefused covers the facts a model or its provider refused, which is
	// the zero value. It is how consolidation reads again what it once could
	// not.
	//
	// The observations of the partition stay as they are. A refused fact is in
	// none of them, so a later pass adds it to the observations that exist.
	ResetRefused ConsolidationReset = iota

	// ResetAll covers every fact consolidation read, with the refused ones. It
	// is how one set of facts is consolidated a second time, under
	// instructions or a model that changed.
	//
	// A caller removes the observations of the partition in the same write.
	// The facts are consolidated from the start, so an observation that stayed
	// would take a second copy of what it already holds.
	ResetAll
)

// A FactWriter writes facts and moves them through the work that follows.
type FactWriter interface {
	// PutFacts writes the facts given and returns their identities in the order given.
	//
	// The links of each fact to its entities are written with it, and they
	// raise the counts of those entities. It returns [ErrNotFound], and writes
	// nothing, when a fact links to an entity that is not an entity of the
	// partition.
	PutFacts(ctx context.Context, scope ScopeID, facts []FactInput) ([]FactID, error)

	// MarkConsolidated takes facts out of the pending set. Mnemonic calls it in
	// the same transaction that writes the observations they produced, so
	// nothing writes an observation without marking its facts.
	//
	// It marks the facts that an observation took and no other. A fact that a
	// call read and put under nothing is still pending, and a later pass reads
	// it again.
	MarkConsolidated(ctx context.Context, ids []FactID) error

	// MarkPending puts facts back in the pending set, which is what
	// [FactWriter.MarkConsolidated] took them out of. A later batch of the same
	// pass reads them again.
	//
	// Consolidation calls it for the facts of an observation that a split or a
	// merge ended and that no observation it wrote took over. Those facts were
	// marked when the observation that held them was written, and nothing else
	// returns them: a pass reads the facts that are pending, and a fact that is
	// under no observation and not pending is read by nothing.
	//
	// It leaves a fact that a model refused as it is. Such a fact left the
	// pending set with the reason recorded on it, and
	// [FactWriter.ResetConsolidationStatus] is what returns those.
	MarkPending(ctx context.Context, ids []FactID) error

	// MarkMerged sets the state of each fact to [FactMerged], which takes it
	// out of every arm of a recall, and records the fact that replaced it. The
	// row remains, and its links are unchanged.
	//
	// A fact that is already merged stays as it is, so two calls over one fact
	// have the result of one.
	MarkMerged(ctx context.Context, m []FactMerge) error

	// RefuseFactConsolidation takes a fact out of the pending set, with the
	// reason a model or its provider refused it. The fact itself remains:
	// recall returns it and its links are unchanged, but it is in no
	// observation.
	//
	// A [ResetRefused] reset returns such a fact to the pending set.
	RefuseFactConsolidation(ctx context.Context, id FactID, reason string) error

	// ResetConsolidationStatus returns facts of the partition to the pending
	// set, and reports how many it returned. [ConsolidationReset] states which
	// facts it covers.
	//
	// The facts themselves are unchanged. This removes the mark that says
	// consolidation read a fact and the mark that says a model refused one, so
	// a later pass reads the fact again.
	ResetConsolidationStatus(ctx context.Context, what ConsolidationReset) (int, error)

	// DeleteFacts removes facts, and marks every observation that held one of
	// them dirty in the same write.
	//
	// It keeps each chain of merged facts whole. A merged fact that stays and
	// names a fact that goes is written to name the first fact down its chain
	// that stays, and it keeps its reason. When the chain ends inside the
	// removal, the fact is made active again. A merged fact that named a fact
	// that is gone would otherwise be returned by no recall, and nothing would
	// be returned in its place.
	DeleteFacts(ctx context.Context, ids []FactID) error

	// DeleteFactsByTag removes every fact in the partition that holds the tag,
	// the way DeleteFacts removes facts, and reports how many it removed. It
	// also removes facts the application wrote, which removing a document does
	// not.
	DeleteFactsByTag(ctx context.Context, t Tag) (int, error)
}

// A FactInput is a fact to write. Mnemonic assigns the identity.
type FactInput struct {
	// Chunk is the chunk this fact came from, and it is zero for a fact the
	// application composed. Removing that chunk removes the fact.
	//
	// One extraction call reads a batch of chunks, so the facts of one call
	// name several. A fact names the last chunk of the batch it drew on, which
	// is where the claim is complete.
	Chunk ChunkID

	Text       string
	Tokens     int
	Class      Class
	Origin     Origin
	ObservedAt time.Time
	Period     TimeRange
	Tags       []Tag
	Entities   []EntityID

	// Embeddings are optional, and a record can be written before one is
	// computed. A record holds one for each format its engine writes, and a
	// comparison runs inside one format.
	Embeddings []Embedding
}

// A FactMerge states that one fact replaces another.
type FactMerge struct {
	// Fact is the fact to mark merged, and Into is the fact that replaces it.
	// Into is a fact of the same scope, and it can itself be merged later.
	Fact FactID
	Into FactID

	// Reason is what the call gave for the decision, for a person reading it
	// later. Nothing in mnemonic reads it.
	Reason string
}
