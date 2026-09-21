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
	SearchText(ctx context.Context, f RecallFilter, query string, entities []EntityID, limit int) ([]Found, error)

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
	SearchEmbedding(ctx context.Context, f RecallFilter, e Embedding, limit int, seeds GraphSeeds) ([]Found, []EntityID, error)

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

// A TagMatch is one key a recall narrows by, and the values of that key to
// accept.
//
// A record matches when it has the key with any one of those values, so the
// values within a match are alternatives. A record stores one row per tag and
// keeps as many values of a key as its source had, so a recall can name several
// values of one key and several keys at once.
type TagMatch struct {
	Key string

	// Values are the values of Key to accept. A match with no values matches
	// nothing: narrowing by a key you have no value for reads nothing, rather
	// than everything.
	Values []string
}

// MatchTag returns a match for one key and the values given.
func MatchTag(key string, values ...string) TagMatch {
	return TagMatch{Key: key, Values: values}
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

	// Tags narrow the result: a record is returned when it matches every one
	// of them, and it matches one when it has that key with any of its values.
	// So more tags return fewer records, and more values within a tag return
	// more. Empty Tags returns every record of the partition.
	//
	// The tag that a scope applies is matched here like any other tag, and it
	// is how a recall narrows to what one scope produced. A record holds one
	// tag under its scope's key, because the tag of its pass replaced
	// what its source held under that key, so a recall of that key names the
	// values it wants of it.
	//
	// An observation holds that tag and no other, so a filter of two keys
	// never matches an observation.
	Tags []TagMatch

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

// A Found is one record that a search returned, with what that search measured
// about it.
type Found struct {
	Ref RecordRef

	// Score is what the search measured, on its own scale.
	//
	// A search by meaning measures the cosine similarity of the two vectors,
	// from -1 to 1, where one is the same direction. It is one minus the
	// cosine distance that the vector table returns.
	//
	// A search over words measures whatever its index ranks by, and the two
	// indexes do not agree: the built-in text search returns a rank above
	// zero and rising, and BM25 returns a number below zero and falling. Read
	// it against the other records of the same search and against nothing
	// else.
	Score float64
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
