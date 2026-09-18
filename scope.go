package mnemonic

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mnemonic/page"
	"github.com/partite-ai/mnemonic/store"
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
//
// A partition holds no scope until the application creates one. A partition
// with one unsliced scope whose match prefix is empty processes all of its
// content in that scope, which is the least configuration that produces
// long-term memory.
type Scope struct {
	ID ScopeID

	// Name is what a person calls this scope, and Description says what it is
	// for. Mnemonic reads neither: they are what an application shows, and
	// what [Engine.Scopes] searches.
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

	// CreatedAt is when the scope was written, and UpdatedAt when its record
	// last changed. A backfill that moves through the content changes neither.
	CreatedAt time.Time
	UpdatedAt time.Time
}

// A ScopeCreateInput is a scope to create. The engine assigns the identity and
// the times, and a scope is created enabled.
type ScopeCreateInput struct {
	// Name and Description are the ones of [Scope]. Name is required.
	Name        string
	Description string

	// Kind is the one of [Scope]. The zero value is [ScopeSliced], so a caller
	// that supplies a Key alone creates a sliced scope.
	Kind ScopeKind

	// Key is the tag key the scope declares. It is required, it has no white
	// space at its start or its end, and a scope keeps it for its whole life.
	Key string

	// Value is the tag value that an unsliced scope applies with Key. It is
	// required for [ScopeUnsliced], it has no white space at its start or its
	// end, and a sliced scope leaves it empty.
	Value string

	// Match is the match prefix of an unsliced scope, which [Scope.Match]
	// gives. An empty Match selects every document. A sliced scope leaves it
	// empty.
	Match string

	// ExtractionInstructions, ConsolidationInstructions, ExtractionModel,
	// ConsolidationModel and Labels are the ones of [Scope].
	ExtractionInstructions    string
	ConsolidationInstructions string
	ExtractionModel           string
	ConsolidationModel        string
	Labels                    []Label
}

// A ScopeUpdate is what an application changes on a scope. A field it does not
// set stays as it is, so a caller writes the name of a scope without reading
// the scope first and without replacing anything else.
//
// The kind of a scope, its key and its value are absent from it. A scope keeps
// all three for its whole life, because every record it produced carries the
// tag they make. An application that wants another tag creates a second scope.
// The times of the record are absent as well, and the engine writes them.
type ScopeUpdate struct {
	Name        optional.Optional[string]
	Description optional.Optional[string]

	// Match replaces the match prefix of an unsliced scope, which no record
	// carries. It applies to the documents that ingest reads after it, and
	// [Engine.ReprocessScope] reads the content of the scope again under the
	// new prefix. It is refused for a sliced scope, which selects by its key.
	Match optional.Optional[string]

	ExtractionInstructions    optional.Optional[string]
	ConsolidationInstructions optional.Optional[string]

	// ExtractionModel and ConsolidationModel replace the model ids of [Scope].
	// Each one applies to the work of its layer that runs after it.
	ExtractionModel    optional.Optional[string]
	ConsolidationModel optional.Optional[string]

	// Labels replaces the whole vocabulary of the scope. An empty slice takes
	// its labels away, and a Labels that is not set leaves them.
	Labels optional.Optional[[]Label]

	// ExtractionEnabled and ConsolidationEnabled turn each layer of the scope
	// on or off. [Scope.ExtractionEnabled] gives what each one means.
	ExtractionEnabled    optional.Optional[bool]
	ConsolidationEnabled optional.Optional[bool]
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
// field: the key is a machine value, and the instructions are a prompt.
type ScopeSearch = page.Parameters[ScopeSort]

// CreateScope creates a new scope in a partition and returns it.
//
// It returns [ErrNotFound] when the partition does not exist, and
// [ErrDuplicateScopeKey] when the partition already holds a scope that applies
// that key and that value. A key or a value with white space at its start or
// its end is refused.
func (e *Engine) CreateScope(ctx context.Context, p Partition, s ScopeCreateInput) (Scope, error) {
	if err := checkScope(s); err != nil {
		return Scope{}, err
	}
	var out Scope
	err := e.store.Write(ctx, store.Partition(p), func(ctx context.Context, tx store.WriteTx) error {
		id, err := tx.CreateScope(ctx, store.Scope{
			Name:                      s.Name,
			Description:               s.Description,
			Kind:                      store.ScopeKind(s.Kind),
			Key:                       s.Key,
			Value:                     s.Value,
			Match:                     s.Match,
			ExtractionInstructions:    s.ExtractionInstructions,
			ConsolidationInstructions: s.ConsolidationInstructions,
			ExtractionModel:           s.ExtractionModel,
			ConsolidationModel:        s.ConsolidationModel,
			Labels:                    sliceOf(s.Labels, storeLabel),
		})
		if err != nil {
			return err
		}
		held, err := tx.Scope(ctx, id)
		out = scopeOf(held)
		return err
	})
	return out, translate(err)
}

// UpdateScope updates an existing scope. It returns [ErrNotFound] when the
// partition holds no such scope.
//
// A change to the instructions applies only to content that extraction and
// consolidation read after it. [Engine.ReprocessScope] writes the records of
// the scope again.
//
// [ScopeUpdate.Enabled] turns extraction and consolidation of the scope on or
// off, and [Scope.Enabled] states what a scope that is off keeps.
func (e *Engine) UpdateScope(ctx context.Context, p Partition, id ScopeID, u ScopeUpdate) (Scope, error) {
	if id == 0 {
		return Scope{}, errors.New("mnemonic: an update of no scope")
	}
	if u.Name.IsSet() && strings.TrimSpace(u.Name.Value()) == "" {
		return Scope{}, errors.New("mnemonic: a scope with no name")
	}
	var out Scope
	err := e.store.Write(ctx, store.Partition(p), func(ctx context.Context, tx store.WriteTx) error {
		if err := tx.UpdateScope(ctx, store.ScopeID(id), u.toStore()); err != nil {
			return err
		}
		held, err := tx.Scope(ctx, store.ScopeID(id))
		out = scopeOf(held)
		return err
	})
	return out, translate(err)
}

// DeleteScope removes the scope record. The facts and the observations it
// produced stay, so an application that wants them gone should call
// [Engine.ClearScope] first. An application that wants to stop the work of a
// scope and keep its records turns the scope off with [ScopeUpdate.Enabled].
//
// It returns [ErrNotFound] when the partition holds no such scope.
func (e *Engine) DeleteScope(ctx context.Context, p Partition, id ScopeID) error {
	return translate(e.store.Write(ctx, store.Partition(p), func(ctx context.Context, tx store.WriteTx) error {
		if _, err := tx.Scope(ctx, store.ScopeID(id)); err != nil {
			return err
		}
		return tx.DeleteScope(ctx, store.ScopeID(id))
	}))
}

// ClearScope removes the facts and observations that the scope produced, and
// returns its backfill to the start. The scope record stays.
func (e *Engine) ClearScope(ctx context.Context, p Partition, id ScopeID) error {
	return translate(e.store.Write(ctx, store.Partition(p), func(ctx context.Context, tx store.WriteTx) error {
		if _, err := tx.Scope(ctx, store.ScopeID(id)); err != nil {
			return err
		}
		return tx.ClearScope(ctx, store.ScopeID(id))
	}))
}

// Scope returns one scope of a partition, and [ErrNotFound] when the partition
// holds no such scope.
func (e *Engine) Scope(ctx context.Context, p Partition, id ScopeID) (Scope, error) {
	var out Scope
	err := e.store.Read(ctx, store.Partition(p), func(ctx context.Context, tx store.ReadTx) error {
		held, err := tx.Scope(ctx, store.ScopeID(id))
		out = scopeOf(held)
		return err
	})
	return out, translate(err)
}

// Scopes returns one page of the scopes of a partition.
//
// The search reads the name and the description of a scope and no other field.
// A caller reads the next page by passing back the cursor of this one, and it
// stops when [page.Set.Last] is true.
func (e *Engine) Scopes(ctx context.Context, p Partition, s ScopeSearch) (page.Set[Scope], error) {
	var out page.Set[Scope]
	err := e.store.Read(ctx, store.Partition(p), func(ctx context.Context, tx store.ReadTx) error {
		held, err := tx.ListScopes(ctx, parametersOf[store.ScopeSort](s))
		out = setOf(held, scopeOf)
		return err
	})
	return out, translate(err)
}

// CountScopes returns how many scopes of a partition the search matches, over
// every page. It reads the search and nothing else.
func (e *Engine) CountScopes(ctx context.Context, p Partition, s ScopeSearch) (int, error) {
	var out int
	err := e.store.Read(ctx, store.Partition(p), func(ctx context.Context, tx store.ReadTx) error {
		var err error
		out, err = tx.CountScopes(ctx, parametersOf[store.ScopeSort](s))
		return err
	})
	return out, translate(err)
}

// checkScope reads what an application supplied to create a scope.
func checkScope(s ScopeCreateInput) error {
	if strings.TrimSpace(s.Name) == "" {
		return errors.New("mnemonic: a scope with no name")
	}
	if strings.TrimSpace(s.Key) == "" {
		return errors.New("mnemonic: a scope with no tag key")
	}
	// A tag matches a scope only when its key is the same string, and the key
	// of a scope cannot change after it is created. A key with white space
	// around it is refused here, where the application can correct it. The
	// value of an unsliced scope is compared in the same way.
	if strings.TrimSpace(s.Key) != s.Key {
		return fmt.Errorf("mnemonic: a scope key with white space before or after it: %q", s.Key)
	}
	switch s.Kind {
	case ScopeSliced:
		if s.Value != "" {
			return fmt.Errorf("mnemonic: a sliced scope with the tag value %q, which only an unsliced scope holds", s.Value)
		}
		if s.Match != "" {
			return fmt.Errorf("mnemonic: a sliced scope with the match prefix %q, which only an unsliced scope holds", s.Match)
		}
	case ScopeUnsliced:
		if strings.TrimSpace(s.Value) == "" {
			return errors.New("mnemonic: an unsliced scope with no tag value")
		}
		if strings.TrimSpace(s.Value) != s.Value {
			return fmt.Errorf("mnemonic: a scope value with white space before or after it: %q", s.Value)
		}
	default:
		return fmt.Errorf("mnemonic: a scope of no kind: %d", s.Kind)
	}
	return nil
}

// scopeOf turns a scope the store holds into what a caller reads.
func scopeOf(s store.Scope) Scope {
	return Scope{
		ID:                        ScopeID(s.ID),
		Name:                      s.Name,
		Description:               s.Description,
		Kind:                      ScopeKind(s.Kind),
		Key:                       s.Key,
		Value:                     s.Value,
		Match:                     s.Match,
		ExtractionInstructions:    s.ExtractionInstructions,
		ConsolidationInstructions: s.ConsolidationInstructions,
		ExtractionModel:           s.ExtractionModel,
		ConsolidationModel:        s.ConsolidationModel,
		Labels:                    sliceOf(s.Labels, labelOf),
		ExtractionEnabled:         s.ExtractionEnabled,
		ConsolidationEnabled:      s.ConsolidationEnabled,
		CreatedAt:                 s.CreatedAt,
		UpdatedAt:                 s.UpdatedAt,
	}
}

// toStore turns an update into what the store writes.
func (u ScopeUpdate) toStore() store.ScopeUpdate {
	return store.ScopeUpdate{
		Name:                      u.Name,
		Description:               u.Description,
		Match:                     u.Match,
		ExtractionInstructions:    u.ExtractionInstructions,
		ConsolidationInstructions: u.ConsolidationInstructions,
		ExtractionModel:           u.ExtractionModel,
		ConsolidationModel:        u.ConsolidationModel,
		Labels: optionalOf(u.Labels, func(l []Label) []store.Label {
			return sliceOf(l, storeLabel)
		}),
		ExtractionEnabled:    u.ExtractionEnabled,
		ConsolidationEnabled: u.ConsolidationEnabled,
	}
}

// storeLabel and labelOf turn a label into the other side's type.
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

func labelOf(l store.Label) Label {
	return Label{
		Key:         l.Key,
		Description: l.Description,
		Values: sliceOf(l.Values, func(v store.LabelValue) LabelValue {
			return LabelValue(v)
		}),
		Multiple: l.Multiple,
	}
}
