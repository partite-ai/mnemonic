package mnemonic

import (
	"context"

	"github.com/partite-ai/mnemonic/store"
)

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
// A scope is not stored. The application keeps its own scope configuration and
// passes it to every call that needs it, so a scope it stops passing stops
// taking work.
//
// A scope is sliced or unsliced, and [ScopeKind] gives the two kinds. A sliced
// scope that matches team gets two passes over a chunk tagged team:engineering
// and team:ui, and each pass writes its own facts. An unsliced scope gets one
// pass over that chunk, and it writes the facts of its own fixed tag.
//
// Match selects the content and Key tags it. They are separate keys, so a scope
// that matches team and is keyed audience tags its records audience:engineering.
//
// One unsliced scope with no Match processes all the content of a partition.
// That is the smallest configuration that produces long-term memory.
type Scope struct {
	ID ScopeID

	// Kind is how the scope divides the content it selects.
	Kind ScopeKind

	// Key is the tag key that every record of this scope takes. A sliced scope
	// takes the value of each pass from the document, and an unsliced scope
	// takes Value.
	//
	// A record keeps every tag of its source except the ones that hold this
	// key, which the tag of the scope replaces. Each pass reads the tags of
	// the document rather than what another scope produced, so two scopes may
	// share a key. What two scopes never share is the tag they apply: a recall
	// that names one tag would read the records of both, and a consolidation
	// group would hold the facts of both. No scope is stored, so mnemonic has
	// nothing to check a new one against and the application keeps to this.
	//
	// The key and the value of a scope hold for the life of its identity,
	// because every fact and every observation it produced carries that tag.
	// An identity that comes back with another tag strands them.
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
	// [WithModelProvider] gives the engine that provider.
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

// ClearScope removes the facts and the observations that one scope produced.
//
// It reaches the facts that extraction took from chunks and leaves the facts an
// application wrote: a clear is what a backfill undoes, and a backfill reads
// documents, so it could never write a fact that had no document behind it.
//
// It removes the work of the scope that has not run as well, because that work
// was planned against what the clear removes.
//
// A scope is not stored, so this removes nothing of the scope itself. An
// application that drops a scope from its configuration calls this to take what
// the scope produced with it.
func (e *Engine) ClearScope(ctx context.Context, p Partition, s Scope) error {
	return translate(e.store.Write(ctx, store.Partition(p), func(ctx context.Context, tx store.WriteTx) error {
		return tx.ClearScope(ctx, store.ScopeID(s.ID))
	}))
}

// toStore turns a scope into what the store reads.
func (s Scope) toStore() store.Scope {
	return store.Scope{
		ID:                        store.ScopeID(s.ID),
		Kind:                      store.ScopeKind(s.Kind),
		Key:                       s.Key,
		Value:                     s.Value,
		Match:                     s.Match,
		ExtractionInstructions:    s.ExtractionInstructions,
		ConsolidationInstructions: s.ConsolidationInstructions,
		ExtractionModel:           s.ExtractionModel,
		ConsolidationModel:        s.ConsolidationModel,
		Labels:                    sliceOf(s.Labels, storeLabel),
	}
}

// Check reports whether a scope has what its kind needs. Every call that takes
// scopes checks each one before reading any content.
//
// Every scope needs a Key, since every record it produces gets that key. A
// sliced scope needs a Match, whose values are its passes. An unsliced scope
// needs a Value, since the tag it applies is fixed.
func (s Scope) Check() error {
	return s.toStore().Check()
}

// storeScopes turns the scopes an application passed into what the store reads.
// It fails on the first one that is missing something its kind needs.
func storeScopes(scopes []Scope) ([]store.Scope, error) {
	out := make([]store.Scope, 0, len(scopes))
	for _, s := range scopes {
		held := s.toStore()
		if err := held.Check(); err != nil {
			return nil, err
		}
		out = append(out, held)
	}
	return out, nil
}

// storeLabel turns a label into what the store reads.
func storeLabel(l Label) store.Label {
	return store.Label{
		Key:         l.Key,
		Description: l.Description,
		Values: sliceOf(l.Values, func(v LabelValue) store.LabelValue {
			return store.LabelValue(v)
		}),
		Multiple: l.Multiple,
	}
}
