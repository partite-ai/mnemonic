package mnemonic

import (
	"time"
)

// A Recall is what one recall returned, and what it did to return it.
//
// Every recall answers the same shape: some records, within a budget, chosen
// from what its searches found. Records is the answer, and the rest is the
// account of how the recall reached it, for reading how a recall answered and
// for finding where the time went.
type Recall[T any] struct {
	// Records are what the recall returned, in the order that suits them,
	// each with what the recall made of it.
	Records []Scored[T]

	// Weighed is how many records the recall weighed to choose those. A recall
	// reads the content of what it keeps and of nothing else, so the ones it
	// passed over are counted here and not returned.
	Weighed int

	// Budget is the budget the recall was given, and Spent is what the records
	// it returned cost against it.
	Budget int
	Spent  int

	// Depth is how far into each search the recall reached: how many records
	// it asked each one for. It is zero for a recall that searched for
	// nothing.
	Depth int

	// TextFound and MeaningFound are how many records each search returned.
	TextFound    int
	MeaningFound int

	// MinSimilarity is the floor the search over meaning applied: how near a
	// record had to be to the query to come back from it. A MeaningFound of
	// zero beside a query that was embedded says every record the store holds
	// was further away than this.
	MinSimilarity float64

	// Dropped are the records the recall weighed and did not return, each with
	// what the searches made of it. It is empty unless the caller asked for
	// them with [WithDropped].
	//
	// A record that no search returned is absent from here as well, because a
	// recall never weighed it. That is itself the answer to why it did not
	// come back.
	Dropped []Scored[T]

	// EmbedError says why a recall has no vector for its query, when it has
	// none. Such a recall still searches the words.
	EmbedError error

	// Took is how long the recall took, and where that time went.
	Took Timing
}

// A Scored is one record that a recall returned, with what the recall made of
// it.
type Scored[T any] struct {
	// Record is the record itself.
	Record T

	// Score is what the read weighed this record at, and Ranks is what that
	// weighing read. Both are zero when a recall returned everything it found
	// and had no need to score anything.
	Score float64
	Ranks Ranks

	// Scores are what each search measured about this record, before any of
	// the weighing a recall does with it.
	Scores Scores

	// Tokens is what this record cost against the budget.
	Tokens int
}

// A Memory is one record that a recall returned, whatever its kind.
type Memory struct {
	// Ref names the record in the store.
	Ref RecordRef

	// Text is what the record says.
	Text string

	// Topic is the one thing an observation is about. It is empty for every
	// other kind of record.
	Topic string

	// At is when the content was said.
	At time.Time

	// Period is when the claim holds, for a record that holds one.
	Period TimeRange

	// Class and Origin are set for a fact, and empty for a chunk.
	Class  Class
	Origin Origin

	// Tags are the tags of the record.
	Tags []Tag

	// Speaker is who produced the document of a chunk. It is nil for a document
	// that names none, and for every other kind of record: a fact and an
	// observation are distilled across content, so no one speaker produced
	// them.
	//
	// A caller that reads a conversation back states who said each turn from
	// it. A turn away from its speaker says less: "I made this bowl" states who
	// made it only when the name is beside it.
	Speaker *Speaker

	// Facts are the facts under an observation, and it is empty for every
	// other kind of record. An observation takes its entities and its period
	// from them, and their count is the evidence under the claim.
	Facts []FactID

	// Timeline are the events under an observation, oldest first. It is filled
	// for a recall that asked for them with [RecallQuery.Timelines], and it is
	// empty for every other kind of record. The tokens of the entries are part
	// of Tokens.
	Timeline []TimelineEntry

	// Index is the place of a chunk in its document, from zero, and Sequence
	// orders the document of that chunk within its conversation. Both are zero
	// for every other kind of record, and [SortSequence] reads them.
	Index    int
	Sequence int64

	// Document is the document a chunk came from, and Chunk is the chunk a
	// fact was extracted from. Each is zero for the other kind, and Chunk is
	// zero for a fact that an application wrote.
	//
	// They are the provenance of the record: what a caller follows to show
	// where a memory came from.
	Document DocumentID
	Chunk    ChunkID

	// Tokens is what this record cost against the budget.
	Tokens int
}

// Ranks is where the searches of a recall put one record, and how near the
// head of its conversation the record sits.
//
// [Recall.TextFound] and [Recall.MeaningFound] say how many records each search
// returned, and [Recall.Depth] how many each one was asked for. A search that
// did not run returned none: a recall with no vector for its query, which
// [Recall.EmbedError] explains, runs no search over meaning.
type Ranks struct {
	// Text is the place of the record in the search over the words of the
	// query, and Meaning its place in the search over what the query means,
	// each counting from one. Zero means that search did not return the record.
	Text    int
	Meaning int

	// Recent is how far back this record is from the head of its
	// conversation, counting the newest turn as one. It is zero for a record
	// further back than the recall looked, and for a record that belongs to no
	// conversation.
	//
	// It is not a search. Nearness to the head multiplies the score that the
	// searches gave a chunk, so it can lift a chunk that a search found, and it
	// brings no chunk into a recall.
	Recent int
}

// Scores are what each search of one recall measured about one record, each on
// its own scale. A zero is a search that did not return the record, which
// [Ranks] tells apart from a search that returned it and measured zero.
type Scores struct {
	// Text is what the index over words ranked the record at. The two indexes
	// do not agree: the built-in text search rises from zero, and BM25 falls
	// below it. Read it against the other records of the same recall.
	Text float64

	// Meaning is how near the record is to the query, in cosine similarity
	// from -1 to 1. It is what [RecallQuery.MinSimilarity] is measured
	// against, so a record a recall passes over reads here as how far it fell
	// short.
	Meaning float64
}

// A Timing is where the time of a recall went. The parts under Total are the
// ones worth measuring, and they do not add up to it: some of a recall, such
// as the packing of the budget, is measured nowhere.
type Timing struct {
	Total time.Duration

	// Read is the time to read the rows of the records a recall chooses from,
	// which hold their text and what each one costs.
	Read time.Duration

	// Recent is the time to find how far back the last turns of a conversation
	// are.
	Recent time.Duration

	// Embed is the time to turn the query into a vector, Meaning the time of
	// the search over vectors, and Text the time of the search over words.
	//
	// They run in that order. Embed runs before the searches open a
	// transaction, because the call leaves the process. It goes straight to
	// the embedder, and waits behind no batch of indexing work.
	Embed   time.Duration
	Meaning time.Duration
	Text    time.Duration
}
