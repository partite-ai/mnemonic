package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
)

// MaxIndexedDimensions is the widest vector that an index covers, which is what
// pgvector builds an HNSW index over.
//
// A wider format is searched by reading the vectors the filter allows. Few
// embedders return more than this, and a store that has one still answers every
// search correctly.
const MaxIndexedDimensions = 2000

// ensureVectorIndex builds the vector index of one width on a connection the
// caller provides. The migrations call it.
//
// The embeddings table is partitioned, and partitioned again. A build that
// avoids locking has to work one partition at a time, and the indexes are
// partitioned the same way: the index on a partitioned table stores nothing
// itself and stands for the indexes below it, becoming ready once each of those
// is attached.
//
// So this creates the index on each partitioned table, builds the index on each
// table that holds rows, and attaches each index to the one above it.
func ensureVectorIndex(ctx context.Context, conn *sql.Conn, dimensions int) error {
	if dimensions < 1 {
		return fmt.Errorf("build a vector index: a width of %d", dimensions)
	}
	if dimensions > MaxIndexedDimensions {
		return fmt.Errorf("build a vector index: a width of %d, and an index covers %d at most",
			dimensions, MaxIndexedDimensions)
	}
	name := vectorIndexName(dimensions)

	// An index that is already built is left alone. One left half-built by an
	// abandoned build is unusable and cannot be resumed, so it is dropped and
	// built again.
	valid, found, err := vectorIndexState(ctx, conn, name)
	if err != nil {
		return err
	}
	if found && valid {
		return nil
	}
	if found {
		if _, err := conn.ExecContext(ctx, "DROP INDEX IF EXISTS "+name); err != nil {
			return fmt.Errorf("remove the vector index of width %d that was never built: %w",
				dimensions, err)
		}
	}
	divided, holding, err := embeddingTables(ctx, conn)
	if err != nil {
		return err
	}
	for _, held := range divided {
		if _, err := conn.ExecContext(ctx, "CREATE INDEX "+vectorIndexOf(name, held.table)+
			" ON ONLY "+held.table+" "+vectorIndexOver(dimensions)); err != nil {
			return fmt.Errorf("write the vector index of width %d over %s: %w",
				dimensions, held.table, err)
		}
	}
	for _, held := range holding {
		// The build takes no lock that stops a write, so a store that is
		// running keeps running. It cannot run inside a transaction or inside a
		// function, so each one runs on the connection itself.
		if _, err := conn.ExecContext(ctx, "CREATE INDEX CONCURRENTLY IF NOT EXISTS "+
			vectorIndexOf(name, held.table)+" ON "+held.table+" "+
			vectorIndexOver(dimensions)); err != nil {
			return fmt.Errorf("build the vector index of width %d over %s: %w",
				dimensions, held.table, err)
		}
	}
	// A table is attached to the one above only after everything below it has
	// been attached, so the deepest go first.
	for _, held := range append(holding, reversed(divided)...) {
		if held.parent == "" {
			continue
		}
		if _, err := conn.ExecContext(ctx, "ALTER INDEX "+vectorIndexOf(name, held.parent)+
			" ATTACH PARTITION "+vectorIndexOf(name, held.table)); err != nil {
			return fmt.Errorf("give the vector index of %s to the one of %s: %w",
				held.table, held.parent, err)
		}
	}

	// Every partition has attached its index, so the top one is now ready.
	valid, _, err = vectorIndexState(ctx, conn, name)
	if err != nil {
		return err
	}
	if !valid {
		return fmt.Errorf("the vector index of width %d is not ready over every division", dimensions)
	}
	return nil
}

// vectorIndexOver is the index a search by meaning uses: vectors of one width,
// compared by cosine distance.
func vectorIndexOver(dimensions int) string {
	width := strconv.Itoa(dimensions)
	return "USING hnsw ((embedding::vector(" + width + ")) vector_cosine_ops)" +
		" WHERE dimensions = " + width
}

// vectorIndexOf names the index of one partition after the index of the whole
// table.
func vectorIndexOf(name, table string) string {
	if table == "embeddings" {
		return name
	}
	return name + "_" + strings.TrimPrefix(table, "embeddings_")
}

// A division is one partition of the embeddings and its parent. The top table
// has no parent.
type division struct {
	table  string
	parent string
}

// embeddingTables returns the embedding tables in two groups: those partitioned
// further, from the top down, and those that hold rows.
func embeddingTables(ctx context.Context, conn *sql.Conn) (divided, holding []division, err error) {
	rows, err := conn.QueryContext(ctx, `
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

// reversed returns the partitions deepest first, so each index is attached only
// after everything below it.
func reversed(held []division) []division {
	out := make([]division, len(held))
	for i, d := range held {
		out[len(held)-1-i] = d
	}
	return out
}

// DropVectorIndex removes the vector index of one width, and does nothing if
// there is none. Searches of that width then read every vector the filter
// allows.
func (s *Store) DropVectorIndex(ctx context.Context, dimensions int) error {
	return s.write(ctx, func(ctx context.Context, c *conn) error {
		// Dropping the top index drops the partition indexes with it.
		if _, err := c.Exec(ctx, "DROP INDEX IF EXISTS "+vectorIndexName(dimensions)); err != nil {
			return fmt.Errorf("remove the vector index of width %d: %w", dimensions, err)
		}
		return nil
	})
}

// vectorIndexName is the index name for vectors of one width. The width is a
// number, so no caller-supplied text reaches the name.
func vectorIndexName(dimensions int) string {
	return "embeddings_vector_" + strconv.Itoa(dimensions)
}

// vectorIndexState reports whether an index of this name exists and whether it
// was built completely. It looks in the schema the store writes to, which is
// the first on the search path.
//
// It treats the index of a partitioned table the same as the index of a table
// with rows, because the one a caller names is the partitioned kind.
func vectorIndexState(ctx context.Context, conn *sql.Conn, name string) (valid, found bool, err error) {
	rows, err := conn.QueryContext(ctx, `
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

// vectorSession returns the session settings a vector index search needs, or
// none if the installed extension is too old to have them.
//
// migrateVectorIndexes builds the index over the vectors of each width an
// application named, on the handle the migrations ran on.
//
// Every width is built on one connection, because a build gives the index of
// each division to the one above it and those statements read what the ones
// before them wrote.
func migrateVectorIndexes(ctx context.Context, db *sql.DB, widths []int) error {
	if len(widths) == 0 {
		return nil
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("build a vector index: hold a connection: %w", err)
	}
	defer conn.Close()
	for _, width := range widths {
		if err := ensureVectorIndex(ctx, conn, width); err != nil {
			return err
		}
	}
	return nil
}
