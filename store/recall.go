package store

import (
	"context"
	"time"
)

// A RecallReader finds candidate records and reads them.
type RecallReader interface {
	// SearchText returns records that match the query text, best first. It
	// reads the entities given beside the words of the query: what a record
	// links to states what it is about, and one score holds both.
	SearchText(ctx context.Context, f RecallFilter, query string, entities []EntityID, limit int) ([]RecordRef, error)

	// SearchEmbedding returns records nearest the embedding, nearest first. It
	// compares an embedding only with another of the same format, so a
	// partition that holds two formats returns correct results for both.
	//
	// It leaves out a record that does not reach [RecallFilter.MinSimilarity],
	// so it returns fewer than limit when few records are near enough.
	//
	// It also returns the entities that the seeds link to: the first
	// seeds.Count records of seeds.Kind among the ones it returns, each entity
	// one time. A fact links to its own entities, and an observation to the
	// entities of the facts under it. The zero GraphSeeds returns none.
	SearchEmbedding(ctx context.Context, f RecallFilter, e Embedding, limit int, seeds GraphSeeds) ([]RecordRef, []EntityID, error)

	// RankAttributes returns the rank attributes of each record named, and
	// omits a reference it does not find. It reads no text. The format says
	// which embeddings [RankAttributes.Embedded] reports on, and a zero format
	// reports none.
	//
	// A recall calls it one time for the records its searches returned, before
	// it merges them.
	RankAttributes(ctx context.Context, refs []RecordRef, f EmbeddingFormat) ([]RankAttributes, error)

	// Records reads the rows for the references given, and omits a reference it
	// does not find. A recall calls it one time, for the records it keeps.
	Records(ctx context.Context, refs []RecordRef) (RecordSet, error)
}

// GraphSeeds names the records of a search by meaning whose entities the search
// over words reads: the first Count records of Kind, nearest first. The zero
// GraphSeeds names none.
type GraphSeeds struct {
	Kind  RecordType
	Count int
}

// A RecallFilter narrows what a recall may return. Its zero value excludes
// nothing.
type RecallFilter struct {
	// Types are the kinds of record to search. An empty Types searches all of
	// them.
	//
	// A chunk links to no entity, so no seed reaches one and the search over
	// words finds a chunk by its text.
	Types []RecordType

	// Tags widen the result: a record matches when it carries any one of them,
	// so more tags return more records. An empty Tags matches every record of
	// the partition.
	//
	// The tag that a scope applies is matched here like any other tag, so a
	// fact of an unsliced scope that came from a document tagged user:bob
	// matches user:bob. ScopeTags is what narrows to the records a scope
	// produced.
	Tags []Tag

	// ScopeTags narrows the facts and the observations to the ones whose scope
	// tag is one of these: the records that a scope produced for one value of
	// its key. A record matches when its scope tag is any one of them, as with
	// Tags. An empty ScopeTags takes every scope.
	//
	// A chunk has no scope tag, because a scope reads a chunk and produces
	// none, so ScopeTags narrows no chunk.
	//
	// A record that both fields name must match both: its scope tag is one of
	// ScopeTags, and it carries one of Tags.
	ScopeTags []Tag

	// Class narrows to world claims or to experience claims. The zero Class
	// takes both.
	Class Class

	// Conversation narrows to the chunks of one conversation, which is what the
	// working memory read scores. The zero value takes every conversation.
	Conversation ConversationID

	// TimeWindow narrows to the records whose content falls in a stretch of
	// time. The zero TimeWindow takes every record.
	//
	// A record matches when it was said in the window, or when the period it
	// covers overlaps the window. Those are two different questions and a
	// caller asking about a stretch of time means either: "what did I work on
	// last week" is answered by what was said last week and by what a claim of
	// any date says holds over last week.
	//
	// Every kind of record carries a day it was said on, and the store reads it
	// where it is held. A fact holds its own. An observation was said in the
	// window when any fact under it was, because an observation collects the
	// facts about one topic over all the time they cover. A chunk holds none of
	// its own and takes the day of the document it came from.
	//
	// A period is the part only some records carry, so the two halves of the
	// match are not the same set: a record with no period is still in the
	// window when it was said in it.
	TimeWindow TimeWindow

	// MinFacts is the fewest facts an observation must hold to be returned. It
	// covers the observations and no other kind of record. The zero value
	// leaves out nothing.
	//
	// An observation under one fact says what that fact says and no more, so a
	// search that returned both would return the content two times. The fact
	// says it in the words it was said in.
	MinFacts int

	// MinSimilarity is how near a record must be to what a recall searches for,
	// in cosine similarity from -1 to 1, to be returned by the arm that
	// searches by meaning.
	//
	// The arm returns the nearest records, and the nearest records of a store
	// that holds nothing about a query are still returned. This is what says
	// they are too far away to be worth scoring. It reaches no other arm: a
	// match on words, on the graph or on time carries no distance to compare.
	MinSimilarity float64
}

// A RecordRef names one record. The arms move references, and mnemonic reads
// the rows once at the end.
type RecordRef struct {
	Type RecordType
	ID   int64
}

// RankAttributes are what a recall ranks a record by, apart from the searches
// that found it. The merge of the searches reads Embedded, and the packing of a
// budget reads the rest. None of them is text, so a recall ranks the records its
// searches returned and reads the text of only the ones it keeps.
type RankAttributes struct {
	Ref RecordRef

	// Tokens is what the record costs against a budget.
	Tokens int

	// Said is the day the content of the record was said: the time of the
	// document of a chunk, and the day a fact was observed. For an observation
	// it is the newest day a fact under it was observed, and the time
	// consolidation last wrote it when no fact under it holds a day.
	Said time.Time

	// Origin is who a fact came from. It is empty for every other kind.
	Origin Origin

	// Embedded reports that a chunk holds an embedding in the format of the
	// read. A search over meaning reaches only the chunks that hold one, so a
	// chunk missing from what it returned is either one it ranked below what
	// it returned or one it could not rank at all, and this tells them apart.
	// A fact and an observation take their embeddings when they are written,
	// so it is false for both.
	Embedded bool
}

// A RecordSet is the rows behind a set of references. Mnemonic puts them back in
// the fused order itself.
type RecordSet struct {
	Chunks       []Chunk
	Facts        []Fact
	Observations []Observation
}
