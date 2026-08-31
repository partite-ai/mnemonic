package postgres

import (
	"context"
	"io/fs"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/pressly/goose/v3"
)

// The down of a migration is what a person runs to take a schema back, and
// nothing else in the tests reads it. This states that it matches the up: an
// object the up creates and the down does not drop is left behind here.
//
// The extensions are not the schema. They belong to the database, and the up
// creates each one only if it is absent. What an extension owns is left out
// here, because the down of a migration does not remove an extension.
func TestTheDownOfEveryMigrationLeavesNothing(t *testing.T) {
	s := open(t)
	schema := schemaOf(t, s)

	dir, err := fs.Sub(migrations, "migrations")
	if err != nil {
		t.Fatalf("read migrations: %v", err)
	}
	db, err := openDatabase(t, s)
	if err != nil {
		t.Fatalf("open the test database: %v", err)
	}
	defer db.Close()

	p, err := goose.NewProvider(goose.DialectPostgres, db, dir)
	if err != nil {
		t.Fatalf("NewProvider() = %v", err)
	}
	if _, err := p.DownTo(t.Context(), 0); err != nil {
		t.Fatalf("DownTo() = %v", err)
	}

	// The tables of goose are not the schema.
	var left []string
	admin := connect(t, s)
	defer admin.Close(context.WithoutCancel(t.Context()))
	rows, err := admin.Query(t.Context(), `
		WITH of_extension AS (
			SELECT d.classid, d.objid FROM pg_depend d WHERE d.deptype = 'e'
		)
		SELECT c.relname FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = $1 AND c.relkind IN ('r', 'v', 'm')
		  AND c.relname NOT LIKE 'goose_%'
		  AND ('pg_class'::regclass, c.oid) NOT IN (SELECT * FROM of_extension)
		UNION ALL
		SELECT p.proname FROM pg_proc p
		JOIN pg_namespace n ON n.oid = p.pronamespace
		WHERE n.nspname = $1
		  AND ('pg_proc'::regclass, p.oid) NOT IN (SELECT * FROM of_extension)
		UNION ALL
		SELECT t.cfgname FROM pg_ts_config t
		JOIN pg_namespace n ON n.oid = t.cfgnamespace
		WHERE n.nspname = $1
		  AND ('pg_ts_config'::regclass, t.oid) NOT IN (SELECT * FROM of_extension)`, schema)
	if err != nil {
		t.Fatalf("read the schema: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("read the schema: %v", err)
		}
		left = append(left, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read the schema: %v", err)
	}
	if len(left) > 0 {
		t.Errorf("the down left %v", left)
	}
}

// connect opens a connection to the database of a store, outside that store.
func connect(t *testing.T, s *Store) *pgx.Conn {
	t.Helper()
	conn, err := pgx.Connect(t.Context(), databaseNamed(testURL(t), databaseOf(t, s)))
	if err != nil {
		t.Fatalf("connect to the test database: %v", err)
	}
	return conn
}
