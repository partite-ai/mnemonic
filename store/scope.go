package store

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// ErrInvalidScope reports a scope that is missing something its kind needs.
// [Scope.Check] returns it.
var ErrInvalidScope = errors.New("mnemonic: invalid scope")

// A ScopeKind is how a scope divides the content that it selects. The two kinds
// select content in different ways, and each one reads the fields of [Scope]
// that its way needs.
type ScopeKind uint8

const (
	// ScopeSliced divides a scope's content by the values of
	// [Scope.Match]. It selects a document that has a tag with that key, and
	// processes the document once for each value. Each pass tags its records
	// with [Scope.Key] and the value of that pass, and [Scope.Value] is
	// unused.
	ScopeSliced ScopeKind = iota

	// ScopeUnsliced keeps a scope's content whole. It selects each
	// document that [Scope.Match] selects, processes it once, and tags every
	// record with [Scope.Key] and [Scope.Value].
	ScopeUnsliced
)

// A Scope selects content, tags every record it produces, and carries the
// instructions for extracting and consolidating that content.
//
// A scope is not stored. The application holds the configuration of its scopes
// and passes them to each call that reads them.
//
// A scope is sliced or unsliced, and [ScopeKind] gives the two kinds. A sliced
// scope that matches team gets two passes over a chunk tagged team:engineering
// and team:ui, and each pass writes its own facts. An unsliced scope gets one
// pass over that chunk, and it writes the facts of its own fixed tag.
//
// Match selects the content and Key tags it. They are separate keys, so a scope
// that matches team and is keyed audience tags its records audience:engineering.
type Scope struct {
	ID ScopeID

	// Kind is how the scope divides the content it selects.
	Kind ScopeKind

	// Key is the tag key every record of this scope gets. For a sliced scope
	// the value comes from the document; for an unsliced scope it is Value.
	//
	// A record keeps every tag of its source except those with this key, which
	// the scope's own tag replaces. Each pass reads the document's tags, not
	// what another scope produced, so two scopes may share a key. They must
	// never produce the same tag.
	//
	// The key cannot change for a given scope ID, because the facts and
	// observations it already produced carry that key.
	Key string

	// Value is the tag value that an unsliced scope applies with Key. A sliced
	// scope takes the value of each pass from the document, so it holds none
	// and this is empty.
	Value string

	// Match is the tag key that selects the documents of this scope: a document
	// is selected when it has a tag with this key.
	//
	// A sliced scope must set it, and the values of that key on a document are
	// the passes it gets. An unsliced scope may leave it empty, which selects
	// every document of the partition.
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
}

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

// Selects reports whether this scope selects a document with these tags. It
// looks only at [Scope.Match]: a document is selected when it has a tag with
// that key.
//
// An empty Match selects every document, which only an unsliced scope may do.
// [Scope.Check] rejects a sliced scope with no Match.
func (s Scope) Selects(tags []Tag) bool {
	if s.Match == "" {
		return true
	}
	for _, t := range tags {
		if t.Key == s.Match {
			return true
		}
	}
	return false
}

// Check reports whether a scope has what its kind needs.
//
// Every scope needs a Key, since every record it produces gets that key. A
// sliced scope needs a Match, whose values are its passes. An unsliced scope
// needs a Value, since the tag it applies is fixed.
func (s Scope) Check() error {
	if s.Key == "" {
		return fmt.Errorf("%w: a scope with no key", ErrInvalidScope)
	}
	switch s.Kind {
	case ScopeSliced:
		if s.Match == "" {
			return fmt.Errorf("%w: a sliced scope with no match", ErrInvalidScope)
		}
		if s.Value != "" {
			return fmt.Errorf("%w: a sliced scope with the value %q, which only an unsliced scope holds",
				ErrInvalidScope, s.Value)
		}
	case ScopeUnsliced:
		if s.Value == "" {
			return fmt.Errorf("%w: an unsliced scope with no value", ErrInvalidScope)
		}
	default:
		return fmt.Errorf("%w: a scope of kind %d", ErrInvalidScope, s.Kind)
	}
	return nil
}

// A ScopeWriter runs the operations that name one scope.
//
// A scope is not stored. The application keeps its own scope configuration and
// passes it in, and these are the operations that take one.
type ScopeWriter interface {
	// ClearScope removes the facts and the observations of the scope.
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
	ClearScope(ctx context.Context, id ScopeID) error

	// BackfillScope queues the extraction of the content that the partition
	// held before the scope: every chunk of every document that the scope
	// selects, among the documents a planning run has already read. A document
	// said before from is left out, and a zero from takes every document.
	//
	// A scope selects a document the same way a planning run does: the document
	// has a tag with the scope's key's match.
	//
	// A row that is there already stands, so a second call queues nothing new.
	BackfillScope(ctx context.Context, s Scope, from time.Time) error
}

// A ScopePass is one scope and one value of that scope's key. It is the unit of
// extraction work: mnemonic processes a chunk once for each pass its tags
// select.
type ScopePass struct {
	Scope ScopeID

	// Value is the value that the pass applies with its scope's key. It
	// comes from the source document for a sliced scope, and it is
	// [Scope.Value] for an unsliced scope.
	Value string
}
