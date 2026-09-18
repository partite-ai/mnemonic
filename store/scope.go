package store

import (
	"context"
	"strings"
	"time"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mnemonic/page"
)

// A ScopeKind is how a scope divides the content that it selects. The two kinds
// select content in different ways, and each one reads the fields of [Scope]
// that its way needs.
type ScopeKind uint8

const (
	// ScopeSliced divides the content of a scope by the values of its key. A
	// sliced scope selects a document that holds a tag with [Scope.Key], and
	// mnemonic processes that document one time for each value of the key. It
	// reads no [Scope.Match] and holds no [Scope.Value].
	ScopeSliced ScopeKind = iota

	// ScopeUnsliced keeps the content of a scope whole. An unsliced scope
	// selects each document that [Scope.Match] matches, mnemonic processes
	// that document one time, and every record of the scope takes [Scope.Key]
	// and [Scope.Value] as its scope tag.
	ScopeUnsliced
)

// A Scope is a configuration record in a partition. It selects content, it
// applies one tag to every record it produces, and it holds the instructions
// that control extraction and consolidation over that content.
//
// A scope is sliced or unsliced, and [ScopeKind] gives the two kinds. A sliced
// scope tagged team gets two passes over a chunk tagged team:engineering and
// team:ui, and each pass writes its own facts. An unsliced scope gets one pass
// over that chunk, and it writes the facts of its own fixed tag.
type Scope struct {
	ID ScopeID

	// Name is what a person calls this scope, and Description says what it is
	// for. Mnemonic reads neither: they are what an application shows, and
	// what [ScopeReader.ListScopes] searches.
	Name        string
	Description string

	// Kind is how the scope divides the content it selects.
	Kind ScopeKind

	// Key is the tag key this scope declares. A sliced scope slices the
	// content it selects by the values of this key. An unsliced scope applies
	// this key with Value.
	//
	// A scope keeps the key it was created with, because the facts and the
	// observations it produced carry that key in their tags.
	Key string

	// Value is the tag value that an unsliced scope applies with Key. A sliced
	// scope takes the value of each pass from the document, so it holds none
	// and this is empty.
	//
	// Key and Value together are unique in a partition, so two unsliced scopes
	// share a key when their values differ, and a partition holds one sliced
	// scope for each key.
	Value string

	// Match selects the documents of an unsliced scope. It is compared with
	// the start of a tag, and a tag is read for this as its key, a colon and
	// its value. The scope selects a document when one tag of that document
	// starts with Match, and an empty Match selects every document.
	//
	// A Match of "team:" selects a document that holds any tag with the key
	// team, and a Match of "team:eng" selects one tagged team:engineering. A
	// Match that holds no colon is compared across the colon, so "team" also
	// selects a document tagged teamwork:friday.
	//
	// A sliced scope selects by Key and holds no Match.
	Match string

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

	// ExtractionModel and ConsolidationModel are the model ids that mnemonic
	// gives the model provider when it runs the work of each layer. Both are
	// empty for a scope that names none, and the provider then chooses.
	//
	// Two scopes share one extraction call when they share the id as well as
	// the instructions and the vocabulary, because the call is one request to
	// one model.
	ExtractionModel    string
	ConsolidationModel string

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

	// ExtractionEnabled and ConsolidationEnabled state whether each layer reads
	// this scope. A scope is written with both on, and [ScopeUpdate] turns
	// either off.
	//
	// A layer that is off takes no new work. No chunk waits for the extraction
	// of a scope whose extraction is off, and a written fact gets no row in a
	// scope whose consolidation is off. The work the scope already holds stays
	// in the store: the chunks that wait for its extraction, the facts that
	// wait for its consolidation, and its observations that lost a fact. No
	// planner plans that work and no job reads it, and it runs when the layer
	// is on again. The records the scope produced stay, and a recall returns
	// them.
	ExtractionEnabled    bool
	ConsolidationEnabled bool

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
// The kind of a scope, its key and its value are absent from it. A scope keeps
// all three for its whole life, because every record it produced carries the
// tag they make. The state of its backfill and the times of its record are
// absent as well: a backfill moves its own state, and the store writes the
// times.
type ScopeUpdate struct {
	Name        optional.Optional[string]
	Description optional.Optional[string]

	// Match replaces the match prefix of an unsliced scope, which no record
	// carries. It applies to the documents that ingest reads after it, and a
	// reprocess reads the content of the scope again under the new prefix. A
	// store refuses it for a sliced scope.
	Match optional.Optional[string]

	ExtractionInstructions    optional.Optional[string]
	ConsolidationInstructions optional.Optional[string]

	ExtractionModel    optional.Optional[string]
	ConsolidationModel optional.Optional[string]

	// Labels replaces the whole vocabulary of the scope. An empty slice takes
	// its labels away, and a Labels that is not set leaves them.
	Labels optional.Optional[[]Label] `modelg:"converter:json"`

	// ExtractionEnabled and ConsolidationEnabled turn each layer of the scope
	// on or off. [Scope.ExtractionEnabled] gives what each one means.
	ExtractionEnabled    optional.Optional[bool]
	ConsolidationEnabled optional.Optional[bool]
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

// Selects reports whether a scope of kind [ScopeUnsliced] selects a document
// with these tags. It reads [Scope.Match] and nothing else, so it returns true
// for every document when Match is empty.
//
// It is meaningless for a sliced scope, which selects by [Scope.Key].
func (s Scope) Selects(tags []Tag) bool {
	if s.Match == "" {
		return true
	}
	for _, t := range tags {
		if strings.HasPrefix(t.Key+":"+t.Value, s.Match) {
			return true
		}
	}
	return false
}

// A ScopeReader reads scopes.
type ScopeReader interface {
	// Scopes returns every scope of the partition. It returns an empty result
	// for a partition that does not exist.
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
	// of the record. It returns [ErrNotFound] when the partition does not
	// exist, and [ErrDuplicateScopeKey] when the partition already holds a
	// scope with that key and that value.
	CreateScope(ctx context.Context, s Scope) (ScopeID, error)

	// UpdateScope writes the fields that u sets on the scope that id names, and
	// leaves every other field as it is. It writes the time of the change, and
	// it returns [ErrNotFound] when the partition holds no such scope.
	//
	// It refuses a [ScopeUpdate.Match] on a scope of kind [ScopeSliced], which
	// selects by its key and holds no match prefix.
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
	// A scope selects a document as ingest does in [DocumentWriter.PutChunks]:
	// a sliced scope selects a document that holds a tag with its key, and an
	// unsliced scope selects a document that its match prefix matches. A scope
	// that is not enabled selects no document, and its position stays where it
	// is.
	BackfillScope(ctx context.Context, id ScopeID, after DocumentID) error
}

// A ScopePass is one scope and one value of that scope's key. It is the unit of
// extraction work: mnemonic processes a chunk once for each pass its tags
// select.
type ScopePass struct {
	Scope ScopeID

	// Value is the value that the pass applies with the key of its scope. It
	// comes from the source document for a sliced scope, and it is
	// [Scope.Value] for an unsliced scope.
	Value string
}
