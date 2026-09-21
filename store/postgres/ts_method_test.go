package postgres

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/partite-ai/mnemonic/page"
	"github.com/partite-ai/mnemonic/store"
	"github.com/partite-ai/mnemonic/store/postgres/models"
)

// pgTextSearchStore returns a store that searches with BM25, and skips where the
// database it runs against has no pg_textsearch.
func pgTextSearchStore(t *testing.T, opts ...Option) *Store {
	t.Helper()
	s := open(t, append([]Option{WithPgTextSearch()}, opts...)...)
	if s.TextSearchMethod() != PgTextSearch {
		t.Skipf("the test database holds no pg_textsearch; start it with"+
			" shared_preload_libraries = 'pg_textsearch' to run this, or set %s", TestPgTextSearch)
	}
	return s
}

// bulkMemoryRows writes n chunks, which the trigger on that table writes one
// search row for each of. The plan of a search is what the tests below read,
// and the planner reads an index only where a table holds enough rows for one
// to be worth reading.
func bulkMemoryRows(t *testing.T, s *Store, n int) {
	t.Helper()
	document, _ := indexedChunk(t, s, "the first chunk of the document",
		time.Date(2015, 3, 1, 0, 0, 0, 0, time.UTC), nil)
	_ = document
	if _, err := s.db.Exec(t.Context(), `
		INSERT INTO chunks (document_id, idx, text, indexed, partition_id, conversation, tokens)
		SELECT d.id, g, 'record ' || g || ' bob moved to lisbon and rents a flat near the river',
		       true, d.partition_id, d.conversation, 12
		FROM documents d, generate_series(1, $1) AS g
		WHERE d.id = (SELECT max(id) FROM documents)`, n); err != nil {
		t.Fatalf("write the rows of the index: %v", err)
	}
	analyze(t, s)
}

// planOfExtension returns the plan of a search by words over the BM25 indexes.
func planOfExtension(t *testing.T, s *Store, words, links string) string {
	t.Helper()
	query := `EXPLAIN (COSTS OFF)
		WITH w AS MATERIALIZED (
		    SELECT s.id FROM memory_search s WHERE s.partition = $1
		    ORDER BY s.body <@> to_bm25query($2, '` + bodyTextIndex + `')
		    LIMIT 10
		), l AS MATERIALIZED (
		    SELECT s.id FROM memory_search s WHERE s.partition = $1
		    ORDER BY (s.links || ' ` + textIndexMarker + `') <@> to_bm25query($3, '` + linksTextIndex + `')
		    LIMIT 10
		)
		SELECT coalesce(w.id, l.id) FROM w FULL OUTER JOIN l ON l.id = w.id`
	var out strings.Builder
	err := s.read(t.Context(), func(ctx context.Context, c *conn) error {
		for row, err := range c.Query(ctx, string(query), testPartition(t, s), words, links) {
			if err != nil {
				return err
			}
			var line string
			if err := row.Scan(&line); err != nil {
				return err
			}
			out.WriteString(line)
			out.WriteString("\n")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("read the plan of a search: %v", err)
	}
	return out.String()
}

// migrateForFTS shapes the schema of a store for the built-in full-text search
// and reads the new shape back into the store.
//
// The column and the indexes that each way of searching words reads are written
// with the migrations, so a test that changes which one is there runs the
// migrations again with the other asked for.
func migrateForFTS(t *testing.T, s *Store) {
	t.Helper()
	db, err := openDatabase(t, s)
	if err != nil {
		t.Fatalf("open the database of the store: %v", err)
	}
	defer db.Close()
	if err := MigrateDB(t.Context(), db); err != nil {
		t.Fatalf("MigrateDB() = %v", err)
	}
	method, err := s.readTextShape(t.Context())
	if err != nil {
		t.Fatalf("readTextShape() = %v", err)
	}
	s.textSearchMethod = method
}

func TestAStoreOpenedForPgTextSearchBuildsBothIndexes(t *testing.T) {
	s := pgTextSearchStore(t)
	var built bool
	if err := s.read(t.Context(), func(ctx context.Context, c *conn) error {
		var err error
		built, err = c.q.memorySearch.SelectTextIndexesBuilt(ctx,
			models.Names{string(bodyTextIndex), string(linksTextIndex)})
		return err
	}); err != nil {
		t.Fatalf("read the indexes: %v", err)
	}
	if !built {
		t.Error("the store did not build the indexes it was opened for")
	}
	migrateForFTS(t, s)
	if err := s.read(t.Context(), func(ctx context.Context, c *conn) error {
		var err error
		built, err = c.q.memorySearch.SelectTextIndexesBuilt(ctx,
			models.Names{string(bodyTextIndex), string(linksTextIndex)})
		return err
	}); err != nil {
		t.Fatalf("read the indexes: %v", err)
	}
	if built {
		t.Error("the indexes stand after they were removed")
	}
}

// A store that searches with pg_textsearch removes the lexemes of a record and
// the index over them: nothing reads them there, and both cost every write.
// Turning the extension off writes them again from the columns they are
// computed from, and a search by words then reads them.
func TestPgTextSearchRemovesTheIndexOverTheLexemes(t *testing.T) {
	s := pgTextSearchStore(t)
	ids, _ := factFixture(t, s)
	analyze(t, s)

	held := func(what string) bool {
		t.Helper()
		var found bool
		if err := s.read(t.Context(), func(ctx context.Context, c *conn) error {
			for row, err := range c.Query(ctx, what) {
				if err != nil {
					return err
				}
				return row.Scan(&found)
			}
			return nil
		}); err != nil {
			t.Fatalf("read the schema: %v", err)
		}
		return found
	}
	column := `SELECT count(*) > 0 FROM information_schema.columns
	           WHERE table_name = 'memory_search' AND column_name = 'search'`
	index := `SELECT count(*) > 0 FROM pg_indexes
	          WHERE tablename = 'memory_search' AND indexname = 'memory_search_terms'`

	if held(column) {
		t.Error("the lexemes of a record stand in a store that searches with pg_textsearch")
	}
	if held(index) {
		t.Error("the index over the lexemes stands with the column gone")
	}

	migrateForFTS(t, s)
	if !held(column) {
		t.Error("turning the extension off did not write the lexemes again")
	}
	if !held(index) {
		t.Error("turning the extension off did not build the index over the lexemes")
	}

	// The lexemes are written again from the same expression the migration
	// states, so a search by words finds what it found before.
	got := search(t, s, func(ctx context.Context, tx store.ReadTx) ([]store.RecordRef, error) {
		return tx.SearchText(ctx, store.RecallFilter{
			Types: []store.RecordType{store.RecordFact},
		}, "Kubernetes", nil, 10)
	})
	if len(got) != 1 || got[0].ID != int64(ids["upgraded"]) {
		t.Errorf("a search after the lexemes were written again returned %v, want the fact %d",
			got, ids["upgraded"])
	}
}

// A list narrowed by text returns the same records whichever way the store
// searches words, because a list asks what a record says and not how it ranks.
func TestAListFindsTheSameFactsUnderPgTextSearch(t *testing.T) {
	s := pgTextSearchStore(t)
	factFixture(t, s)
	analyze(t, s)

	asked := store.FactSearch{Parameters: page.Parameters[store.FactSort]{Search: "Kubernetes"}}
	var found []store.Fact
	var counted int
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		held, err := tx.ListFacts(ctx, asked)
		if err != nil {
			return err
		}
		found = held.Records
		counted, err = tx.CountFacts(ctx, asked)
		return err
	}); err != nil {
		t.Fatalf("ListFacts() = %v", err)
	}
	if len(found) != 1 || counted != 1 {
		t.Fatalf("ListFacts() returned %d facts and CountFacts() counted %d, want one of each",
			len(found), counted)
	}
	if !strings.Contains(found[0].Text, "Kubernetes") {
		t.Errorf("ListFacts() = %q, want the fact that holds the word", found[0].Text)
	}
}

// A store that ranks with BM25 keeps every term of a query. The configuration
// of the index drops the words that separate no record, and BM25 weighs what is
// left by how rare it is, so nothing is left for a filter over terms to do.
func TestPgTextSearchKeepsEveryTermOfAQuery(t *testing.T) {
	s := pgTextSearchStore(t, WithCommonTerms(0.4), WithQueryTerms(1), withCommonFloor(0))
	for i := range 30 {
		indexedChunk(t, s, fmt.Sprintf("every record holds this and record %d", i),
			time.Date(2015, 3, 1, 0, 0, 0, 0, time.UTC), nil)
	}
	analyze(t, s)

	var kept []string
	if err := s.read(t.Context(), func(ctx context.Context, c *conn) error {
		var err error
		kept, err = c.selective(ctx, "every record holds")
		return err
	}); err != nil {
		t.Fatalf("selective() = %v", err)
	}
	// The store was opened with a cap of one term and a share that every word
	// here passes, and neither is read.
	if !slices.Equal(kept, []string{"every", "record", "holds"}) {
		t.Errorf("selective() = %v, want every term of the query", kept)
	}
}

// The index has no stopword, so a search for one matches nothing and a search
// that holds one beside a real word matches on the real word alone.
func TestTheIndexHoldsNoStopword(t *testing.T) {
	s := pgTextSearchStore(t)
	indexedChunk(t, s, "Bob has moved to the city of Lisbon",
		time.Date(2015, 3, 1, 0, 0, 0, 0, time.UTC), nil)
	analyze(t, s)

	words := func(query string) []string {
		t.Helper()
		var out []string
		if err := s.read(t.Context(), func(ctx context.Context, c *conn) error {
			var err error
			out, err = c.queryWords(ctx, query)
			return err
		}); err != nil {
			t.Fatalf("queryWords() = %v", err)
		}
		return out
	}
	if got := words("the of and is a to"); len(got) != 0 {
		t.Errorf("queryWords() of stopwords = %v, want none", got)
	}
	if got := words("to the city"); !slices.Equal(got, []string{"city"}) {
		t.Errorf("queryWords() = %v, want the word that is not a stopword", got)
	}
}

// The search reads both indexes. This is what states that the expression each
// index is built on is the expression the statements name: an index built on
// one and read by the other is never used, and the search still returns records,
// so nothing else here would fail.
func TestASearchUnderPgTextSearchReadsBothIndexes(t *testing.T) {
	s := pgTextSearchStore(t)
	bulkMemoryRows(t, s, 20000)

	got := planOfExtension(t, s, "lisbon", "e1 e2")
	for _, want := range []models.SQLName{bodyTextIndex, linksTextIndex} {
		if !strings.Contains(got, string(want)) {
			t.Errorf("a search did not read %s:\n%s", want, got)
		}
	}
	if n := strings.Count(got, "Index Scan using"); n < 2 {
		t.Errorf("a search read %d indexes, want both:\n%s", n, got)
	}
}

// A search under the extension finds a record by the words it contains, as the
// built-in full-text search does.
func TestASearchUnderPgTextSearchFindsARecordByItsWords(t *testing.T) {
	s := pgTextSearchStore(t)
	ids, _ := factFixture(t, s)
	analyze(t, s)

	got := search(t, s, func(ctx context.Context, tx store.ReadTx) ([]store.RecordRef, error) {
		return tx.SearchText(ctx, store.RecallFilter{
			Types: []store.RecordType{store.RecordFact},
		}, "Kubernetes", nil, 10)
	})
	if len(got) != 1 {
		t.Fatalf("SearchText() returned %d records, want the one that holds the word", len(got))
	}
	if got[0].ID != int64(ids["upgraded"]) {
		t.Errorf("SearchText() = %v, want the fact %d", got[0], ids["upgraded"])
	}
}

// A record that has no word of the query is still returned where it links to
// an entity the search asks about. That is what the entity half of a search is
// for, and the weight is what keeps such a record below one that holds a word.
func TestASearchUnderPgTextSearchReturnsARecordThatOnlyLinksToAnEntity(t *testing.T) {
	s := pgTextSearchStore(t)
	ids, ents := factFixture(t, s)
	analyze(t, s)

	// The word is in one fact and the entity is in the other two, so a search
	// for both returns all three.
	got := search(t, s, func(ctx context.Context, tx store.ReadTx) ([]store.RecordRef, error) {
		return tx.SearchText(ctx, store.RecallFilter{
			Types: []store.RecordType{store.RecordFact},
		}, "Kubernetes", []store.EntityID{ents["Bob"]}, 10)
	})
	if len(got) != 3 {
		t.Fatalf("SearchText() returned %d records, want the one that holds the word"+
			" and the two that link to the entity", len(got))
	}
	if got[0].ID != int64(ids["upgraded"]) {
		t.Errorf("SearchText() put %v first, want the fact that holds the word of the query", got[0])
	}
}

// A store asked for BM25 against a database that has no pg_textsearch opens
// and searches with PostgreSQL's built-in full-text search.
func TestAStoreWithoutTheExtensionFallsBack(t *testing.T) {
	s := open(t, WithPgTextSearch())
	if s.TextSearchMethod() == PgTextSearch {
		t.Skip("the test database holds pg_textsearch, so there is no fallback to read")
	}
	indexedChunk(t, s, "Bob moved to Lisbon and rents a flat",
		time.Date(2015, 3, 1, 0, 0, 0, 0, time.UTC), nil)
	analyze(t, s)
	got := search(t, s, func(ctx context.Context, tx store.ReadTx) ([]store.RecordRef, error) {
		return tx.SearchText(ctx, store.RecallFilter{
			Types: []store.RecordType{store.RecordChunk},
		}, "Lisbon", nil, 10)
	})
	if len(got) != 1 {
		t.Errorf("SearchText() returned %d records, want the one that holds the word", len(got))
	}
}
