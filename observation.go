package mnemonic

import (
	"context"
	"time"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mnemonic/page"
	"github.com/partite-ai/mnemonic/store"
)

// An Observation is a claim that consolidation builds from facts. Observations
// are the long-term memory of the system, and most recalls return them.
//
// An observation holds world facts only, or experience facts only.
type Observation struct {
	ID   ObservationID
	Text string

	// Topic is the one thing this observation is about: a person, a place, an
	// object, a decision, a count, or another such thing. Consolidation writes
	// it when it creates the observation and never writes it again.
	Topic string

	Class Class

	// Scope is the scope this observation belongs to. It is zero once that
	// scope is removed.
	Scope ScopeID

	// ScopeTag is the only tag an observation holds. Its facts come from many
	// sources whose tags disagree, so no source tag is copied to an
	// observation.
	ScopeTag Tag

	// Facts are the facts under this observation.
	Facts []FactID

	// Period is the union of the periods of those facts, as they stood when the
	// observation was last written. A fact with no period contributes nothing,
	// so an observation built only from such facts has no period.
	Period TimeRange

	// UpdatedAt is when consolidation last wrote this observation.
	UpdatedAt time.Time

	// SaidAt is when the newest content under this observation was said. It is
	// zero where no fact under it carries a date. An observation states what
	// its facts state, so this is how old what it says is, and the day
	// consolidation wrote the text is not part of it.
	SaidAt time.Time
}

// An ArchivedObservation is the state of an observation before a change. The
// archive holds no link that a removal takes away, so a state that names a
// fact or an observation that is now gone still reads correctly.
type ArchivedObservation struct {
	Observation ObservationID
	Text        string
	Facts       []FactID
	Period      TimeRange
	ArchivedAt  time.Time
}

// A TimelineEntry is one event under an observation: one active fact that holds
// over a period, with the day the content that states it was said.
//
// The text of an observation is timeless. It says what is known about the topic
// over all time and carries no date, so the dates are read from the facts under
// it. The order is the order the claims hold in, and the date on each one is
// the day it was said: a claim about last week can be said at any time after
// it.
type TimelineEntry struct {
	// Fact is the fact that states the event, and Text is the claim as
	// extraction wrote it.
	Fact FactID
	Text string

	// At is when the content that states the event was said.
	At time.Time
}

// An ObservationSort is what a list of observations is ordered by.
type ObservationSort int

const (
	// ObservationByUpdated orders by when consolidation last wrote the
	// observation, which is the zero value.
	ObservationByUpdated ObservationSort = iota

	// ObservationByOpened orders by when the observation was opened, which is
	// the order the observations of a partition arrived in.
	ObservationByOpened
)

// An ObservationSearch is what a list of observations takes: where the page
// starts, how many it holds, what they are ordered by, and what narrows them.
//
// The search matches the text of an observation and the names of the entities
// its facts name. The topic is not searched: an observation states its topic in
// its text, and a topic that the text never says is a topic no search reads.
type ObservationSearch struct {
	page.Parameters[ObservationSort]

	// Tag narrows to the observations that carry one tag. An observation
	// carries the tag of its scope and no other, so this reads the
	// observations of one scope tag value.
	Tag optional.Optional[Tag]

	// Class narrows to the observations about the agent or about everything
	// else. An observation holds one class alone.
	Class optional.Optional[Class]

	// Fact narrows to the observations that hold one fact, which is how an
	// application reads what became of a claim.
	Fact optional.Optional[FactID]
}

// Observation returns one observation of a partition, and [ErrNotFound] when
// the partition holds none of that identity.
//
// Nothing writes an observation but consolidation. An application reads them,
// removes them, and lets the next pass build what the facts support.
func (e *Engine) Observation(ctx context.Context, p Partition, id ObservationID) (Observation, error) {
	var out Observation
	err := e.store.Read(ctx, store.Partition(p), func(ctx context.Context, tx store.ReadTx) error {
		held, err := tx.Observations(ctx, []store.ObservationID{store.ObservationID(id)})
		if err != nil {
			return err
		}
		if len(held) == 0 {
			return store.ErrNotFound
		}
		out = observationOf(held[0])
		return nil
	})
	return out, translate(err)
}

// ObservationHistory returns the states an observation was in before its
// changes, newest first. A limit of zero or less returns every state the
// archive holds.
//
// Every change to an observation writes the state before it: an update and a
// rebuild archive the text they replaced, and a merge archives each
// observation that does not survive it. So this is what an application reads
// to see why an observation says what it says, and where an observation that
// no longer resolves went.
//
// An observation does not have to exist for this to return its states, and no
// identity is an error: an observation that never changed has no history, and
// one that a merge ended has the history of its life. The archive of one
// observation is capped, so an observation that changes often keeps its recent
// states and loses its first ones.
func (e *Engine) ObservationHistory(ctx context.Context, p Partition, id ObservationID, limit int) ([]ArchivedObservation, error) {
	var out []ArchivedObservation
	err := e.store.Read(ctx, store.Partition(p), func(ctx context.Context, tx store.ReadTx) error {
		held, err := tx.ObservationHistory(ctx, store.ObservationID(id), limit)
		out = sliceOf(held, archivedOf)
		return err
	})
	return out, translate(err)
}

// Observations returns one page of the observations of a partition.
//
// The search matches the text of an observation and the names of the entities
// its facts name. The filters of [ObservationSearch] narrow it to one
// scope tag, one class, or the observations that hold one fact.
func (e *Engine) Observations(ctx context.Context, p Partition, s ObservationSearch) (page.Set[Observation], error) {
	var out page.Set[Observation]
	err := e.store.Read(ctx, store.Partition(p), func(ctx context.Context, tx store.ReadTx) error {
		held, err := tx.ListObservations(ctx, s.toStore())
		out = setOf(held, observationOf)
		return err
	})
	return out, translate(err)
}

// CountObservations returns how many observations of a partition the search
// matches, over every page. It reads what narrows the search and nothing else.
func (e *Engine) CountObservations(ctx context.Context, p Partition, s ObservationSearch) (int, error) {
	var out int
	err := e.store.Read(ctx, store.Partition(p), func(ctx context.Context, tx store.ReadTx) error {
		var err error
		out, err = tx.CountObservations(ctx, s.toStore())
		return err
	})
	return out, translate(err)
}

// DeleteObservation removes one observation. Its facts stay, and each of them
// was consolidated one time, so no later pass builds the observation again.
//
// It returns [ErrNotFound] when the partition holds no such observation.
func (e *Engine) DeleteObservation(ctx context.Context, p Partition, id ObservationID) error {
	return translate(e.store.Write(ctx, store.Partition(p), func(ctx context.Context, tx store.WriteTx) error {
		ids := []store.ObservationID{store.ObservationID(id)}
		held, err := tx.Observations(ctx, ids)
		if err != nil {
			return err
		}
		if len(held) == 0 {
			return store.ErrNotFound
		}
		return tx.DeleteObservations(ctx, ids)
	}))
}

// DeleteObservationsByTag removes every observation of a partition that carries
// one tag, and reports how many it removed.
//
// An observation carries the tag of its scope and no other, because its facts
// come from many sources whose tags disagree. So this reaches the observations
// of one scope tag value, and a tag that names content reaches none of them.
// [Engine.DeleteFactsByTag] is what reaches memory by the content it came from.
//
// The facts under the observations stay. Each of them was consolidated one
// time, so no later pass builds the observation again.
func (e *Engine) DeleteObservationsByTag(ctx context.Context, p Partition, t Tag) (int, error) {
	var removed int
	err := e.store.Write(ctx, store.Partition(p), func(ctx context.Context, tx store.WriteTx) error {
		var err error
		removed, err = tx.DeleteObservationsByTag(ctx, store.Tag(t))
		return err
	})
	return removed, translate(err)
}

// A Reconsolidation is what one call to [Engine.Reconsolidate] did.
type Reconsolidation struct {
	// Observations is how many observations it removed, and Facts is how many
	// facts it returned to the pending set.
	Observations int
	Facts        int
}

// Reconsolidate removes every observation of a partition and returns its facts
// to the pending set, so that the next pass builds the long-term memory of the
// partition again from the facts it already holds.
//
// It is what an application calls after it changes the consolidation
// instructions of a scope, or the model behind them: a change to either does
// nothing on its own, because the observations that exist hold what the
// instructions said before it.
//
// The facts are unchanged. This removes the mark that says consolidation read a
// fact and the mark that says a model refused one, so the next pass reads every
// fact the partition holds. Extraction is not run again, so this costs the
// write and no model call.
func (e *Engine) Reconsolidate(ctx context.Context, p Partition) (Reconsolidation, error) {
	var out Reconsolidation
	err := e.store.Write(ctx, store.Partition(p), func(ctx context.Context, tx store.WriteTx) error {
		var err error
		if out.Observations, err = tx.DeleteAllObservations(ctx); err != nil {
			return err
		}
		out.Facts, err = tx.ResetConsolidationStatus(ctx, store.ResetAll)
		return err
	})
	return out, translate(err)
}

// RetryRefusedFacts returns to the pending set the facts that a model or its
// provider refused, and reports how many. The next pass reads them again.
//
// A refusal takes one fact out of the pending set so that it holds up no other,
// and it is recorded on the fact. Nothing returns such a fact on its own: a
// refusal that stands would be met again on every pass. An application calls
// this when what caused the refusal has changed.
//
// The observations of the partition stay as they are.
func (e *Engine) RetryRefusedFacts(ctx context.Context, p Partition) (int, error) {
	var out int
	err := e.store.Write(ctx, store.Partition(p), func(ctx context.Context, tx store.WriteTx) error {
		var err error
		out, err = tx.ResetConsolidationStatus(ctx, store.ResetRefused)
		return err
	})
	return out, translate(err)
}

// observationOf turns an observation the store holds into what a caller reads.
func observationOf(o store.Observation) Observation {
	return Observation{
		ID:        ObservationID(o.ID),
		Text:      o.Text,
		Topic:     o.Topic,
		Class:     Class(o.Class),
		Scope:     ScopeID(o.Scope),
		ScopeTag:  tagOf(o.ScopeTag),
		Facts:     idsOf[FactID](o.Facts),
		Period:    rangeOf(o.Period),
		UpdatedAt: o.UpdatedAt,
		SaidAt:    o.SaidAt,
	}
}

// archivedOf turns a state the archive holds into what a caller reads.
func archivedOf(a store.ArchivedObservation) ArchivedObservation {
	return ArchivedObservation{
		Observation: ObservationID(a.Observation),
		Text:        a.Text,
		Facts:       idsOf[FactID](a.Facts),
		Period:      rangeOf(a.Period),
		ArchivedAt:  a.ArchivedAt,
	}
}

// timelineEntryOf turns an event the store read into what a caller reads.
func timelineEntryOf(t store.TimelineEntry) TimelineEntry {
	return TimelineEntry{Fact: FactID(t.Fact), Text: t.Text, At: t.At}
}

// toStore turns a search into what the store reads.
func (s ObservationSearch) toStore() store.ObservationSearch {
	return store.ObservationSearch{
		Parameters: parametersOf[store.ObservationSort](s.Parameters),
		Tag:        optionalOf(s.Tag, storeTag),
		Class:      optionalOf(s.Class, func(c Class) store.Class { return store.Class(c) }),
		Fact:       optionalOf(s.Fact, func(id FactID) store.FactID { return store.FactID(id) }),
	}
}
