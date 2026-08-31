package sqlite

import (
	"database/sql"
	"io/fs"
	"path/filepath"
	"testing"

	"github.com/pressly/goose/v3"
)

// The down of a migration is what a person runs to take a schema back, and
// nothing else in the tests reads it. This states that it matches the up: an
// object the up creates and the down does not drop is left behind here.
func TestTheDownOfEveryMigrationLeavesNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "memory.db")
	s, err := Open(t.Context(), path)
	if err != nil {
		t.Fatalf("Open() = %v", err)
	}
	s.Close()

	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("sql.Open() = %v", err)
	}
	defer db.Close()
	dir, err := fs.Sub(migrations, "migrations")
	if err != nil {
		t.Fatalf("read migrations: %v", err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, db, dir)
	if err != nil {
		t.Fatalf("NewProvider() = %v", err)
	}
	if _, err := p.DownTo(t.Context(), 0); err != nil {
		t.Fatalf("DownTo() = %v", err)
	}

	// The tables of SQLite itself and of goose are not the schema.
	var left sql.NullString
	if err := db.QueryRow(`SELECT group_concat(name) FROM sqlite_master
		WHERE name NOT LIKE 'sqlite_%' AND name NOT LIKE 'goose_%'`).Scan(&left); err != nil {
		t.Fatalf("read the schema: %v", err)
	}
	if left.Valid {
		t.Errorf("the down left %s", left.String)
	}
}
