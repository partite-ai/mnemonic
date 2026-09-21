package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"

	"github.com/partite-ai/mnemonic/store/postgres/models"
)

// shape builds what the chosen kind of word search needs and removes what the
// other kind needs.
//
// It runs with the migrations, on the same handle, because every statement here
// alters a column or an index of a table the migrations wrote. Only the owner
// of a table can do that, and a deployment that migrates as one role and runs
// as another does not give the second those rights, so a store that shaped its
// schema at open would be refused.
//
// Every statement skips what is already there, so a migration that finds the
// right shape writes nothing.
func shape(ctx context.Context, db *sql.DB, o *options) error {
	method := FTS
	if o.textSearchMethod == PgTextSearch {
		// A database with no pg_textsearch cannot be given one here, because a
		// server loads it at its start. The schema is shaped for the built-in
		// full-text search, and a store over it searches that way.
		installed, err := extensionInstalled(ctx, db, pgTextSearchExtension)
		if err != nil {
			return err
		}
		if installed {
			method = PgTextSearch
		}
	}
	if method == PgTextSearch {
		if err := shapeForPgTextSearch(ctx, db); err != nil {
			return err
		}
	} else if err := shapeForFTS(ctx, db); err != nil {
		return err
	}
	return shapeEntityProbe(ctx, db, o.entityFloor)
}

// shapeEntityProbe writes the function that probes for entity candidates.
//
// The match operator reads pg_trgm.similarity_threshold, a setting of the
// session, and the store does not change the settings of a connection it was
// given. A function can set its own: PostgreSQL applies the value as the
// function is entered and puts the caller's back as it returns, so the floor
// applies to this query alone.
//
// The floor is loose on purpose. Mnemonic scores every candidate itself, and a
// strict floor here would drop a candidate that would have won.
func shapeEntityProbe(ctx context.Context, db *sql.DB, floor float64) error {
	// The SET clause names a parameter of pg_trgm, and a server only knows that
	// parameter once it has loaded the extension, which it does the first time
	// a session calls one of its functions. Writing a function that sets a
	// parameter the server does not know takes a superuser, so use the
	// extension first, on the connection that writes the function.
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("take a connection to write the function that probes for entities: %w", err)
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, "SELECT similarity('', '')"); err != nil {
		return fmt.Errorf("load the trigram extension: %w", err)
	}

	_, err = conn.ExecContext(ctx, fmt.Sprintf(`
		CREATE OR REPLACE FUNCTION entity_candidates(pid bigint, probe text, want integer)
		RETURNS SETOF entities
		LANGUAGE sql STABLE
		SET pg_trgm.similarity_threshold = '%s'
		AS $fn$
			SELECT e.* FROM entities e
			WHERE e.partition_id = pid AND e.normalized_name %% probe
			ORDER BY similarity(e.normalized_name, probe) DESC, e.id
			LIMIT want
		$fn$`, strconv.FormatFloat(floor, 'g', -1, 64)))
	if err != nil {
		return fmt.Errorf("write the function that probes for entities: %w", err)
	}
	return nil
}

// shapeForFTS adds the lexeme column and its index, and drops the BM25 indexes.
//
// Adding the column computes lexemes for every existing record, which is slow
// when there are many. Only the first migration after the extension is turned
// off pays that cost.
func shapeForFTS(ctx context.Context, db *sql.DB) error {
	for _, name := range []string{string(bodyTextIndex), string(linksTextIndex)} {
		if _, err := db.ExecContext(ctx, "DROP INDEX IF EXISTS "+name); err != nil {
			return fmt.Errorf("remove the index %s: %w", name, err)
		}
	}
	if _, err := db.ExecContext(ctx, fmt.Sprintf(
		"ALTER TABLE memory_search ADD COLUMN IF NOT EXISTS %s tsvector NOT NULL"+
			" GENERATED ALWAYS AS (%s) STORED", lexemeColumn, lexemesOf),
	); err != nil {
		return fmt.Errorf("write the lexemes of a record: %w", err)
	}
	if _, err := db.ExecContext(ctx, fmt.Sprintf(
		"CREATE INDEX IF NOT EXISTS %s ON memory_search USING gin (%s)",
		lexemeIndex, lexemeColumn),
	); err != nil {
		return fmt.Errorf("build the index over the lexemes of a record: %w", err)
	}
	return nil
}

// shapeForPgTextSearch builds the BM25 indexes and drops the lexeme column and
// its index.
//
// With the BM25 indexes in place nothing reads the lexemes: that search ranks
// and matches with the indexes instead. The column and its index cost something
// on every write, so both go.
func shapeForPgTextSearch(ctx context.Context, db *sql.DB) error {
	config, err := textSearchConfigName(ctx, db)
	if err != nil {
		return err
	}
	for _, index := range []struct{ name, over string }{
		{string(bodyTextIndex), models.BodyIndexed(searchTable)},
		{string(linksTextIndex), models.LinksIndexed(searchTable)},
	} {
		if _, err := db.ExecContext(ctx, fmt.Sprintf(
			"CREATE INDEX IF NOT EXISTS %s ON memory_search USING bm25 ((%s))"+
				" WITH (text_config = %s)", index.name, index.over, config),
		); err != nil {
			return fmt.Errorf("build the index %s: %w", index.name, err)
		}
	}
	if _, err := db.ExecContext(ctx,
		"ALTER TABLE memory_search DROP COLUMN IF EXISTS "+string(lexemeColumn),
	); err != nil {
		return fmt.Errorf("remove the lexemes of a record: %w", err)
	}
	return nil
}

// textSearchConfigName is the text search configuration a BM25 index is built
// with, qualified by its schema and quoted for use in a statement.
//
// A BM25 index is built by a worker that has no search path, so the statement
// spells the configuration out in full instead of binding it as a parameter.
func textSearchConfigName(ctx context.Context, db *sql.DB) (string, error) {
	var name string
	err := db.QueryRowContext(ctx, `
		SELECT quote_literal(quote_ident(n.nspname) || '.' || quote_ident(c.cfgname))
		FROM pg_ts_config c
		JOIN pg_namespace n ON n.oid = c.cfgnamespace
		WHERE c.cfgname = $1
		ORDER BY pg_catalog.pg_ts_config_is_visible(c.oid) DESC
		LIMIT 1`, textConfig).Scan(&name)
	if err != nil {
		return "", fmt.Errorf("read the text search configuration %s: %w", textConfig, err)
	}
	return name, nil
}

// extensionInstalled reports whether the database has one extension.
func extensionInstalled(ctx context.Context, db *sql.DB, name string) (bool, error) {
	var held bool
	if err := db.QueryRowContext(ctx,
		"SELECT EXISTS (SELECT 1 FROM pg_extension WHERE extname = $1)", name,
	).Scan(&held); err != nil {
		return false, fmt.Errorf("read the extensions of the database: %w", err)
	}
	return held, nil
}
