package store

import (
	"context"
	"time"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mnemonic/page"
)

// An Observation is a claim that consolidation builds from facts. Observations
// are the long-term memory of the system, and most recalls return them.
//
// An observation holds world facts only, or experience facts only.
type Observation struct {
	ID   ObservationID
	Text string

	// Topic is the one thing this observation is about: a person, a place, an
	// object, a decision, a count, or another such thing.
	//
	// Consolidation writes it when it creates the observation and never writes
	// it again. A topic that would have to change is the sign that one
	// observation covers two things, or that two cover one, and the answer to
	// either is a split or a merge.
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

	// Tokens is what this observation costs against a budget, as the token
	// counter of the engine measured it when the text was written.
	Tokens int

	// Removals counts the removals that took a fact from under this
	// observation since it was last rebuilt. The observation is dirty while
	// the count is above zero. A removal that takes several of its facts at
	// one time counts once.
	Removals int

	// UpdatedAt is when consolidation last wrote this observation.
	UpdatedAt time.Time

	// SaidAt is when the newest content under this observation was said. It is
	// zero where no fact under it carries a date. An observation states what
	// its facts state, so this is how old what it says is, and the day
	// consolidation wrote the text is not part of it.
	SaidAt time.Time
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
// its facts name, which is what the index holds for one. The topic is not in
// that index: an observation states its topic in its text, and a topic that the
// text never says is a topic no search reads.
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

// An ObservationReader reads observations and their archive.
type ObservationReader interface {
	// Observations returns the observations named, and omits an identity it
	// does not find.
	Observations(ctx context.Context, ids []ObservationID) ([]Observation, error)

	// ListObservations returns one page of the observations of the partition.
	//
	// A store orders them by something unique, so one cursor names one
	// observation and a page neither repeats one nor passes one over.
	ListObservations(ctx context.Context, p ObservationSearch) (page.Set[Observation], error)

	// CountObservations returns how many observations of the partition the
	// search matches, over every page. It reads what narrows the search and
	// nothing else.
	CountObservations(ctx context.Context, p ObservationSearch) (int, error)

	// ObservationTimelines returns the events under the observations named,
	// oldest first, under the observation each one belongs to: the active
	// facts of each observation that hold over a period, in the order those
	// periods start. An observation with no such fact is absent from the
	// result.
	ObservationTimelines(ctx context.Context, ids []ObservationID) (map[ObservationID][]TimelineEntry, error)

	// ObservationsOfFacts returns the observations that are have any of the facts supplied as a source fact.
	ObservationsOfFacts(ctx context.Context, ids []FactID) (map[FactID][]ObservationID, error)

	// DirtyObservations returns up to limit observations of one consolidation
	// group that lost a fact and need their text written again.
	//
	// A pass of that group reads it before its first wave. A removal marks the
	// observations it emptied and queues nothing, so what a pass reads here is
	// everything that lost a fact since the last one, however many removals
	// put the marks there.
	DirtyObservations(ctx context.Context, g ConsolidationGroup, limit int) ([]Observation, error)

	// ObservationHistory returns the archived states of one observation, newest
	// first. A limit of zero or less returns every state the archive holds,
	// which a store keeps to a bound of its own.
	//
	// Nothing in mnemonic reads the archive. It is there for a person
	// investigating why an observation reads as it does, or where one went, so
	// the states of an observation that is gone read as they did.
	ObservationHistory(ctx context.Context, id ObservationID, limit int) ([]ArchivedObservation, error)
}

// An ObservationWriter writes observations.
//
// Mnemonic orders the writes of one consolidation batch itself: it deletes,
// then updates, then creates. Deletes run before creates so that they free room
// first. A provider applies each call as it arrives.
//
// Every call here archives the state it replaces or ends, and marks stale each
// pair of a focus and a scope tag value whose material moved.
type ObservationWriter interface {
	// CreateObservation writes a new observation.
	CreateObservation(ctx context.Context, o ObservationCreate) (ObservationID, error)

	// UpdateObservation replaces the text and the period of an observation,
	// and adds facts to it or removes facts from it.
	UpdateObservation(ctx context.Context, o ObservationUpdate) error

	// MarkRebuilt clears the dirty mark of an observation. A rebuild calls it
	// in the transaction that writes what the rebuild built, and it is the one
	// write that clears the mark.
	//
	// removals is the [Observation.Removals] that the rebuild read before it
	// called a model. MarkRebuilt returns [ErrObservationChanged], and clears
	// nothing, when the observation holds another count or is gone. A fact
	// under it was then removed after that read, and what the rebuild built
	// can state what that fact stated, so the rebuild returns the error and
	// its transaction writes nothing.
	MarkRebuilt(ctx context.Context, id ObservationID, removals int) error

	// DeleteObservations removes observations. Their facts remain, and each was
	// consolidated once, so no later pass rebuilds the observation.
	DeleteObservations(ctx context.Context, ids []ObservationID) error

	// DeleteAllObservations removes every observation of the partition and
	// reports how many. Their facts stay, and a
	// [FactWriter.ResetConsolidationStatus] of [ResetAll] in the same write
	// returns those facts to the pending set, so a partition is consolidated
	// again from the facts it already holds.
	DeleteAllObservations(ctx context.Context) (int, error)

	// DeleteObservationsByTag removes every observation that holds the tag, and
	// reports how many it removed. An observation holds only its scope tag, so
	// this removes the observations of one scope tag value.
	DeleteObservationsByTag(ctx context.Context, t Tag) (int, error)
}

// An ObservationCreate is a new observation.
type ObservationCreate struct {
	// Scope is the scope of the pass that wrote this observation, and ScopeTag
	// is the tag of that pass. The model states neither, so an observation can
	// never take a scope its facts do not have.
	Scope    ScopeID
	ScopeTag Tag

	// Topic is the one thing this observation is about. It is written once and
	// never written again, which is why no update carries one.
	Topic string

	Text   string
	Class  Class
	Facts  []FactID
	Period TimeRange

	// Tokens is what the text costs against a budget.
	Tokens int

	// Embeddings are optional, and a record can be written before one is
	// computed. A record holds one for each format its engine writes, and a
	// comparison runs inside one format.
	Embeddings []Embedding
}

// An ObservationUpdate replaces the text and the period of an observation, and
// adds facts to it or removes facts from it. One consolidation batch changes
// one observation one time.
//
// It carries no topic. An observation keeps the topic it was created with, and
// a change of topic is a split or a merge and not an update.
//
// A fact of AddFacts can be one that another observation already holds. A fact
// belongs to as many observations as list it, so a create or an update that
// takes over the facts of an observation that this batch deletes adds a link
// and moves nothing.
//
// RemoveFacts removes the link from the observation to each fact, and each
// fact remains. A rebuild removes the facts that its call did not put in the
// text, so the observation holds only the facts that its text and period
// come from.
type ObservationUpdate struct {
	ID          ObservationID
	Text        string
	AddFacts    []FactID
	RemoveFacts []FactID
	Period      TimeRange
	Tokens      int

	// Embeddings are optional, as they are on [ObservationCreate]. They
	// replace the embeddings the observation holds: a vector stands for the
	// text it was computed from, and this write puts other text in its place.
	// A write that carries none leaves the observation holding none.
	Embeddings []Embedding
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
	// Fact is the fact that states the event.
	Fact FactID

	// Text is the claim, as extraction wrote it.
	Text string

	// Tokens is what the text costs against a budget. The entries of an
	// observation count against the budget with the text of the observation.
	Tokens int

	// At is when the content that states the event was said.
	At time.Time
}

// An ArchivedObservation is the state of an observation before a change. The
// archive holds no foreign key, so a row that names a fact or an observation
// that is now gone still reads correctly.
type ArchivedObservation struct {
	Observation ObservationID
	Text        string
	Facts       []FactID
	Period      TimeRange
	ArchivedAt  time.Time
}
