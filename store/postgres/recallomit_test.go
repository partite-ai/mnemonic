package postgres

import (
	"fmt"
	"strings"
	"testing"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mnemonic"
)

// namedTurns ingests turns into one conversation, each with an external
// identity of its own, and returns the identity of the last.
func namedTurns(t *testing.T, e *mnemonic.Engine, id mnemonic.ConversationID, turns ...string) string {
	t.Helper()
	var last string
	for i, turn := range turns {
		last = fmt.Sprintf("request:%d", i)
		if _, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{
			ExternalID:   last,
			Conversation: id,
			Sequence:     int64(i),
		}, strings.NewReader(turn)); err != nil {
			t.Fatalf("Ingest() = %v", err)
		}
	}
	return last
}

func held(t *testing.T, got mnemonic.Recall[mnemonic.Memory], want string) bool {
	t.Helper()
	for _, record := range got.Records {
		if strings.Contains(record.Record.Text, want) {
			return true
		}
	}
	return false
}

// A read of a conversation leaves out the document excluded, and keeps the
// turns around it.
func TestAReadOfAConversationLeavesOutTheDocumentExcluded(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	last := namedTurns(t, e, "conv-1", "I moved to Berlin.", "Do you like it?", "Very much.")

	got, err := e.Recall(t.Context(), "tenant", mnemonic.RecallQuery{
		Conversation:      "conv-1",
		Types:             []mnemonic.RecordType{mnemonic.RecordChunk},
		Budget:            500,
		ExcludeExternalID: last,
	})
	if err != nil {
		t.Fatalf("Recall() = %v", err)
	}
	if held(t, got, "Very much") {
		t.Errorf("the read holds the turn it excluded: %q", texts(got.Records))
	}
	if !held(t, got, "Berlin") || !held(t, got, "Do you like it") {
		t.Errorf("the read = %q, want the turns around the one excluded", texts(got.Records))
	}
}

// A search of a conversation leaves the excluded document out however well it
// answers the query.
func TestASearchOfAConversationLeavesOutTheDocumentExcluded(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	last := namedTurns(t, e, "conv-1",
		"I moved to Berlin.", "Do you like it?", "Berlin is very cold in January.")

	got, err := e.Recall(t.Context(), "tenant", mnemonic.RecallQuery{
		Query:             "Berlin",
		Conversation:      "conv-1",
		Types:             []mnemonic.RecordType{mnemonic.RecordChunk},
		Budget:            500,
		ExcludeExternalID: last,
	})
	if err != nil {
		t.Fatalf("Recall() = %v", err)
	}
	if held(t, got, "very cold") {
		t.Errorf("the search holds the turn it excluded: %q", texts(got.Records))
	}
	if !held(t, got, "I moved to Berlin") {
		t.Errorf("the search = %q, want the other turn about Berlin", texts(got.Records))
	}
}

// An identity the partition does not hold leaves out nothing.
func TestAnExcludedIdentityThatIsNotThereLeavesOutNothing(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	namedTurns(t, e, "conv-1", "I moved to Berlin.", "Do you like it?")

	got, err := e.Recall(t.Context(), "tenant", mnemonic.RecallQuery{
		Conversation:      "conv-1",
		Types:             []mnemonic.RecordType{mnemonic.RecordChunk},
		Budget:            500,
		ExcludeExternalID: "request:404",
	})
	if err != nil {
		t.Fatalf("Recall() = %v", err)
	}
	if len(got.Records) != 2 {
		t.Errorf("the read returned %d turns, want both", len(got.Records))
	}
}

// A recall that omits sources returns the observation alone: the facts it was
// consolidated from say what it says, one source at a time.
func TestARecallThatOmitsSourcesLeavesOutTheFactsOfAnObservation(t *testing.T) {
	s := withFacts(t, []factOut{
		{Text: "Bob moved to Lisbon", Class: "world", Entities: []string{"Bob", "Lisbon"}},
		{Text: "Bob found a flat in Lisbon", Class: "world", Entities: []string{"Bob", "Lisbon"}},
	})
	consolidatedInto(t, s, createOne)
	e := newEngine(t, s)

	query := mnemonic.RecallQuery{
		Query:  "Lisbon",
		Types:  []mnemonic.RecordType{mnemonic.RecordObservation, mnemonic.RecordFact},
		Budget: 500,
	}
	facts, observations := kindsOf(t, e, query)
	if observations != 1 || facts != 2 {
		t.Fatalf("a recall that keeps sources returned %d observations and %d facts,"+
			" want one and two", observations, facts)
	}

	query.OmitSources = true
	facts, observations = kindsOf(t, e, query)
	if observations != 1 {
		t.Errorf("the recall returned %d observations, want the one that was written", observations)
	}
	if facts != 0 {
		t.Errorf("the recall returned %d facts, want none under an observation it returned", facts)
	}
}

// A recall that omits sources leaves out the chunk a fact was extracted from.
func TestARecallThatOmitsSourcesLeavesOutTheChunkOfAFact(t *testing.T) {
	s := open(t, WithCommonTerms(1))
	// The turn says what the fact says, in the words it was said in, so a query
	// for either reaches both.
	runExtraction(t, s,
		extracting(factOut{Text: "Bob moved to Lisbon", Class: "world",
			Entities: []string{"Bob", "Lisbon"}}),
		mnemonic.DocumentInput{}, "Bob told me he has moved to Lisbon.")
	e := newEngine(t, s)

	query := mnemonic.RecallQuery{
		Query:  "Lisbon",
		Types:  []mnemonic.RecordType{mnemonic.RecordFact, mnemonic.RecordChunk},
		Budget: 500,
	}
	got, err := e.Recall(t.Context(), "tenant", query)
	if err != nil {
		t.Fatalf("Recall() = %v", err)
	}
	if !held(t, got, "Bob told me") {
		t.Fatalf("a recall that keeps sources = %q, want the chunk the fact came from",
			texts(got.Records))
	}

	query.OmitSources = true
	got, err = e.Recall(t.Context(), "tenant", query)
	if err != nil {
		t.Fatalf("Recall() = %v", err)
	}
	if held(t, got, "Bob told me") {
		t.Errorf("the recall = %q, want the chunk of the fact left out", texts(got.Records))
	}
	if !held(t, got, "Bob moved to Lisbon") {
		t.Errorf("the recall = %q, want the fact that matched", texts(got.Records))
	}
}

// A recall that lowers the floor of the search over meaning reaches records
// that the floor of the engine passes over, and says which floor it applied.
func TestARecallReadsBackTheSimilarityFloorItApplied(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	namedTurns(t, e, "conv-1", "I moved to Berlin.")

	got, err := e.Recall(t.Context(), "tenant", mnemonic.RecallQuery{
		Query:  "Berlin",
		Types:  []mnemonic.RecordType{mnemonic.RecordChunk},
		Budget: 500,
	})
	if err != nil {
		t.Fatalf("Recall() = %v", err)
	}
	if got.MinSimilarity != mnemonic.DefaultMinSimilarity {
		t.Errorf("the recall applied a floor of %v, want the default of %v",
			got.MinSimilarity, mnemonic.DefaultMinSimilarity)
	}

	got, err = e.Recall(t.Context(), "tenant", mnemonic.RecallQuery{
		Query:         "Berlin",
		Types:         []mnemonic.RecordType{mnemonic.RecordChunk},
		Budget:        500,
		MinSimilarity: optional.Of(-1.0),
	})
	if err != nil {
		t.Fatalf("Recall() = %v", err)
	}
	if got.MinSimilarity != -1 {
		t.Errorf("the recall applied a floor of %v, want the -1 it asked for", got.MinSimilarity)
	}

	// A floor of zero is a floor a caller asked for, and not the absence of
	// one: it leaves out what points away from the query.
	got, err = e.Recall(t.Context(), "tenant", mnemonic.RecallQuery{
		Query:         "Berlin",
		Types:         []mnemonic.RecordType{mnemonic.RecordChunk},
		Budget:        500,
		MinSimilarity: optional.Of(0.0),
	})
	if err != nil {
		t.Fatalf("Recall() = %v", err)
	}
	if got.MinSimilarity != 0 {
		t.Errorf("the recall applied a floor of %v, want the zero it asked for", got.MinSimilarity)
	}
}

// kindsOf counts the facts and the observations one recall returned.
func kindsOf(t *testing.T, e *mnemonic.Engine, q mnemonic.RecallQuery) (facts, observations int) {
	t.Helper()
	got, err := e.Recall(t.Context(), "tenant", q)
	if err != nil {
		t.Fatalf("Recall() = %v", err)
	}
	for _, record := range got.Records {
		switch record.Record.Ref.Type {
		case mnemonic.RecordFact:
			facts++
		case mnemonic.RecordObservation:
			observations++
		}
	}
	return facts, observations
}

// What the search over meaning found is recorded: the count of the records it
// returned, and the place it put each one.
//
// The turn holds none of the words of the query, so the search over words
// cannot reach it and only the search over meaning can.
func TestTheSearchOverMeaningRecordsWhatItFound(t *testing.T) {
	s := open(t)
	e := engineWith(t, s, namedEmbedder{"test", 3}, nil)
	ingested(t, s, e, "Mike does not like hot food.")

	got, err := e.Recall(t.Context(), "tenant", mnemonic.RecallQuery{
		Query:  "give me a meal plan for the week",
		Types:  []mnemonic.RecordType{mnemonic.RecordChunk},
		Budget: 500,
	})
	if err != nil {
		t.Fatalf("Recall() = %v", err)
	}
	if got.EmbedError != nil {
		t.Fatalf("the query has no vector: %v", got.EmbedError)
	}
	if got.MeaningFound == 0 {
		t.Errorf("the search over meaning found nothing, and it reached the one record there is")
	}
	if got.TextFound != 0 {
		t.Errorf("the search over words found %d records, want none: it shares no word with the query",
			got.TextFound)
	}
	if len(got.Records) != 1 {
		t.Fatalf("Recall() returned %d records, want the one that was ingested", len(got.Records))
	}
	record := got.Records[0]
	// Every vector this embedder writes is the same, so the record is at the
	// same direction as the query and reads a similarity of one.
	if record.Scores.Meaning < 0.99 {
		t.Errorf("the record reads a similarity of %v, want the one the vectors hold",
			record.Scores.Meaning)
	}
	if record.Ranks.Meaning == 0 {
		t.Errorf("the record reads no place in the search over meaning, and that search returned it")
	}
	if record.Ranks.Text != 0 || record.Scores.Text != 0 {
		t.Errorf("the record reads place %d and a score of %v in the search over words,"+
			" which returned nothing", record.Ranks.Text, record.Scores.Text)
	}
}

// The same for an observation, which the search over meaning reaches through a
// filter of its own: the class of the claim and the count of facts under it.
func TestTheSearchOverMeaningRecordsAnObservationItFound(t *testing.T) {
	embedder := namedEmbedder{"test", 3}
	s := withFacts(t, []factOut{
		{Text: "Mike sent back the curry", Class: "world", Entities: []string{"Mike"}},
		{Text: "Mike asked for the mild one", Class: "world", Entities: []string{"Mike"}},
	})
	consolidatedInto(t, s, createOne, mnemonic.WithEmbedder(embedder))
	e := engineWith(t, s, embedder, nil)
	waitFor(t, e, "the embedding work to leave the queue", func() bool {
		return count(t, s, `SELECT count(*) FROM jobs WHERE type = 'embed'`) == 0
	})
	if got := count(t, s, `SELECT count(*) FROM embeddings WHERE subject_type = 'observation'`); got == 0 {
		t.Fatalf("the observation holds no vector, so no search over meaning could reach it")
	}

	got, err := e.Recall(t.Context(), "tenant", mnemonic.RecallQuery{
		Query:  "give me a meal plan for the week",
		Types:  []mnemonic.RecordType{mnemonic.RecordObservation},
		Budget: 500,
	})
	if err != nil {
		t.Fatalf("Recall() = %v", err)
	}
	if got.EmbedError != nil {
		t.Fatalf("the query has no vector: %v", got.EmbedError)
	}
	if got.MeaningFound == 0 {
		t.Errorf("the search over meaning found no observation, and one holds a vector")
	}
	if len(got.Records) != 1 {
		t.Fatalf("Recall() returned %d records, want the observation", len(got.Records))
	}
	if got.Records[0].Ranks.Meaning == 0 {
		t.Errorf("the observation reads no place in the search over meaning, and that search returned it")
	}
}

// A recall reads back what each search measured about a record, beside where
// each search put it.
func TestARecallReadsBackWhatEachSearchMeasured(t *testing.T) {
	s := open(t)
	e := engineWith(t, s, namedEmbedder{"test", 3}, nil)
	ingested(t, s, e, "Bob moved to Lisbon in April.")

	got, err := e.Recall(t.Context(), "tenant", mnemonic.RecallQuery{
		Query:  "Lisbon",
		Types:  []mnemonic.RecordType{mnemonic.RecordChunk},
		Budget: 500,
	})
	if err != nil {
		t.Fatalf("Recall() = %v", err)
	}
	if len(got.Records) != 1 {
		t.Fatalf("Recall() returned %d records, want the one that was ingested", len(got.Records))
	}
	record := got.Records[0]
	// Both searches reached it: it holds the word and it holds a vector.
	if record.Ranks.Text == 0 || record.Ranks.Meaning == 0 {
		t.Fatalf("the record reads places %d and %d, want a place in each search",
			record.Ranks.Text, record.Ranks.Meaning)
	}
	if record.Scores.Text == 0 {
		t.Errorf("the record reads no score from the search over words, which returned it")
	}
	if record.Scores.Meaning < 0.99 {
		t.Errorf("the record reads a similarity of %v, want the one the vectors hold",
			record.Scores.Meaning)
	}
}
