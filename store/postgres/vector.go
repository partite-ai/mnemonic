package postgres

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// MaxIndexedDimensions is the widest vector that an index covers, which is what
// pgvector builds an HNSW index over.
//
// A format wider than this is searched by reading the vectors the filter
// allows. An embedder that returns more than this is rare, and a store that
// holds one still answers every search correctly.
const MaxIndexedDimensions = 2000

// DefaultVectorSearchDepth is how many candidates a search over an index walks
// before it returns, when the application names no other number.
//
// A search that asks for more records than this returns fewer of the nearest
// ones, so the number is read as the depth of the deepest recall an application
// makes. It costs time and no accuracy: a higher number reads more of the
// index.
const DefaultVectorSearchDepth = 100

// EnsureVectorIndex builds the index over the vectors of one width, and does
// nothing where that index is there already.
//
// A search by meaning reads every vector the filter allows until this is
// called. The index gives it the nearest vectors without reading the rest,
// which is what a partition of any size needs.
//
// The index is approximate: it returns the nearest vectors it finds and not
// always the nearest that exist. A search whose filter is narrow reads the
// records of that filter instead, because the database holds those together
// already, so the index serves the searches that would otherwise read the most.
//
// It builds without blocking the writes of the table, so an application calls
// it on a store that is running. Building over many vectors takes time, and the
// call returns when the index is ready.
//
// The table of the embeddings is divided, and divided again, and a build that
// takes no lock builds over one division at a time. The indexes are divided the
// same way: the index of a table that is divided holds nothing itself and
// stands for the indexes of the tables below it, and it is ready once each of
// those has been given to it.
//
// So this writes the index of each table that is divided, builds the index of
// each table that holds rows, and gives each index to the one above it.
func (s *Store) EnsureVectorIndex(ctx context.Context, dimensions int) error {
	if dimensions < 1 {
		return fmt.Errorf("build a vector index: a width of %d", dimensions)
	}
	if dimensions > MaxIndexedDimensions {
		return fmt.Errorf("build a vector index: a width of %d, and an index covers %d at most",
			dimensions, MaxIndexedDimensions)
	}
	name := vectorIndexName(dimensions)

	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("build a vector index: hold a connection: %w", err)
	}
	defer conn.Release()

	// An index that was built before is left as it is. One that a build gave up
	// on part way is unusable and is never finished, so it goes and is built
	// again.
	valid, found, err := vectorIndexState(ctx, conn, name)
	if err != nil {
		return err
	}
	if found && valid {
		return nil
	}
	if found {
		if _, err := conn.Exec(ctx, "DROP INDEX IF EXISTS "+name); err != nil {
			return fmt.Errorf("remove the vector index of width %d that was never built: %w",
				dimensions, err)
		}
	}
	divided, holding, err := embeddingTables(ctx, conn)
	if err != nil {
		return err
	}
	for _, held := range divided {
		if _, err := conn.Exec(ctx, "CREATE INDEX "+vectorIndexOf(name, held.table)+
			" ON ONLY "+held.table+" "+vectorIndexOver(dimensions)); err != nil {
			return fmt.Errorf("write the vector index of width %d over %s: %w",
				dimensions, held.table, err)
		}
	}
	for _, held := range holding {
		// The build takes no lock that stops a write, so a store that is
		// running keeps running. It cannot run inside a transaction or inside a
		// function, so each one runs on the connection itself.
		if _, err := conn.Exec(ctx, "CREATE INDEX CONCURRENTLY IF NOT EXISTS "+
			vectorIndexOf(name, held.table)+" ON "+held.table+" "+
			vectorIndexOver(dimensions)); err != nil {
			return fmt.Errorf("build the vector index of width %d over %s: %w",
				dimensions, held.table, err)
		}
	}
	// A table is given to the one above it after every table below it was
	// given to it, so the deepest are given first.
	for _, held := range append(holding, reversed(divided)...) {
		if held.parent == "" {
			continue
		}
		if _, err := conn.Exec(ctx, "ALTER INDEX "+vectorIndexOf(name, held.parent)+
			" ATTACH PARTITION "+vectorIndexOf(name, held.table)); err != nil {
			return fmt.Errorf("give the vector index of %s to the one of %s: %w",
				held.table, held.parent, err)
		}
	}

	// Every division has given its index to the one above, so that one is ready.
	valid, _, err = vectorIndexState(ctx, conn, name)
	if err != nil {
		return err
	}
	if !valid {
		return fmt.Errorf("the vector index of width %d is not ready over every division", dimensions)
	}
	return nil
}

// vectorIndexOver is the index that a search by meaning reads: the vectors of
// one width, by the cosine of the angle between two of them.
func vectorIndexOver(dimensions int) string {
	width := strconv.Itoa(dimensions)
	return "USING hnsw ((embedding::vector(" + width + ")) vector_cosine_ops)" +
		" WHERE dimensions = " + width
}

// vectorIndexOf names the index of one table under the name of the index of the
// whole set of them.
func vectorIndexOf(name, table string) string {
	if table == "embeddings" {
		return name
	}
	return name + "_" + strings.TrimPrefix(table, "embeddings_")
}

// A division is one table of the embeddings and the table it is a division of.
// The table of the whole set is a division of nothing.
type division struct {
	table  string
	parent string
}

// embeddingTables returns the tables that hold the embeddings, apart: the ones
// that are divided again, from the whole set down, and the ones that hold rows.
func embeddingTables(ctx context.Context, conn *pgxpool.Conn) (divided, holding []division, err error) {
	rows, err := conn.Query(ctx, `
		WITH RECURSIVE held AS (
		    SELECT 'embeddings'::regclass AS oid, NULL::regclass AS parent
		    UNION ALL
		    SELECT i.inhrelid::regclass, i.inhparent::regclass
		    FROM pg_inherits i JOIN held ON i.inhparent = held.oid
		)
		SELECT held.oid::text, coalesce(held.parent::text, ''), c.relkind = 'p'
		FROM held JOIN pg_class c ON c.oid = held.oid
		ORDER BY held.oid::text`)
	if err != nil {
		return nil, nil, fmt.Errorf("read the divisions of the embeddings: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var held division
		var parted bool
		if err := rows.Scan(&held.table, &held.parent, &parted); err != nil {
			return nil, nil, fmt.Errorf("read the divisions of the embeddings: %w", err)
		}
		if parted {
			divided = append(divided, held)
		} else {
			holding = append(holding, held)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("read the divisions of the embeddings: %w", err)
	}
	if len(holding) == 0 {
		return nil, nil, fmt.Errorf("the embeddings are divided into no table that holds rows")
	}
	return divided, holding, nil
}

// reversed returns the divisions in the order that gives each index to the one
// above it only after it has been given every index below.
func reversed(held []division) []division {
	out := make([]division, len(held))
	for i, d := range held {
		out[len(held)-1-i] = d
	}
	return out
}

// DropVectorIndex removes the index over the vectors of one width, and does
// nothing where there is none. A search of that width then reads every vector
// its filter allows.
func (s *Store) DropVectorIndex(ctx context.Context, dimensions int) error {
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("remove a vector index: hold a connection: %w", err)
	}
	defer conn.Release()
	// The index of the whole table goes, and the one of each division with it.
	if _, err := conn.Exec(ctx, "DROP INDEX IF EXISTS "+vectorIndexName(dimensions)); err != nil {
		return fmt.Errorf("remove the vector index of width %d: %w", dimensions, err)
	}
	return nil
}

// vectorIndexName is the index over the vectors of one width. The width is a
// number, so the name holds no text that came from anywhere else.
func vectorIndexName(dimensions int) string {
	return "embeddings_vector_" + strconv.Itoa(dimensions)
}

// vectorIndexState reports whether an index of this name is there, and whether
// it was built to the end. It reads the schema that the store writes in, which
// is the first one of the search path.
//
// It reads an index of a table that holds rows and an index of a table that is
// divided alike, because the index over the whole set of them is the second
// kind and is what a caller names.
func vectorIndexState(ctx context.Context, conn *pgxpool.Conn, name string) (valid, found bool, err error) {
	rows, err := conn.Query(ctx, `
		SELECT i.indisvalid AND i.indisready
		FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace
		JOIN pg_index i ON i.indexrelid = c.oid
		WHERE c.relname = $1 AND c.relkind IN ('i', 'I') AND n.nspname = current_schema()`, name)
	if err != nil {
		return false, false, fmt.Errorf("read the state of the vector index %s: %w", name, err)
	}
	defer rows.Close()
	for rows.Next() {
		if err := rows.Scan(&valid); err != nil {
			return false, false, fmt.Errorf("read the state of the vector index %s: %w", name, err)
		}
		found = true
	}
	if err := rows.Err(); err != nil {
		return false, false, fmt.Errorf("read the state of the vector index %s: %w", name, err)
	}
	return valid, found, nil
}

// vectorSession returns the settings of a session that a search over a vector
// index reads, and none where the extension is older than the one that has
// them.
//
// A search narrows by more than the vector: a scope tag, a class, a set of tags
// and a stretch of time. An index walk that read a fixed number of candidates
// and then dropped the ones the filter refuses would return fewer records than
// the recall asked for. An iterative scan walks further until it has them, so a
// search returns as many records as it would have returned without the index.
//
// The scan is relaxed, which lets it give a row back before it is sure that no
// nearer row follows. It reads more of the index for the same work that way, so
// it finds more of the nearest vectors, and the search puts what it gave back
// in the order of the distance itself.
//
// It reads the version on a connection of its own, before the pool is open,
// because every connection of that pool takes these settings as it opens.
func vectorSession(ctx context.Context, url string, depth int) ([]string, error) {
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		return nil, fmt.Errorf("read the version of pgvector: %w", err)
	}
	defer conn.Close(context.WithoutCancel(ctx))

	var version string
	if err := conn.QueryRow(ctx,
		`SELECT coalesce(max(extversion), '') FROM pg_extension WHERE extname = 'vector'`,
	).Scan(&version); err != nil {
		return nil, fmt.Errorf("read the version of pgvector: %w", err)
	}
	if !iterativeScan(version) {
		return nil, nil
	}
	return []string{
		"SET hnsw.iterative_scan = relaxed_order",
		fmt.Sprintf("SET hnsw.ef_search = %d", depth),
	}, nil
}

// iterativeScan reports whether a version of pgvector walks an index further
// when a filter refuses what it found. Version 0.8.0 is the first that does.
func iterativeScan(version string) bool {
	var major, minor int
	if _, err := fmt.Sscanf(version, "%d.%d", &major, &minor); err != nil {
		return false
	}
	return major > 0 || minor >= 8
}
