package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/partite-ai/modelg"

	"github.com/partite-ai/mnemonic/store"
	"github.com/partite-ai/mnemonic/store/postgres/models"
)

// vectorDDL holds one connection of the store's database, which is what an
// index build runs on.
func vectorDDL(t *testing.T, s *Store) (*sql.Conn, func()) {
	t.Helper()
	db, err := openDatabase(t, s)
	if err != nil {
		t.Fatalf("open the database of the store: %v", err)
	}
	conn, err := db.Conn(t.Context())
	if err != nil {
		db.Close()
		t.Fatalf("hold a connection: %v", err)
	}
	return conn, func() {
		conn.Close()
		db.Close()
	}
}

// buildVectorIndex builds the index over the vectors of one width, the way the
// migrations build it.
func buildVectorIndex(t *testing.T, s *Store, dimensions int) error {
	t.Helper()
	conn, release := vectorDDL(t, s)
	defer release()
	return ensureVectorIndex(t.Context(), conn, dimensions)
}

// indexedVectors reports whether the index over the vectors of one width is
// there and was built to the end.
func indexedVectors(t *testing.T, s *Store, dimensions int) bool {
	t.Helper()
	conn, release := vectorDDL(t, s)
	defer release()
	valid, found, err := vectorIndexState(t.Context(), conn, vectorIndexName(dimensions))
	if err != nil {
		t.Fatalf("read the state of the index: %v", err)
	}
	return found && valid
}

// spreadVectors writes n facts, each with a vector of its own, so that a search
// has enough of them to be worth reading an index for.
func spreadVectors(t *testing.T, s *Store, n int) {
	t.Helper()
	chunk, pass := factPartition(t, s)
	held := rand.New(rand.NewPCG(1, 2))
	in := make([]store.FactInput, 0, n)
	for i := range n {
		in = append(in, fact(fmt.Sprintf("a fact numbered %d", i), []float32{
			held.Float32(), held.Float32(), held.Float32(),
		}))
	}
	factsWith(t, s, chunk, pass.Scope, in...)
	analyzeEmbeddings(t, s)
}

// bulkVectors writes n vectors straight into the table, which is what a
// partition of any size holds. The plan of a search is what these tests read,
// and the planner reads an index only where a table holds enough rows for one
// to be worth reading, so they need more vectors than a write of each fact
// would produce in the time a test has.
func bulkVectors(t *testing.T, s *Store, n int) {
	t.Helper()
	if _, err := s.db.Exec(t.Context(),
		`INSERT INTO partitions (key) VALUES ('tenant') ON CONFLICT (key) DO NOTHING`); err != nil {
		t.Fatalf("write the partition: %v", err)
	}
	if _, err := s.db.Exec(t.Context(), `
		INSERT INTO embeddings (partition_id, subject_type, model, dimensions,
		                        scope_key, scope_value, class, subject_id,
		                        active, facts, tags, embedding)
		SELECT p.id, 'fact', $1, $2, '$$scope', 'all', 'world', g, true, 0, '[]'::jsonb,
		       ('[' || random() || ',' || random() || ',' || random() || ']')::vector
		FROM partitions p, generate_series(1, $3) AS g
		WHERE p.key = 'tenant'`,
		searchFormat.Model, searchFormat.Dimensions, n); err != nil {
		t.Fatalf("write the vectors: %v", err)
	}
	analyzeEmbeddings(t, s)
}

// analyzeEmbeddings writes the statistics that the planner reads to decide
// whether an index is worth reading.
func analyzeEmbeddings(t *testing.T, s *Store) {
	t.Helper()
	if _, err := s.db.Exec(t.Context(), "ANALYZE embeddings"); err != nil {
		t.Fatalf("ANALYZE embeddings = %v", err)
	}
}

// testPartition returns the identity of the partition the tests write in.
func testPartition(t *testing.T, s *Store) int64 {
	t.Helper()
	var out int64
	if err := rowOf(t.Context(), s.db,
		`SELECT id FROM partitions WHERE key = 'tenant'`, &out); err != nil {
		t.Fatalf("read the partition: %v", err)
	}
	return out
}

// planOf returns the plan of a search by meaning of one width, which says
// whether the search read the index over those vectors and how many divisions
// of the table it read.
//
// It narrows the way a search by meaning narrows: one partition, one kind of
// record and one format. Those are what the table is divided by, so a search
// reads one division of it.
func planOf(t *testing.T, s *Store, dimensions int) string {
	t.Helper()
	query := fmt.Sprintf(`EXPLAIN (COSTS OFF)
		SELECT e.subject_id, e.embedding::vector(%[1]d) <=> $1::vector(%[1]d) AS distance
		FROM embeddings e
		WHERE e.partition_id = %[3]d AND e.subject_type = 'fact' AND e.model = '%[2]s'
		  AND e.dimensions = %[1]d AND e.active
		ORDER BY distance LIMIT 10`, dimensions, searchFormat.Model, testPartition(t, s))
	vector := make([]float32, dimensions)
	for i := range vector {
		vector[i] = 0.5
	}
	var out strings.Builder
	err := s.read(t.Context(), func(ctx context.Context, c *conn) error {
		for row, err := range c.Query(ctx, query, models.FormatVector(vector)) {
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

func TestAVectorIndexIsBuiltAndFoundAgain(t *testing.T) {
	s := open(t)
	if indexedVectors(t, s, 3) {
		t.Fatal("the index is there before it was built")
	}
	if err := buildVectorIndex(t, s, 3); err != nil {
		t.Fatalf("buildVectorIndex() = %v", err)
	}
	if !indexedVectors(t, s, 3) {
		t.Error("the index was not built")
	}
	// A second call finds it built and does nothing.
	if err := buildVectorIndex(t, s, 3); err != nil {
		t.Fatalf("buildVectorIndex() again = %v", err)
	}
	if !indexedVectors(t, s, 3) {
		t.Error("the second call removed the index")
	}
	if err := s.DropVectorIndex(t.Context(), 3); err != nil {
		t.Fatalf("DropVectorIndex() = %v", err)
	}
	if indexedVectors(t, s, 3) {
		t.Error("the index stands after it was removed")
	}
}

func TestAStoreBuildsTheVectorIndexItWasOpenedWith(t *testing.T) {
	s := open(t, WithVectorIndex(searchFormat.Dimensions))
	if !indexedVectors(t, s, searchFormat.Dimensions) {
		t.Error("the store did not build the index it was opened with")
	}
}

// A width that no index covers is refused, and the store still searches those
// vectors by reading the ones a filter allows.
func TestAVectorTooWideForAnIndexIsRefused(t *testing.T) {
	s := open(t)
	err := buildVectorIndex(t, s, MaxIndexedDimensions+1)
	if err == nil {
		t.Fatal("buildVectorIndex() took a width no index covers")
	}
	if !strings.Contains(err.Error(), "at most") {
		t.Errorf("buildVectorIndex() = %v, want the width an index covers", err)
	}
	if err := buildVectorIndex(t, s, 0); err == nil {
		t.Error("buildVectorIndex() took a width of zero")
	}
}

// The search reads the index once it is there. A search of a width with no
// index reads the vectors its filter allows, which is what every search did
// before an index was built.
func TestASearchByMeaningReadsTheVectorIndex(t *testing.T) {
	s := open(t)
	bulkVectors(t, s, 20000)
	if got := planOf(t, s, searchFormat.Dimensions); strings.Contains(got, vectorIndexName(3)) {
		t.Errorf("a search read an index that is not there:\n%s", got)
	}
	if err := buildVectorIndex(t, s, searchFormat.Dimensions); err != nil {
		t.Fatalf("buildVectorIndex() = %v", err)
	}
	analyzeEmbeddings(t, s)
	got := planOf(t, s, searchFormat.Dimensions)
	if !strings.Contains(got, vectorIndexName(3)) {
		t.Errorf("a search did not read the index:\n%s", got)
	}
	// The partition, the kind of record and the format are what the table is
	// divided by, and a search names all three, so it reads one division.
	if n := strings.Count(got, "Index Scan using"); n != 1 {
		t.Errorf("a search read %d divisions of the table, want one:\n%s", n, got)
	}
}

// The index returns the nearest vectors that a filter allows, as the search
// without one does. It is approximate over many vectors, and over these it
// returns the same records.
func TestTheVectorIndexReturnsWhatTheSearchWithoutOneReturns(t *testing.T) {
	s := open(t)
	spreadVectors(t, s, 400)

	nearest := func() []store.RecordRef {
		t.Helper()
		return search(t, s, func(ctx context.Context, tx store.ReadTx) ([]store.RecordRef, error) {
			return nearestRefs(ctx, tx, store.RecallFilter{
				Types: []store.RecordType{store.RecordFact},
			}, store.Embedding{Format: searchFormat, Vector: near}, 10)
		})
	}

	without := nearest()
	if len(without) != 10 {
		t.Fatalf("a search without an index returned %d records, want 10", len(without))
	}
	if err := buildVectorIndex(t, s, searchFormat.Dimensions); err != nil {
		t.Fatalf("buildVectorIndex() = %v", err)
	}
	analyzeEmbeddings(t, s)

	with := nearest()
	if len(with) != len(without) {
		t.Fatalf("a search over the index returned %d records, want the %d of the search without one",
			len(with), len(without))
	}
	for i := range without {
		if with[i] != without[i] {
			t.Errorf("record %d is %+v over the index and %+v without it", i, with[i], without[i])
		}
	}
}

// A search narrowed to a few records reads those records rather than the index:
// the database holds the records of one scope tag together, and walking a graph
// of every vector to drop all but a few would cost more.
func TestASearchNarrowedToFewRecordsDoesNotReadTheIndex(t *testing.T) {
	s := open(t)
	bulkVectors(t, s, 20000)
	if err := buildVectorIndex(t, s, searchFormat.Dimensions); err != nil {
		t.Fatalf("buildVectorIndex() = %v", err)
	}
	analyzeEmbeddings(t, s)

	query := fmt.Sprintf(`EXPLAIN (COSTS OFF)
		SELECT e.subject_id, e.embedding::vector(%[1]d) <=> $1::vector(%[1]d) AS distance
		FROM embeddings e
		WHERE e.subject_type = 'fact' AND e.model = '%[2]s' AND e.dimensions = %[1]d
		  AND e.active AND e.scope_value = 'no such scope'
		ORDER BY distance LIMIT 10`, searchFormat.Dimensions, searchFormat.Model)
	var out strings.Builder
	if err := s.read(t.Context(), func(ctx context.Context, c *conn) error {
		for row, err := range c.Query(ctx, query, models.FormatVector(near)) {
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
	}); err != nil {
		t.Fatalf("read the plan of a search: %v", err)
	}
	if strings.Contains(out.String(), vectorIndexName(searchFormat.Dimensions)) {
		t.Errorf("a search of a few records read the index over every vector:\n%s", out.String())
	}
}

// rowOf reads the one row a query returns.
func rowOf(ctx context.Context, db modelg.DB, query string, dest ...any) error {
	for row, err := range db.Query(ctx, query) {
		if err != nil {
			return err
		}
		return row.Scan(dest...)
	}
	return sql.ErrNoRows
}
