package extract

import (
	"reflect"
	"testing"

	"github.com/partite-ai/mnemonic/internal/extract/modelmessages"
	"github.com/partite-ai/mnemonic/store"
)

func keys(n int) map[string]store.FactID {
	out := make(map[string]store.FactID, n)
	for i := range n {
		out[factKey(i)] = store.FactID(i + 1)
	}
	return out
}

func TestReplacedTakesTheFactsAModelNamed(t *testing.T) {
	got := factMergesOf([]modelmessages.Merged{
		{Fact: "f1", Into: "f3"},
		{Fact: "f2", Into: "f3"},
	}, keys(3))
	want := []store.FactMerge{{Fact: 1, Into: 3}, {Fact: 2, Into: 3}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("factMergesOf() = %v, want %v", got, want)
	}
}

func TestReplacedFollowsAChainToTheFactThatIsKept(t *testing.T) {
	// f1 is replaced by f2, and f2 by f3. The end of the chain is kept, so
	// both of the others go.
	got := factMergesOf([]modelmessages.Merged{
		{Fact: "f1", Into: "f2"},
		{Fact: "f2", Into: "f3"},
	}, keys(3))
	want := []store.FactMerge{{Fact: 1, Into: 2}, {Fact: 2, Into: 3}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("factMergesOf() = %v, want %v", got, want)
	}
}

func TestReplacedKeepsAFactThatNothingWouldBeLeftOf(t *testing.T) {
	for _, test := range []struct {
		name   string
		merged []modelmessages.Merged
	}{
		{"a fact of no call", []modelmessages.Merged{{Fact: "f1", Into: "f9"}}},
		{"a fact that no call holds", []modelmessages.Merged{{Fact: "f9", Into: "f1"}}},
		{"a circle", []modelmessages.Merged{
			{Fact: "f1", Into: "f2"},
			{Fact: "f2", Into: "f1"},
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := factMergesOf(test.merged, keys(2)); got != nil {
				t.Errorf("factMergesOf() = %v, want nothing marked", got)
			}
		})
	}
}

func TestReplacedReadsOneAnswerForEachFact(t *testing.T) {
	// The second answer for f1 names a fact that is itself replaced. The first
	// answer is the one that counts, so f1 still goes.
	got := factMergesOf([]modelmessages.Merged{
		{Fact: "f1", Into: "f2"},
		{Fact: "f1", Into: "f1"},
	}, keys(2))
	want := []store.FactMerge{{Fact: 1, Into: 2}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("factMergesOf() = %v, want %v", got, want)
	}
}

func TestMergedReadsBothSidesOfABoundaryAndOneScope(t *testing.T) {
	// The facts of the chunk that a batch drew on, and the facts that the
	// batch wrote from them. A fact of another scope replaces none of them,
	// and a fact that another fact replaced already is decided.
	of := []store.Fact{
		{ID: 1, Scope: "7", State: store.FactActive},
		{ID: 2, Scope: "9", State: store.FactActive},
		{ID: 3, Scope: "7", State: store.FactMerged},
	}
	by := []store.Fact{
		{ID: 4, Scope: "7", State: store.FactActive},
		{ID: 1, Scope: "7", State: store.FactActive},
	}
	got := factsToCompare(of, by, "7")
	want := []store.FactID{1, 4}
	ids := make([]store.FactID, len(got))
	for i, f := range got {
		ids[i] = f.ID
	}
	if !reflect.DeepEqual(ids, want) {
		t.Errorf("factsToCompare() = %v, want the active facts of scope 7, each one time", ids)
	}
}

func TestDrawnOnNamesTheChunksBeforeTheBatchThatAFactCameFrom(t *testing.T) {
	// The store returns the chunks before a batch newest first, and the labels
	// of a call count from the oldest.
	before := []store.SourceChunk{
		{Chunk: store.Chunk{ID: 20}},
		{Chunk: store.Chunk{ID: 10}},
	}
	batch := []store.SourceChunk{{Chunk: store.Chunk{ID: 30}}}
	byLabel, inBatch := chunksByLabel(before, batch)

	for _, c := range []struct {
		name string
		fact modelmessages.Fact
		want []store.ChunkID
	}{
		{"of the batch alone", modelmessages.Fact{Sources: []string{"c3"}}, nil},
		{"of the oldest chunk as well", modelmessages.Fact{Sources: []string{"c1", "c3"}}, []store.ChunkID{10}},
		{"of both chunks before it", modelmessages.Fact{Sources: []string{"c1", "c2", "c3"}}, []store.ChunkID{10, 20}},
		{"of a chunk this call never read", modelmessages.Fact{Sources: []string{"c8", "c3"}}, nil},
	} {
		if got := backgroundChunksOfFact(c.fact, byLabel, inBatch); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: backgroundChunksOfFact() = %v, want %v", c.name, got, c.want)
		}
	}
	if got := chunkOfFact(modelmessages.Fact{Sources: []string{"c1"}}, byLabel, inBatch, batch); got != 30 {
		t.Errorf("a fact of the background is written against %d, want the head of the batch", got)
	}
	if got := chunkOfFact(modelmessages.Fact{Sources: []string{"c3"}}, byLabel, inBatch, batch); got != 30 {
		t.Errorf("a fact of the batch is written against %d, want the chunk it names", got)
	}
}
