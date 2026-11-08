package mnemonic

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mnemonic/internal/recall"
	"github.com/partite-ai/mnemonic/store"
	"github.com/partite-ai/mnemonic/trace"
)

// DefaultCandidates is how many records each search of a recall asks for, and
// the most records a recall weighs, when [WithMaxCandidates] sets no other
// number.
const DefaultCandidates = 200

// A TagMatch is one key a recall narrows by, and the values of that key to
// accept.
//
// A record matches when it has the key with any one of those values. So the
// values within a match are alternatives, and a record must match every
// TagMatch of the recall.
type TagMatch struct {
	Key string

	// Values are the values of Key to accept. A match with no values matches
	// nothing.
	Values []string
}

// MatchTag returns a match for one key and the values given.
func MatchTag(key string, values ...string) TagMatch {
	return TagMatch{Key: key, Values: values}
}

// TagsMatch reports whether a record with tags passes matches as the Tags of
// a recall narrow it: the record has every key of matches, each with one of
// that match's values. Empty matches pass every record.
//
// An observation holds only its scope tag, so its tags are that one tag.
func TagsMatch(tags []Tag, matches []TagMatch) bool {
	for _, match := range matches {
		if !slices.ContainsFunc(tags, func(tag Tag) bool {
			return tag.Key == match.Key && slices.Contains(match.Values, tag.Value)
		}) {
			return false
		}
	}
	return true
}

// RecallQuery states what a recall looks for.
type RecallQuery struct {
	// Query is the text to search for. If empty, it only searches for chunks in
	// the selected conversation, if any.
	Query string

	// Conversation narrows the chunks a recall returns to the ones of one
	// conversation. It reaches the chunks and no other kind of record: a fact
	// and an observation are distilled across content, and tags are how an
	// application narrows those.
	//
	// A recall with no query answers from it: see [Engine.Recall].
	Conversation ConversationID

	// Types are the kinds of record to search. An empty Types searches every
	// kind that the store holds.
	Types []RecordType

	// Tags narrow the result: a record is returned when it matches every one
	// of them, and it matches one when it has that key with any of its values.
	// So more tags return fewer records, and more values within a tag return
	// more. Empty Tags returns every record of the partition.
	//
	// A request tagged team:engineering and team:ui reads the records of either
	// team under one key; a request tagged company:acme and user:bob reads the
	// records that have both keys. Use [MatchTag] to build one.
	//
	// The tag that a scope applies is matched here like any other tag, and it
	// is how a recall narrows to what one scope produced. A scope names the
	// key it writes, which is its own and need not be a key the content
	// carries, so a recall of that key reads the records of the passes whose
	// values it names.
	//
	// An observation carries its scope tag and no other, so a recall of two
	// keys never matches an observation.
	Tags []TagMatch

	// Class narrows to world claims or to experience claims. The zero Class
	// takes both.
	Class Class

	// TimeWindow narrows the recall to the records whose content falls in a
	// stretch of time. The zero TimeWindow takes every record, and either end
	// on its own is open: a From alone asks what has happened since, and a
	// Before alone what happened up to then.
	//
	// A record matches when it was said in the stretch, or when the period it
	// covers overlaps it. "What did I work on last week" is answered by both:
	// by what was said last week, and by a claim of any date that holds over
	// last week. An observation matches when any fact under it does.
	//
	// It narrows the searches themselves rather than what they returned, so the
	// budget is filled from the records of that stretch and not from whatever
	// part of the whole store happens to fall in it.
	TimeWindow TimeWindow

	// Boosts are what the recall multiplies a score by, beside what the
	// searches said. The zero Boosts applies none. [DefaultBoosts] suits a
	// recall across a partition and [BoostTurns] a read of one conversation.
	Boosts Boosts

	// Sort is the order the records come back in. It decides nothing about
	// which records come back: the budget is always filled from the ones that
	// score highest.
	Sort Sort

	// Budget is the number of tokens the result may cost.
	Budget int

	// ExcludeExternalID leaves out the chunks of the document that holds this
	// external identity. It reaches chunks and no other kind, in the way
	// Conversation does, and an empty string leaves out nothing.
	//
	// An application that reads a conversation to put it in a prompt uses it to
	// leave out the turn it is answering, which is in that prompt already. The
	// chunks are dropped before the budget is packed, so the budget is spent on
	// what comes back.
	ExcludeExternalID string

	// MinSimilarity is how near a record must be to this query, in cosine
	// similarity from -1 to 1, to come back from the search over meaning. A
	// search that sets none takes what the engine was opened with, which is
	// [DefaultMinSimilarity].
	//
	// Lower it to see what a store holds that a recall is passing over, and
	// read [Recall.MinSimilarity] for the floor that was applied. A floor of -1
	// leaves out nothing, and a floor of zero leaves out what points away from
	// the query.
	MinSimilarity optional.Optional[float64]

	// OmitSources leaves out a record that another record in the same result
	// was made from: a fact that a returned observation was consolidated from,
	// and the chunk a returned fact was extracted from.
	//
	// The three kinds say the same thing at different distances from what was
	// said, so a result holding all three spends the budget on one claim three
	// times. Set it where the records go in a prompt. Leave it unset to read
	// what the store holds, such as a list that walks from a summary to its
	// sources.
	//
	// It reads what matched, not what the budget kept, so a chunk is left out
	// because a fact of it matched even where that fact was dropped for a
	// observation of its own.
	OmitSources bool

	// Timelines asks for the events under each observation the recall returns.
	// They come back in [Memory.Timeline], oldest first, and they count
	// against the budget with the text of the observation.
	//
	// A timeline states the text of each temporal fact of its observation, so a
	// recall that asks for both kinds returns none of those facts on their own.
	// A recall that asks for no timeline returns every fact that the budget
	// holds, whatever observation collects it.
	Timelines bool
}

// recallMinFacts is the fewest facts an observation must hold to be returned by
// a recall.
//
// An observation under one fact says what that fact says and no more, so a
// recall that returned both would spend the budget on the same content two
// times, and the fact says it in the words it was said in. An observation opens
// under one fact and grows as more facts arrive, so this leaves out the ones
// that have not grown yet and returns them once they have.
//
// Consolidation reads the observations under this floor, because it searches
// the store itself rather than through this method. A call that could not read
// the observation a fact belongs to would open a second one for the same topic.
const recallMinFacts = 2

// Boosts are what a recall multiplies a score by, beside what the searches said
// about a record. The zero Boosts applies none of them, and the searches settle
// the order alone.
//
// Each of these says something the searches could not, and each multiplies
// rather than adds, so it changes a score in proportion to what the searches
// made of the record. An added bonus would let a recent record of low relevance
// pass an old record of high relevance.
type Boosts struct {
	// Recency lifts a record by how recently its content was said, counted
	// from the day it was said and not from the period it covers. A claim
	// written last week about a decision of ten years ago is the newest word
	// on that decision.
	//
	// Origin lifts a record that a participant stated over one that extraction
	// concluded.
	//
	// Each is the half-width of a multiplier around one. At a Recency of 0.10,
	// content said today takes 1.10, content a hundred days old takes 1.05,
	// and content a year old or older takes 0.92, which is the bottom because
	// the age it reads is held a little above zero. At an Origin of 0.05, a
	// stated record takes 1.05 and an inferred one 0.95.
	//
	// A record that says nothing about a boost is left where it is: a record
	// with no date, and a record of no origin, each take 1.0.
	Recency float64
	Origin  float64

	// Turn lifts a record by how near the head of its conversation it sits.
	// The head is the newest turn of that conversation, a turn is one
	// document, and every chunk of one document sits at the same distance
	// back.
	//
	// The multiplier is 1 + Turn/distance, counting the newest turn as one. So
	// Turn is what the newest turn is lifted by, and every turn behind it
	// takes a share of that. At a Turn of 0.5:
	//
	//	the newest turn    ×1.50
	//	one turn back      ×1.25
	//	two turns back     ×1.17
	//	four turns back    ×1.10
	//
	// TurnsBack is how far back the lift reaches, counting the newest turn as
	// one. A record further back takes no lift, so the multiplier steps from
	// 1 + Turn/TurnsBack to 1 at that edge. It is also how much the recall
	// reads to find the distances, so a larger TurnsBack lifts more turns and
	// costs more rows. TurnsBack of zero takes [DefaultRecentTurns].
	//
	// The lift multiplies what the searches said, so it settles which of two
	// records to keep and it never puts a turn in a recall that no search
	// returned. A recall that has no conversation has no turn to read, and a
	// recall with no query runs no search and applies no boost at all: it
	// answers with the turns that the budget holds, and [Engine.Recall] gives
	// that read.
	Turn      float64
	TurnsBack int
}

// DefaultBoosts lifts a record by how recently its content was said and by
// whether a participant stated it. It is what suits a recall across a
// partition.
func DefaultBoosts() Boosts { return Boosts{Recency: 0.10, Origin: 0.05} }

// BoostTurns lifts a record by how near the head of its conversation it sits,
// which is what suits a recall that searches one conversation. It lifts the
// newest turn by half, and it reaches [DefaultRecentTurns] turns back.
func BoostTurns() Boosts { return Boosts{Turn: 0.5, TurnsBack: DefaultRecentTurns} }

// DefaultRecentTurns is how many turns back a recall treats as recent when
// [Boosts.TurnsBack] does not set another number.
//
// It is short. The turn boost is there to settle which of two matches to keep,
// and a window that reaches far back lifts turns that are old and barely
// matched both.
const DefaultRecentTurns = 5

// A Sort is the order that a recall returns its records in. It decides nothing
// about which records come back: a recall always fills its budget from the
// records that score highest, and this orders the ones it kept.
type Sort uint8

const (
	// SortScore returns the records best first.
	SortScore Sort = iota

	// SortSequence returns them in the order they were said in a conversation:
	// by the sequence of the document, and then by the place of the chunk in
	// it. A record that belongs to no conversation keeps the order it had.
	SortSequence

	// SortDate returns them oldest first, by the day the content was said.
	SortDate
)

// A RecallOption changes one recall. Its absence is the ordinary read.
type RecallOption func(*recallOptions)

type recallOptions struct {
	// dropped says whether to return the records that were weighed and not
	// kept, with the text of each one.
	dropped bool
}

// WithDropped asks a recall to return what it weighed and did not keep, in
// [Recall.Dropped].
//
// It reads the text of every record the searches returned, where an ordinary
// recall reads the text of what it keeps and of nothing else. Use it to see
// why a record did not come back, and not on the path of an agent.
func WithDropped() RecallOption {
	return func(o *recallOptions) { o.dropped = true }
}

// recallWith gathers the options of one recall.
func recallWith(opts []RecallOption) recallOptions {
	var out recallOptions
	for _, opt := range opts {
		opt(&out)
	}
	return out
}

// Recall finds the records that answer a query, within a token budget.
//
// It runs two searches, merges them by the position of each record in each
// one, and returns as many of the best as the budget holds. A record that does
// not fit is skipped and the packing continues, so one long record does not
// cost the shorter ones behind it.
//
// A recall with no query answers from the conversation it names: the chunks of
// that conversation that its tags and its time window allow, walked back from
// the newest turn while the budget holds, in the order they were said. It is what a working memory read is, and it
// searches nothing, so it reaches the chunks of a document ingested with
// [IndexNone] as well. A recall with no query and no conversation returns
// nothing, because nothing was asked.
func (e *Engine) Recall(ctx context.Context, p Partition, q RecallQuery, opts ...RecallOption) (out Recall[Memory], err error) {
	ctx, done := trace.Start(ctx, "recall")
	defer done()
	trace.Add(ctx, "query", q.Query)

	with := recallWith(opts)
	if q.Budget <= 0 {
		return out, errors.New("mnemonic: the budget of a recall is zero")
	}
	out.Budget = q.Budget
	started := time.Now()
	defer func() { out.Took.Total = time.Since(started) }()

	if q.Query == "" {
		return out, e.turns(ctx, p, q, &out)
	}

	out.MinSimilarity = e.recall.Similar(q.MinSimilarity)
	filter := store.RecallFilter{
		Types:        sliceOf(q.Types, func(t RecordType) store.RecordType { return store.RecordType(t) }),
		Tags:         storeMatches(q.Tags),
		Class:        store.Class(q.Class),
		Conversation: store.ConversationID(q.Conversation),
		TimeWindow:   storeWindow(q.TimeWindow),
		MinFacts:     recallMinFacts,
	}

	out.Depth = e.recall.Depth()
	trace.Add(ctx, "depth", out.Depth)
	trace.Add(ctx, "budget", q.Budget)

	// The query becomes a vector before the transaction opens, because the
	// call leaves the process and a transaction holds a store connection. The
	// embedder is the active one of this partition.
	set, err := e.embedderSet(ctx, store.Partition(p))
	if err != nil {
		return out, err
	}
	asked := e.recall.Embed(ctx, set.Active, q.Query)
	out.Took.Embed, out.EmbedError = asked.Took, asked.Err

	// The searches, the packing and the rows of what the packing kept read one
	// state of the store.
	var found recall.Search
	err = e.store.Read(ctx, store.Partition(p), func(ctx context.Context, tx store.ReadTx) error {
		var err error
		found, err = e.recall.Run(ctx, tx, recall.Query{
			Words:         q.Query,
			Vector:        asked.Embedding,
			Filter:        filter,
			MinSimilarity: q.MinSimilarity,
		})
		if err != nil {
			return err
		}
		out.Took.Meaning, out.Took.Text = found.Meaning, found.Text
		out.MeaningFound, out.TextFound = found.MeaningFound, found.TextFound
		out.Weighed = len(found.Hits)
		if len(found.Hits) == 0 {
			return nil
		}

		omit, err := omitted(ctx, tx, q, found.Hits)
		if err != nil {
			return err
		}
		found.Hits = withoutOmitted(found.Hits, omit)
		if len(found.Hits) == 0 {
			return nil
		}

		var recent map[store.ChunkID]int
		if q.Boosts.Turn > 0 && q.Conversation != "" {
			// How far back each of the last turns sits. Nothing enters a
			// recall from this: it lifts a chunk that a search already found.
			at := time.Now()
			costs, err := tx.RecentChunks(ctx, store.ConversationID(q.Conversation),
				turnsBack(q.Boosts), store.RecallFilter{})
			out.Took.Recent = time.Since(at)
			if err != nil {
				return err
			}
			recent = turnsOf(costs)
		}
		timelines, err := timelinesOf(ctx, tx, q, found.Hits)
		if err != nil {
			return err
		}

		// The budget is packed from what the searches and the store said about
		// each record, so the rows are read for only the records it keeps. Up
		// to here the recall has read no text.
		pctx, pdone := trace.Start(ctx, "pack the budget")
		cands := candidates(found.Hits, timelines, recent)
		kept, left, spent := e.recall.Pack(pctx, cands, q.Budget, boostsOf(q.Boosts), with.dropped)
		trace.Add(pctx, "kept", len(kept))
		trace.Add(pctx, "spent", spent)
		trace.Add(pctx, "budget", q.Budget)
		pdone()

		refs := make([]store.RecordRef, 0, len(kept)+len(left))
		for _, w := range kept {
			refs = append(refs, found.Hits[w.At].Ref)
		}
		for _, w := range left {
			refs = append(refs, found.Hits[w.At].Ref)
		}
		rctx, rdone := trace.Start(ctx, "read the rows")
		defer rdone()
		trace.Add(rctx, "refs", len(refs))
		at := time.Now()
		set, err := tx.Records(rctx, refs)
		out.Took.Read = time.Since(at)
		if err != nil {
			return err
		}
		rows := withTimelines(memories(set), timelines)
		out.Spent = spent
		out.Records = scored(kept, found.Hits, cands, rows)
		out.Dropped = scored(left, found.Hits, cands, rows)
		return nil
	})
	if err != nil || len(found.Hits) == 0 {
		return out, err
	}
	sortRecords(out.Records, q.Sort)
	return out, nil
}

// turns answers a recall that has no query.
//
// The chunks of the conversation come back from the newest turn until the
// budget is full, in the order they were said. The walk stops at the first
// chunk that does not fit rather than passing over it, so what comes back is
// the end of the conversation and not a set of pieces with holes in it.
//
// Nothing here searches, so the index and the embedding of a chunk are not
// read, and a chunk of a document ingested with [IndexNone] comes back like
// any other.
//
// Tags and TimeWindow narrow the chunks as they narrow a search of chunks: by
// the tags and the time of the document of each chunk. Class and Timelines
// narrow no chunk, so they narrow nothing here.
func (e *Engine) turns(ctx context.Context, p Partition, q RecallQuery, out *Recall[Memory]) error {
	ctx, done := trace.Start(ctx, "the turns of a conversation")
	defer done()
	if q.Conversation == "" || !searches(q.Types, RecordChunk) {
		// No query and no conversation to answer from, so nothing was asked.
		return nil
	}
	at := time.Now()
	var costs []store.ChunkCost
	var omit map[store.RecordRef]bool
	if err := e.store.Read(ctx, store.Partition(p), func(ctx context.Context, tx store.ReadTx) error {
		var err error
		costs, err = tx.RecentChunks(ctx, store.ConversationID(q.Conversation), 0, store.RecallFilter{
			Tags:       storeMatches(q.Tags),
			TimeWindow: storeWindow(q.TimeWindow),
		})
		if err != nil {
			return err
		}
		// Nothing here searches, so no fact and no observation is in the
		// answer and only the excluded document leaves anything out.
		omit, err = omitted(ctx, tx, q, nil)
		return err
	}); err != nil {
		return translate(err)
	}
	out.Took.Recent = time.Since(at)
	out.Weighed = len(costs)
	trace.Add(ctx, "chunks", len(costs))

	refs := make([]store.RecordRef, 0, len(costs))
	left := q.Budget
	for _, cost := range costs {
		ref := store.RecordRef{Type: store.RecordChunk, ID: int64(cost.ID)}
		if omit[ref] {
			continue
		}
		if cost.Tokens > left && len(refs) > 0 {
			break
		}
		refs = append(refs, ref)
		left -= cost.Tokens
	}
	if len(refs) == 0 {
		return nil
	}

	at = time.Now()
	var set store.RecordSet
	if err := e.store.Read(ctx, store.Partition(p), func(ctx context.Context, tx store.ReadTx) error {
		var err error
		set, err = tx.Records(ctx, refs)
		return err
	}); err != nil {
		return translate(err)
	}
	out.Took.Read = time.Since(at)

	rows := memories(set)
	out.Records = make([]Scored[Memory], 0, len(refs))
	for _, ref := range refs {
		m, ok := rows[ref]
		if !ok {
			// The chunk went between the walk and the read.
			continue
		}
		out.Records = append(out.Records, Scored[Memory]{Record: m, Tokens: m.Tokens})
		out.Spent += m.Tokens
	}
	// The walk took them newest first, and they are read in the order they
	// were said.
	sortRecords(out.Records, SortSequence)
	if q.Sort != SortScore {
		sortRecords(out.Records, q.Sort)
	}
	trace.Add(ctx, "kept", len(out.Records))
	trace.Add(ctx, "spent", out.Spent)
	return nil
}

// timelinesOf reads the events under the observations that a search found, for
// a recall that asked for timelines, and reads nothing for a recall that did
// not. The events count against the budget, so they are read before it is
// packed.
func timelinesOf(ctx context.Context, tx store.ReadTx, q RecallQuery, hits []recall.Hit) (map[store.ObservationID][]store.TimelineEntry, error) {
	if !q.Timelines {
		return nil, nil
	}
	var ids []store.ObservationID
	for _, hit := range hits {
		if hit.Ref.Type == store.RecordObservation {
			ids = append(ids, store.ObservationID(hit.Ref.ID))
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	timelines, err := tx.ObservationTimelines(ctx, ids)
	trace.Add(ctx, "observations with events", len(timelines))
	return timelines, err
}

// omitted are the records that a recall leaves out of what its searches found,
// before the budget is packed, so the budget is spent on what comes back.
//
// Both reasons to leave a record out are read from what matched rather than
// from what the budget kept: a chunk goes because a fact of it matched, whether
// or not that fact is in the answer.
func omitted(
	ctx context.Context,
	tx store.ReadTx,
	q RecallQuery,
	hits []recall.Hit,
) (map[store.RecordRef]bool, error) {
	if q.ExcludeExternalID == "" && !q.OmitSources {
		return nil, nil
	}
	out := make(map[store.RecordRef]bool)

	if q.OmitSources {
		var factIDs []store.FactID
		matched := make(map[store.RecordRef]bool, len(hits))
		for _, hit := range hits {
			matched[hit.Ref] = true
			if hit.Ref.Type == store.RecordFact {
				factIDs = append(factIDs, store.FactID(hit.Ref.ID))
			}
		}

		if len(factIDs) > 0 {
			// A fact that a matched observation was consolidated from says
			// what that observation says, in the words of one of its sources.
			observations, err := tx.ObservationsOfFacts(ctx, factIDs)
			if err != nil {
				return nil, err
			}
			for id, of := range observations {
				for _, observation := range of {
					ref := store.RecordRef{Type: store.RecordObservation, ID: int64(observation)}
					if matched[ref] {
						out[store.RecordRef{Type: store.RecordFact, ID: int64(id)}] = true
						break
					}
				}
			}

			// The chunk a matched fact was extracted from says what the fact
			// says, in the words it was said in.
			facts, err := tx.Facts(ctx, factIDs)
			if err != nil {
				return nil, err
			}
			for _, fact := range facts {
				if fact.Chunk != 0 {
					out[store.RecordRef{Type: store.RecordChunk, ID: int64(fact.Chunk)}] = true
				}
			}
		}
	}

	if q.ExcludeExternalID != "" {
		chunks, err := chunksOfExternalID(ctx, tx, q.ExcludeExternalID)
		if err != nil {
			return nil, err
		}
		for _, id := range chunks {
			out[store.RecordRef{Type: store.RecordChunk, ID: int64(id)}] = true
		}
	}
	return out, nil
}

// chunksOfExternalID are the chunks of the document that holds one external
// identity, and none where the partition holds no such document.
func chunksOfExternalID(ctx context.Context, tx store.ReadTx, externalID string) ([]store.ChunkID, error) {
	document, err := tx.DocumentByExternalID(ctx, externalID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []store.ChunkID
	var cursor string
	for {
		page, err := tx.Chunks(ctx, document.ID, store.ChunkSearch{Cursor: cursor, Limit: chunkPage})
		if err != nil {
			return nil, err
		}
		for _, chunk := range page.Records {
			out = append(out, chunk.ID)
		}
		if page.Last || page.Cursor == "" {
			return out, nil
		}
		cursor = page.Cursor
	}
}

// chunkPage is how many chunks of one document are read at a time when finding
// the ones to leave out. A conversation turn is one message, so it is well
// under this.
const chunkPage = 500

// withoutOmitted are the hits that are not left out.
func withoutOmitted(hits []recall.Hit, omit map[store.RecordRef]bool) []recall.Hit {
	if len(omit) == 0 {
		return hits
	}
	out := make([]recall.Hit, 0, len(hits))
	for _, hit := range hits {
		if !omit[hit.Ref] {
			out = append(out, hit)
		}
	}
	return out
}

// searches reports whether a recall of these types searches one of them. An
// empty set searches every kind.
func searches(types []RecordType, t RecordType) bool {
	if len(types) == 0 {
		return true
	}
	for _, held := range types {
		if held == t {
			return true
		}
	}
	return false
}

// turnsBack is how far back the turn boost of a recall reaches.
func turnsBack(b Boosts) int {
	if b.TurnsBack < 1 {
		return DefaultRecentTurns
	}
	return b.TurnsBack
}

// turnsOf says how far back each chunk of the last turns sits, counting the
// newest turn as one. The costs arrive newest turn first, and a turn is a
// document, so every chunk of one document is the same distance back.
func turnsOf(costs []store.ChunkCost) map[store.ChunkID]int {
	out := make(map[store.ChunkID]int, len(costs))
	turn, last := 0, store.DocumentID(0)
	for i, cost := range costs {
		if i > 0 && cost.Document != last {
			turn++
		}
		last = cost.Document
		out[cost.ID] = turn + 1
	}
	return out
}

// turnBack is how far back a record sits from the head of its conversation.
// Only a chunk belongs to a turn, so nothing else reads the walk.
func turnBack(recent map[store.ChunkID]int, ref store.RecordRef) int {
	if ref.Type != store.RecordChunk {
		return 0
	}
	return recent[store.ChunkID(ref.ID)]
}

// boostsOf turns the boosts a caller named into the ones the packing reads.
func boostsOf(b Boosts) recall.Boosts {
	return recall.Boosts{Recency: b.Recency, Origin: b.Origin, Turn: b.Turn}
}

// The ceiling that [DefaultCandidates] documents is the one the arms hold to
// for an engine that was given no other. They are stated in two places, one
// for the godoc of this package and one for the package that searches, so this
// keeps them one number.
func init() {
	if DefaultCandidates != recall.DefaultCandidates {
		panic("mnemonic: DefaultCandidates and the depth of a search disagree")
	}
}
