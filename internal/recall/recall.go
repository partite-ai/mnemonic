// Package recall finds the records of a partition that answer a query.
//
// A search runs two arms over one query and merges what they found. Each arm
// asks a different question — which records hold these words, which records
// are near this meaning — and their scores share no scale, so the merge works
// on the position of a record inside each arm.
//
// The package holds the mechanism and none of the vocabulary an application
// reads. It returns identities, places and the rank attributes of each record,
// and the engine decides the budget, reads the rows of the records it keeps,
// and builds what it hands back.
package recall

import (
	"context"
	"fmt"
	"time"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mnemonic/store"
	"github.com/partite-ai/mnemonic/trace"
)

// An Engine searches the records of a partition.
//
// One engine serves every recall of a store. Its methods hold no state of a
// search and are safe to call from several goroutines at once.
type Engine struct {
	store store.Store

	// similar is how near a record must be to what a search asks for, in cosine
	// similarity, to be returned by the arm that searches by meaning.
	similar float64

	// most is the ceiling on the depth of a search: the most records that any
	// arm returns, however large the budget of a recall is. It is
	// [DefaultCandidates] for an engine that was given no other number.
	most int
}

// New returns an engine that searches a store.
//
// Similar is how near a record must be to what a search asks for to be returned
// by the arm that searches by meaning. The last is the ceiling on the depth of a
// search, and zero or less takes [DefaultCandidates].
//
// The embedder that turns a query into a vector is given to [Engine.Embed],
// because the embedder of one partition is not the embedder of another.
func New(s store.Store, similar float64, most int) *Engine {
	if most < 1 {
		most = DefaultCandidates
	}
	return &Engine{store: s, similar: similar, most: most}
}

// A Hit is one record that the arms found: what each of them said about it,
// what the merge made of that, and what the store holds that a caller packs a
// budget by.
type Hit struct {
	Ref   store.RecordRef
	Ranks Ranks

	// Score is what the merge weighed this record at, before the boosts that a
	// caller adds. [Score] gives it for a merge by rank, and the place in the
	// order gives it for a merge that interleaves the arms.
	Score float64

	// TextScore and MeaningScore are what each search measured about this
	// record, each on its own scale, and zero for a search that did not
	// return it. See [store.Found].
	TextScore    float64
	MeaningScore float64

	// Attributes are what the store holds about the record that ranks it apart
	// from the arms. A caller packs a budget from them and reads the rows of
	// only the records it keeps.
	Attributes store.RankAttributes
}

// A Query is one search of the records of a partition.
type Query struct {
	// Words are the words to search for. An empty Words runs no search over
	// words and no walk over the graph.
	Words string

	// Vector is the query as a vector. An empty Vector runs no search by
	// meaning. [Engine.Embed] turns the text of a query into one, and a search
	// for the text of a record the store holds passes the vector it holds.
	Vector store.Embedding

	// Filter states which records the arms may return.
	Filter store.RecallFilter

	// MinSimilarity is how near a record must be to the query, in cosine
	// similarity, to come back from the search over meaning. A query that sets
	// none takes the floor the engine was opened with.
	MinSimilarity optional.Optional[float64]

	// Interleave merges the arms by taking the top of each in turn rather than
	// by reciprocal rank fusion. See [fusion.interleave] for what reads it.
	Interleave bool
}

// A Search is what the arms of one query found.
type Search struct {
	// Hits are the records, best first.
	Hits []Hit

	// TextFound and MeaningFound are how many records those two arms returned.
	TextFound    int
	MeaningFound int

	// Meaning and Text are how long each arm took.
	Meaning time.Duration
	Text    time.Duration
}

// Run searches the records of a partition inside a read transaction the caller
// holds, and merges what the arms found.
//
// It makes no call that leaves the process, so a caller runs several searches
// and reads their rows in one transaction, and every search reads one state of
// the store.
//
// The arms run in order, because the second reads what the first found: the
// search over words walks the graph out from the entities of the records that
// the search by meaning put first.
func (e *Engine) Run(ctx context.Context, tx store.ReadTx, q Query) (Search, error) {
	var out Search
	vector := q.Vector
	fused := newFusion(e.most)
	q.Filter.MinSimilarity = e.Similar(q.MinSimilarity)

	var entities []store.EntityID
	if len(vector.Vector) > 0 {
		ctx, done := trace.Start(ctx, "search the meaning")
		at := time.Now()
		near, seeds, err := tx.SearchEmbedding(ctx, q.Filter, vector, e.most, graphSeedsOf(q.Filter))
		out.Meaning = time.Since(at)
		trace.Add(ctx, "found", len(near))
		done()
		if err != nil {
			return out, err
		}
		fused.addFound(armMeaning, near)
		entities = seeds
	}

	// The search over words reads the entities of the records the search by
	// meaning found best, so it runs after that one. See graphSeedsOf.
	if q.Words != "" {
		ctx, done := trace.Start(ctx, "search the words")
		at := time.Now()
		text, err := tx.SearchText(ctx, q.Filter, q.Words, entities, e.most)
		out.Text = time.Since(at)
		trace.Add(ctx, "seeds", len(entities))
		trace.Add(ctx, "found", len(text))
		done()
		if err != nil {
			return out, err
		}
		fused.addFound(armText, text)
	}

	// Each arm could speak about every record that either of them reached, so
	// a record an arm did not return is one it put below what it did return.
	// The exception is a chunk that holds no embedding, which the search over
	// meaning could not have ranked at all, and coverChunks puts an estimate in
	// its place.
	if q.Words != "" {
		fused.ran(armText)
	}
	if len(vector.Vector) > 0 {
		fused.ran(armMeaning)
	}
	out.TextFound, out.MeaningFound = fused.found[armText], fused.found[armMeaning]
	attributes, err := attributesOf(ctx, tx, fused, vector.Format)
	if err != nil {
		return out, err
	}
	coverChunks(fused, attributes, vector.Format)

	merge := (*fusion).rank
	if q.Interleave {
		merge = (*fusion).interleave
	}
	order := merge(fused)
	if len(order) > e.most {
		order = order[:e.most]
	}
	out.Hits = make([]Hit, 0, len(order))
	for i, r := range order {
		held, ok := attributes[r.Ref]
		if !ok {
			// The store holds no row for it, so there is nothing to return.
			continue
		}
		text, meaning := fused.scoresOf(r.Ref)
		hit := Hit{
			Ref: r.Ref, Ranks: fused.ranksOf(r.Ref), Score: r.Score,
			TextScore: text, MeaningScore: meaning, Attributes: held,
		}
		if q.Interleave {
			// The arms were taken in turn, so the place in that order is what
			// the budget fills from. A score by rank would put the record that
			// one arm ranked first and the others did not return back where
			// interleaving lifted it from.
			hit.Score = relevance(i, len(order))
		}
		out.Hits = append(out.Hits, hit)
	}
	return out, nil
}

// attributesOf reads the rank attributes of every record that the arms found,
// under its reference, in one read. The merge reads whether a chunk holds an
// embedding, and a caller packs a budget from the rest.
func attributesOf(ctx context.Context, tx store.ReadTx, f *fusion, format store.EmbeddingFormat) (map[store.RecordRef]store.RankAttributes, error) {
	if len(f.order) == 0 {
		return nil, nil
	}
	held, err := tx.RankAttributes(ctx, f.order, format)
	if err != nil {
		return nil, fmt.Errorf("read what the records found are ranked by: %w", err)
	}
	out := make(map[store.RecordRef]store.RankAttributes, len(held))
	for _, a := range held {
		out[a.Ref] = a
	}
	return out, nil
}

// coverChunks marks the chunks that the search over meaning could not have
// ranked, so that an estimate stands in for what it would have said about them.
//
// A chunk takes its embedding from work that runs after the ingest call
// returns, so there is a window where a chunk exists and no vector of it does.
// A fact, an observation and a conclusion each take their embedding in the call
// that writes them, so the search covers those as soon as they exist.
func coverChunks(f *fusion, attributes map[store.RecordRef]store.RankAttributes, format store.EmbeddingFormat) {
	if format.Model == "" || f.found[armMeaning] == 0 {
		// No search over meaning ran, so it left nothing uncovered.
		return
	}
	expect := f.expect()
	for _, ref := range f.order {
		if ref.Type != store.RecordChunk {
			continue
		}
		if held, ok := attributes[ref]; !ok || held.Embedded {
			continue
		}
		f.at[ref][armMeaning].Absent = expect
	}
}

// DefaultCandidates is the most records that any arm returns when a caller
// states no other number. The engine above states the same number, as the
// default it documents.
const DefaultCandidates = 200

// Depth is how many records each arm is asked for: the ceiling the engine was
// made with. Every search asks for it, whatever the budget of the recall.
//
// An arm returns its records best first, so a budget that holds few records
// takes the top of each list and leaves the rest. Asking for the ceiling costs
// the searches little more than asking for fewer: a search over vectors
// computes the distance of every vector it allows, and a search over words
// scores every record that matches, whatever the limit. What grows with the
// depth is the merge and the rank attributes read for the records a recall
// weighs.
func (e *Engine) Depth() int {
	return e.most
}

// Similar is the floor one search applies: the one it asked for, or the one
// this engine was opened with where it asked for none.
func (e *Engine) Similar(asked optional.Optional[float64]) float64 {
	if asked.HasValue() {
		return asked.Value()
	}
	return e.similar
}
