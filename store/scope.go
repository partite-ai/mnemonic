package store

import (
	"context"
	"time"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mnemonic/page"
)

// A Scope is a configuration record in a partition. It declares one tag key,
// and it holds the instructions that control extraction and consolidation under
// that key.
//
// A chunk falls in a scope when it holds a tag with that key, and mnemonic
// processes the chunk once for each value of the key. A chunk tagged
// team:engineering and team:ui therefore gets two passes under the Team scope,
// and each pass writes its own facts.
//
// Every partition holds a global scope, which takes every document and reads no
// tag key. [Scope.IsGlobal] reports it. The global scope cannot be removed, and
// an application that does not want it turns it off with [ScopeUpdate.Enabled].
type Scope struct {
	ID ScopeID

	// Name is what a person calls this scope, and Description says what it is
	// for. Mnemonic reads neither: they are what an application shows, and
	// what [ScopeReader.ListScopes] searches.
	Name        string
	Description string

	// Key is the tag key this scope declares. It is [ScopeTagKey] for the
	// global scope. A scope keeps the key it was created with, because the
	// facts and the observations it produced carry that key in their tags.
	Key string

	// ExtractionInstructions and ConsolidationInstructions are added to the
	// prompt of their layer. Mnemonic supplies the part that makes the layer
	// work, and this text adds what else to attend to. A scope that supplies
	// neither behaves as the default.
	//
	// Two scopes with the same extraction instructions share one call, and
	// mnemonic writes the facts of both from it. Naming a subject here takes a
	// scope out of that group, so an application that configures nothing pays
	// one extraction call for each chunk however many scopes it declares.
	ExtractionInstructions    string
	ConsolidationInstructions string

	// Labels is the controlled vocabulary that extraction puts on the facts of
	// this scope. It is empty for a scope that declares none, and extraction
	// then labels nothing.
	//
	// A label that extraction chooses becomes an entity of the fact. A recall
	// then reaches a labelled fact through the graph, in the way it reaches a
	// fact through any other entity, and no index of its own is needed.
	//
	// Two scopes share one extraction call when they supply the same
	// instructions and the same vocabulary. A vocabulary of its own therefore
	// takes a scope out of that group, in the way that naming a subject in the
	// instructions does.
	Labels []Label

	// Enabled states whether extraction and consolidation read this scope. A
	// scope is written enabled, and [ScopeUpdate.Enabled] turns it off.
	//
	// A scope that is not enabled selects no chunk and no written fact, so an
	// ingest writes no work for it. The work it already holds stays in the
	// store: the chunks that wait for its extraction, the facts that wait for
	// its consolidation, and its observations that lost a fact. No planner
	// plans that work and no job reads it, and it runs when the scope is
	// enabled again. The records the scope produced stay, and a recall
	// returns them.
	//
	// The global scope cannot be removed, and this is how an application turns
	// it off.
	Enabled bool

	// IngestWatermark is the highest document identity in the partition at the
	// moment this scope was written, or at the moment a clear returned it to
	// the start. A document above it arrived after that, so ingest already
	// covers it for this scope.
	//
	// BackfillPosition is how far a backfill has queued. A backfill queues
	// everything up to the watermark in one commit, so the position is zero
	// until then and the watermark after it. A watermark of zero is a scope
	// written into a partition that held no document. The store maintains
	// both.
	IngestWatermark  DocumentID
	BackfillPosition DocumentID

	// CreatedAt is when the scope was written, and UpdatedAt when its record
	// last changed. The store writes both, and a backfill that moves the
	// position changes neither.
	CreatedAt time.Time
	UpdatedAt time.Time
}

// A ScopeUpdate is what an application changes on a scope. A field it does not
// set stays as it is, so a caller writes the name of a scope without reading
// the scope first and without replacing anything else.
//
// The key of a scope, the state of its backfill and the times of its record are
// absent from it. A scope keeps the key it was created with, because the facts
// and the observations it produced carry that key in their tags. A backfill
// moves its own state, and the store writes the times.
type ScopeUpdate struct {
	Name        optional.Optional[string]
	Description optional.Optional[string]

	ExtractionInstructions    optional.Optional[string]
	ConsolidationInstructions optional.Optional[string]

	// Labels replaces the whole vocabulary of the scope. An empty slice takes
	// its labels away, and a Labels that is not set leaves them.
	Labels optional.Optional[[]Label] `modelg:"converter:json"`

	// Enabled turns extraction and consolidation of the scope on or off.
	// [Scope.Enabled] gives what each one means.
	Enabled optional.Optional[bool]
}

// A ScopeSort is what a list of scopes is ordered by.
type ScopeSort int

const (
	// ScopeByName orders by the name of a scope, which is the zero value.
	ScopeByName ScopeSort = iota

	// ScopeByCreated orders by the time a scope was written.
	ScopeByCreated
)

// A ScopeSearch is what a list of scopes takes: where the page starts, how many
// scopes it holds, what they are ordered by, and text to search for.
//
// The search matches the name and the description of a scope and no other
// field: the key is a machine value, and the instructions are a prompt. A store
// matches it in whatever way it searches text.
type ScopeSearch = page.Parameters[ScopeSort]

// A Label is one attribute that extraction puts on the facts of a scope, and
// the values it takes. The vocabulary is controlled: a fact holds a value of
// Values or no value for this key.
type Label struct {
	// Key names the attribute, such as "topic" or "sentiment".
	Key string

	// Description states what the attribute means, for a model to read. It is
	// optional.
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

// IsGlobal reports whether this is the global scope of its partition. The
// global scope takes every document, whatever its tags, and tags what it
// produces with [ScopeTagKey] and [ScopeGlobal].
func (s Scope) IsGlobal() bool { return s.Key == ScopeTagKey }

// A ScopeReader reads scopes.
type ScopeReader interface {
	// Scopes returns every scope of the partition, including the global scope.
	// It returns an empty result for a partition that does not exist.
	//
	// The work that runs over the scopes of a partition reads this, so it
	// takes no filter and no page.
	Scopes(ctx context.Context) ([]Scope, error)

	// Scope returns the scope that id names, and [ErrNotFound] when the
	// partition of the transaction holds no such scope.
	Scope(ctx context.Context, id ScopeID) (Scope, error)

	// ListScopes returns one page of the scopes of the partition.
	//
	// A store orders them by something unique, so one cursor names one scope
	// and a page neither repeats a scope nor passes one over.
	ListScopes(ctx context.Context, p ScopeSearch) (page.Set[Scope], error)

	// CountScopes returns how many scopes of the partition the search matches,
	// over every page. It reads the search and nothing else.
	CountScopes(ctx context.Context, p ScopeSearch) (int, error)
}

// A ScopeWriter creates and removes scopes, and queues their backfill.
type ScopeWriter interface {
	// CreateScope writes a scope and returns its identity. It writes the times
	// of the record, and it returns [ErrDuplicateScopeKey] when the partition
	// already holds a scope with that key.
	CreateScope(ctx context.Context, s Scope) (ScopeID, error)

	// UpdateScope writes the fields that u sets on the scope that id names, and
	// leaves every other field as it is. It writes the time of the change, and
	// it returns [ErrNotFound] when the partition holds no such scope.
	UpdateScope(ctx context.Context, id ScopeID, u ScopeUpdate) error

	// DeleteScope removes the scope record. Facts, observations and conclusions
	// the scope produced remain, and their scope tag keeps them reachable. A
	// caller that wants them gone clears them first.
	DeleteScope(ctx context.Context, id ScopeID) error

	// ClearScope removes the facts and the observations of the scope, and
	// returns the backfill to its start.
	//
	// It reaches the facts that extraction took from chunks and leaves the
	// facts an application wrote. A clear is what a backfill undoes, and a
	// backfill reads the documents of the partition, so it could never write a
	// fact that had no document behind it.
	//
	// It removes the work of the scope that has not run as well: the chunks
	// that wait for its extraction, the extraction jobs that hold them, and the
	// merge jobs that hold the conflicts of its facts. That work was planned
	// against what the clear removes, and an extraction job that ran after the
	// clear would write a second set of facts beside the one the backfill
	// writes. A job that also holds the chunks of another scope is removed, and
	// the rows of that scope return to the pending set.
	//
	// An entity that a fact of the scope named stays while another fact names
	// it, and goes with its last fact.
	//
	// It returns the backfill of the scope to the start and records the highest
	// document identity the partition holds, so a backfill that follows reads
	// what came before the clear and no document twice.
	ClearScope(ctx context.Context, id ScopeID) error

	// BackfillScope queues the extraction of the content that the partition
	// held before the scope. It writes a row of the pending set for each chunk
	// of each document the scope selects whose identity is above the backfill
	// position and above after, and at or below the ingest watermark. It then
	// sets the position to the watermark, in the same commit, so a second call
	// queues nothing.
	//
	// A scope selects a document as ingest does in [DocumentWriter.PutChunks].
	// A scope that is not enabled selects no document, and its position stays
	// where it is.
	BackfillScope(ctx context.Context, id ScopeID, after DocumentID) error
}

// A ScopePass is one scope and one value of that scope's key. It is the unit of
// extraction work: mnemonic processes a chunk once for each pass its tags
// select.
type ScopePass struct {
	Scope ScopeID

	// Value is the value of the scope's tag key on the source document. It is
	// [ScopeGlobal] for the global scope.
	Value string
}
