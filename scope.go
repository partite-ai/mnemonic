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
	// what [Engine.Scopes] searches.
	Name        string
	Description string

	// Key is the tag key this scope declares. A scope keeps the key it was
	// created with, because the facts and the observations it produced carry
	// that key in their tags.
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
	Enabled bool

	// CreatedAt is when the scope was written, and UpdatedAt when its record
	// last changed. A backfill that moves through the content changes neither.
	CreatedAt time.Time
	UpdatedAt time.Time
}

// IsGlobal reports whether this is the global scope of its partition. The
// global scope takes every document, whatever its tags.
func (s Scope) IsGlobal() bool { return s.Key == store.ScopeTagKey }

// A ScopeCreateInput is a scope to create. The engine assigns the identity and
// the times, and a scope is created enabled.
type ScopeCreateInput struct {
	// Name and Description are the ones of [Scope]. Name is required.
	Name        string
	Description string

	// Key is the tag key the scope declares. It is required, it has no white
	// space at its start or its end, and a scope keeps it for its whole life.
	// A tag selects the scope only when its key is the same string.
	Key string

	// ExtractionInstructions, ConsolidationInstructions and Labels are the
	// ones of [Scope].
	ExtractionInstructions    string
	ConsolidationInstructions string
	Labels                    []Label
}

// A ScopeUpdate is what an application changes on a scope. A field it does not
// set stays as it is, so a caller writes the name of a scope without reading
// the scope first and without replacing anything else.
//
// The key of a scope and the times of its record are absent from it. A scope
// keeps the key it was created with, because the facts and the observations it
// produced carry that key in their tags, and the engine writes the times.
type ScopeUpdate struct {
	Name        optional.Optional[string]
	Description optional.Optional[string]

	ExtractionInstructions    optional.Optional[string]
	ConsolidationInstructions optional.Optional[string]

	// Labels replaces the whole vocabulary of the scope. An empty slice takes
	// its labels away, and a Labels that is not set leaves them.
	Labels optional.Optional[[]Label]

	// Enabled turns extraction and consolidation of the scope on or off.
	// [Scope.Enabled] gives what each one means.
	Enabled optional.Optional[bool]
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
// It returns [ErrDuplicateScopeKey] when the partition already declares that
// key. A key that starts with [SystemTagPrefix] belongs to mnemonic and is
// refused, and so is a key with white space at its start or its end.
func (e *Engine) CreateScope(ctx context.Context, p Partition, s ScopeCreateInput) (Scope, error) {
	if err := checkScope(s); err != nil {
		return Scope{}, err
	}
	var out Scope
	err := e.store.Write(ctx, store.Partition(p), func(ctx context.Context, tx store.WriteTx) error {
		if err := tx.EnsurePartition(ctx); err != nil {
			return err
		}
		id, err := tx.CreateScope(ctx, store.Scope{
			Name:                      s.Name,
			Description:               s.Description,
			Key:                       s.Key,
			ExtractionInstructions:    s.ExtractionInstructions,
			ConsolidationInstructions: s.ConsolidationInstructions,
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
// off, and [Scope.Enabled] states what a scope that is off keeps. The global
// scope takes every update that another scope takes.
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
// produced stay, so an application that wants them gone should call [Engine.ClearScope] first.
//
// It refuses the global scope, which every partition holds. An application that
// does not want the global scope turns it off with [ScopeUpdate.Enabled].
func (e *Engine) DeleteScope(ctx context.Context, p Partition, id ScopeID) error {
	return translate(e.store.Write(ctx, store.Partition(p), func(ctx context.Context, tx store.WriteTx) error {
		held, err := tx.Scope(ctx, store.ScopeID(id))
		if err != nil {
			return err
		}
		if held.IsGlobal() {
			return errors.New("mnemonic: the global scope of a partition cannot be removed")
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

// Scopes returns one page of the scopes of a partition, including the global
// scope.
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
	// A tag selects a scope only when its key is the same string, and the key
	// of a scope cannot change after it is created. A key with white space
	// around it is refused here, where the application can correct it.
	if strings.TrimSpace(s.Key) != s.Key {
		return fmt.Errorf("mnemonic: a scope key with white space before or after it: %q", s.Key)
	}
	if strings.HasPrefix(s.Key, SystemTagPrefix) {
		return fmt.Errorf("%w: a scope key of %q", ErrReservedTag, s.Key)
	}
	return nil
}

// scopeOf turns a scope the store holds into what a caller reads.
func scopeOf(s store.Scope) Scope {
	return Scope{
		ID:                        ScopeID(s.ID),
		Name:                      s.Name,
		Description:               s.Description,
		Key:                       s.Key,
		ExtractionInstructions:    s.ExtractionInstructions,
		ConsolidationInstructions: s.ConsolidationInstructions,
		Labels:                    sliceOf(s.Labels, labelOf),
		Enabled:                   s.Enabled,
		CreatedAt:                 s.CreatedAt,
		UpdatedAt:                 s.UpdatedAt,
	}
}

// toStore turns an update into what the store writes.
func (u ScopeUpdate) toStore() store.ScopeUpdate {
	return store.ScopeUpdate{
		Name:                      u.Name,
		Description:               u.Description,
		ExtractionInstructions:    u.ExtractionInstructions,
		ConsolidationInstructions: u.ConsolidationInstructions,
		Labels: optionalOf(u.Labels, func(l []Label) []store.Label {
			return sliceOf(l, storeLabel)
		}),
		Enabled: u.Enabled,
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
