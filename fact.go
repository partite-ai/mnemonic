package mnemonic

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mnemonic/internal/embed"
	"github.com/partite-ai/mnemonic/internal/extract"
	"github.com/partite-ai/mnemonic/internal/scope"
	"github.com/partite-ai/mnemonic/internal/tokens"
	"github.com/partite-ai/mnemonic/page"
	"github.com/partite-ai/mnemonic/store"
)

// A WrittenFact is a fact that an application composes itself, in the words it
// chooses, with no document behind it and no model call to make it.
//
// It serves the participant who says "remember that I prefer meetings in the
// morning", and the application that seeds memory with what it already knows
// before the first conversation. Its origin is stated, which outranks a fact
// that extraction inferred when the two disagree.
type WrittenFact struct {
	// Text is the claim, in a form that stands on its own. Nothing reads it
	// beside it, so a claim that needs its context to make sense loses that
	// context here.
	Text string

	// Class is world or experience. A claim about the agent is experience, and
	// every other claim is world. A recall can ask for one class alone, so
	// this decides which question the fact answers.
	Class Class

	// ObservedAt is when the claim was said. It defaults to now, and recency
	// counts from it.
	ObservedAt time.Time

	// Period is when the claim holds, for a claim that holds over a stretch of
	// time. Most facts have none.
	Period TimeRange

	// Tags are what the fact carries, and they decide which scopes hold it. The
	// fact is written one time for each pass that these tags select, which is
	// the rule that a chunk follows: one pass for each value of each tag key
	// that a sliced scope declares, and one pass for each unsliced scope whose
	// match prefix a tag starts with.
	Tags []Tag

	// Entities are the names of the things the claim is about, which mnemonic
	// resolves onto entities and creates where it holds none. EntityIDs are
	// the entities an application already holds, from a search of its own.
	// Each one must be an entity of the partition the fact is written into.
	//
	// A recall reaches a fact through its entities, so a fact that names none
	// is found by its words and by its meaning alone.
	Entities  []string
	EntityIDs []EntityID
}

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
	// one that another fact replaces, and no search of a recall returns it.
	State FactState

	// MergedInto is the fact that replaced this one, and MergedReason is what
	// the call that decided it gave for the decision. Both are set for a fact
	// whose state is [FactMerged] and empty for every other fact.
	//
	// A merge replaces one fact with one other, and that fact can be replaced
	// in its turn, so the links form a chain. The end of a chain is the fact a
	// recall returns, and following the links back from it reaches every
	// version of the claim that was written.
	MergedInto   FactID
	MergedReason string

	// ObservedAt is the time of the document this fact came from, or the time
	// an application gave a fact it wrote.
	ObservedAt time.Time

	// Period is when the claim holds. Most facts have none: "Bob speaks
	// Portuguese" has no period, and "Bob was in Rome last week" has one.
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
}

// A FactState says whether a fact still stands on its own.
//
// A later turn can add detail to a claim that an earlier turn already produced.
// Both extraction calls write a fact, and a merge then keeps the fuller one and
// marks the other one merged.
type FactState string

const (
	// FactActive marks a fact that recall returns.
	FactActive FactState = "active"

	// FactMerged marks a fact that another fact replaces. The row remains, and
	// no search of a recall returns it.
	FactMerged FactState = "merged"
)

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

// Fact returns one fact of a partition, and [ErrNotFound] when the partition
// has no such fact.
func (e *Engine) Fact(ctx context.Context, p Partition, id FactID) (Fact, error) {
	var out Fact
	err := e.store.Read(ctx, store.Partition(p), func(ctx context.Context, tx store.ReadTx) error {
		held, err := tx.Facts(ctx, []store.FactID{store.FactID(id)})
		if err != nil {
			return err
		}
		if len(held) == 0 {
			return store.ErrNotFound
		}
		out = factOf(held[0])
		return nil
	})
	return out, translate(err)
}

// FactsByID returns the facts named, in the order they were named. A fact that
// the partition does not hold is left out, so a caller that needs to know reads
// the count of what came back.
//
// It is how an application follows the facts a record names, such as the facts
// an observation was made from, in one read rather than one read each.
func (e *Engine) FactsByID(ctx context.Context, p Partition, ids []FactID) ([]Fact, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	want := make([]store.FactID, 0, len(ids))
	for _, id := range ids {
		want = append(want, store.FactID(id))
	}
	var out []Fact
	err := e.store.Read(ctx, store.Partition(p), func(ctx context.Context, tx store.ReadTx) error {
		rows, err := tx.Facts(ctx, want)
		if err != nil {
			return err
		}
		// The read answers in no particular order, so the facts are put back in
		// the order the caller named them.
		byID := make(map[store.FactID]store.Fact, len(rows))
		for _, row := range rows {
			byID[row.ID] = row
		}
		out = make([]Fact, 0, len(rows))
		for _, id := range want {
			if row, ok := byID[id]; ok {
				out = append(out, factOf(row))
			}
		}
		return nil
	})
	return out, translate(err)
}

// Facts returns one page of the facts of a partition.
//
// The search matches the text of a fact, and the filters of
// [FactSearch] narrow it to a tag, an origin, a state, or the facts that
// came from one document or one conversation. A list returns a merged fact like
// any other, because it reads what memory holds rather than what a recall
// returns.
func (e *Engine) Facts(ctx context.Context, p Partition, s FactSearch) (page.Set[Fact], error) {
	var out page.Set[Fact]
	err := e.store.Read(ctx, store.Partition(p), func(ctx context.Context, tx store.ReadTx) error {
		held, err := tx.ListFacts(ctx, s.toStore())
		out = setOf(held, factOf)
		return err
	})
	return out, translate(err)
}

// CountFacts returns how many facts of a partition the search matches, over
// every page. It reads what narrows the search and nothing else.
func (e *Engine) CountFacts(ctx context.Context, p Partition, s FactSearch) (int, error) {
	var out int
	err := e.store.Read(ctx, store.Partition(p), func(ctx context.Context, tx store.ReadTx) error {
		var err error
		out, err = tx.CountFacts(ctx, s.toStore())
		return err
	})
	return out, translate(err)
}

// DeleteFact removes one fact.
//
// Every observation that held it is marked in the same commit, and the next
// pass of its scope writes it again from the facts that remain. A fact that
// another fact replaced takes what replaced it, and a fact that replaced this
// one becomes active again when nothing else replaces it, so the chain of
// merged facts stays whole.
//
// It returns [ErrNotFound] when the partition has no such fact.
func (e *Engine) DeleteFact(ctx context.Context, p Partition, id FactID) error {
	return translate(e.store.Write(ctx, store.Partition(p), func(ctx context.Context, tx store.WriteTx) error {
		ids := []store.FactID{store.FactID(id)}
		held, err := tx.Facts(ctx, ids)
		if err != nil {
			return err
		}
		if len(held) == 0 {
			return store.ErrNotFound
		}
		return tx.DeleteFacts(ctx, ids)
	}))
}

// WriteFact writes a fact that an application composed.
//
// The fact is written one time for each pass that its tags select. Each row
// belongs to one scope, carries the tags of that pass, and enters consolidation
// the way a fact that extraction wrote does. `partitioning.md` gives the rule
// that decides the passes and the tags.
//
// A fact that no pass selects is written one time, under no scope, with the
// tags it was given. A recall returns it like any other fact, and consolidation
// never reads it: an observation is written from the facts of one scope, and
// this fact belongs to none. A scope that is not enabled selects no pass, and a
// partition with no scopes at all selects nothing either, so a fact written
// into such a partition is kept in the same way.
//
// What an application states is therefore kept as it stated it. Whether any
// scope distills it is a question for the configuration of the partition, and
// it is answered after the fact is written rather than instead of writing it.
//
// It returns no identity. One call writes several facts, one for each pass, and
// what names them afterwards is the tags they carry: a removal by tag reaches
// the whole set, and a list returns each row with an identity of its own.
//
// A fact cannot be changed once it is written, in the way that a document
// cannot. An application that wants different words removes the fact and writes
// another, which enters consolidation again.
//
// The fact is embedded in the call, with every embedder the partition holds,
// and written with those vectors, so a recall reads it by meaning as soon as
// the call returns. A fact that cannot be embedded is not written, and the
// error of the embedder is returned. A partition with no embedder writes the
// fact with no vector, as extraction does.
//
// It returns [ErrNotFound], and writes nothing, when an identity in EntityIDs
// is not an entity of the partition.
func (e *Engine) WriteFact(ctx context.Context, p Partition, scopes []Scope, f WrittenFact) error {
	text := strings.TrimSpace(f.Text)
	if text == "" {
		return errors.New("mnemonic: a fact with no text")
	}
	if f.Class != ClassWorld && f.Class != ClassExperience {
		return fmt.Errorf("mnemonic: a fact of class %q, want %q or %q",
			f.Class, ClassWorld, ClassExperience)
	}
	at := f.ObservedAt
	if at.IsZero() {
		at = time.Now().UTC()
	}
	cost := tokens.Estimate(text)

	held, err := storeScopes(scopes)
	if err != nil {
		return err
	}

	// The embedding is computed before the transaction opens, because it
	// leaves the process and a transaction holds a store connection.
	embeddings, err := e.embedWrittenFact(ctx, store.Partition(p), text)
	if err != nil {
		return err
	}

	return translate(e.store.Write(ctx, store.Partition(p), func(ctx context.Context, tx store.WriteTx) error {
		// An identity the application names is written into the entity graph
		// as it is, so each one has to be an entity of this partition. The
		// store reads only the entities of the partition, and omits the rest.
		named := idsOf[store.EntityID](f.EntityIDs)
		if ids := distinctEntities(named); len(ids) > 0 {
			known, err := tx.Entities(ctx, ids)
			if err != nil {
				return err
			}
			if len(known) != len(ids) {
				return store.ErrNotFound
			}
		}
		set := scope.New(held)
		tags := storeTags(f.Tags)

		// The names resolve one time, and every row of this fact links to the
		// entities they resolved onto. Each name is scored beside the other
		// entities of the fact, which includes the ones the application named
		// by identity. Resolution calls no model, so it runs inside the write.
		resolved, err := extract.ResolveEntities(ctx, tx,
			[]extract.EntityRefs{{Names: f.Entities, IDs: named}}, at)
		if err != nil {
			return err
		}
		entities := resolved[0]

		input := store.FactInput{
			Text:       text,
			Tokens:     cost,
			Class:      store.Class(f.Class),
			Origin:     store.OriginStated,
			ObservedAt: at,
			Period:     storeRange(f.Period),
			Tags:       tags,
			Entities:   entities,
			Embeddings: embeddings,
		}

		// A fact that no pass selects is kept under no scope, with the tags it
		// was given. Nothing distills it, and a recall reads it like any other.
		passes := set.ConsolidationPasses(tags)
		if len(passes) == 0 {
			_, err := tx.PutFacts(ctx, store.Scope{}, []store.FactInput{input})
			return err
		}

		for _, pass := range passes {
			sc, ok := set.Scope(pass.Scope)
			if !ok {
				continue
			}
			scoped := input
			scoped.Tags = set.Tags(tags, pass)
			if _, err := tx.PutFacts(ctx, sc, []store.FactInput{scoped}); err != nil {
				return err
			}
		}
		return nil
	}))
}

// embedWrittenFact returns the embedding of the text of a written fact in each
// format the partition writes: the active one, and the pending one where an
// application is moving to a new format. It returns nothing for a partition
// with no embedder.
func (e *Engine) embedWrittenFact(ctx context.Context, p store.Partition, text string) ([]store.Embedding, error) {
	set, err := e.embedderSet(ctx, p)
	if err != nil {
		return nil, err
	}
	var out []store.Embedding
	for _, em := range set.All() {
		got, err := embed.Texts(ctx, em, []string{text}, 1)
		if err != nil {
			return nil, fmt.Errorf("mnemonic: embed a written fact: %w", err)
		}
		out = append(out, got[0])
	}
	return out, nil
}

// DeleteFactsByTag removes every fact of a partition that carries one tag, and
// reports how many it removed.
//
// A fact keeps the tags of the content it came from, so this reaches every fact
// that came from content tagged that way, whatever scope extracted it. It
// reaches a fact an application wrote as well, which no removal of a document
// does.
//
// The observations that held those facts are marked in the same commit, and
// the next pass of their scope writes each of them again. The chain of merged
// facts is kept whole across the removal.
func (e *Engine) DeleteFactsByTag(ctx context.Context, p Partition, t Tag) (int, error) {
	var removed int
	err := e.store.Write(ctx, store.Partition(p), func(ctx context.Context, tx store.WriteTx) error {
		var err error
		removed, err = tx.DeleteFactsByTag(ctx, store.Tag(t))
		return err
	})
	return removed, translate(err)
}

// distinctEntities returns the identities with each one kept one time.
func distinctEntities(ids []store.EntityID) []store.EntityID {
	seen := make(map[store.EntityID]bool, len(ids))
	out := make([]store.EntityID, 0, len(ids))
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// factOf turns a fact the store holds into what a caller reads.
func factOf(f store.Fact) Fact {
	return Fact{
		ID:           FactID(f.ID),
		Text:         f.Text,
		Class:        Class(f.Class),
		Origin:       Origin(f.Origin),
		State:        FactState(f.State),
		MergedInto:   FactID(f.MergedInto),
		MergedReason: f.MergedReason,
		ObservedAt:   f.ObservedAt,
		Period:       rangeOf(f.Period),
		Chunk:        ChunkID(f.Chunk),
		Tags:         sliceOf(f.Tags, tagOf),
		Scope:        ScopeID(f.Scope),
		Entities:     idsOf[EntityID](f.Entities),
	}
}

// toStore turns a search into what the store reads.
func (s FactSearch) toStore() store.FactSearch {
	return store.FactSearch{
		Parameters: parametersOf[store.FactSort](s.Parameters),
		Tag:        optionalOf(s.Tag, storeTag),
		Origin:     optionalOf(s.Origin, func(o Origin) store.Origin { return store.Origin(o) }),
		State:      optionalOf(s.State, func(v FactState) store.FactState { return store.FactState(v) }),
		Document: optionalOf(s.Document, func(id DocumentID) store.DocumentID {
			return store.DocumentID(id)
		}),
		Conversation: optionalOf(s.Conversation, func(c ConversationID) store.ConversationID {
			return store.ConversationID(c)
		}),
	}
}
