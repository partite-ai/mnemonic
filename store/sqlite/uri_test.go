package sqlite_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/partite-ai/mnemonic/store"
	"github.com/partite-ai/mnemonic/store/sqlite"
)

// Open takes what sqlitex.NewPool takes, and passes it through as it is given:
// the path of a file, a URI that names one, a URI that names one with
// parameters after it, and a database that lives in memory under a shared
// cache.
//
// The schema the migrations wrote is the schema the pool reads, which a read of
// a table the migrations created proves.
func TestOpenTakesTheURIFormsOfThePool(t *testing.T) {
	dir := t.TempDir()
	for _, held := range []struct {
		name string
		uri  string
	}{
		{"the path of a file", filepath.Join(dir, "plain.db")},
		{"a uri naming a file", "file:" + filepath.Join(dir, "uri.db")},
		{"a uri with parameters", "file:" + filepath.Join(dir, "params.db") + "?_txlock=immediate"},
		{"a database in memory", "file::memory:?cache=shared"},
		{"a named database in memory", "file:named?mode=memory&cache=shared"},
	} {
		t.Run(held.name, func(t *testing.T) {
			s, err := sqlite.Open(t.Context(), held.uri)
			if err != nil {
				t.Fatalf("Open(%q) = %v", held.uri, err)
			}
			defer s.Close()

			if err := s.ReadSystem(t.Context(), func(ctx context.Context, tx store.SystemReadTx) error {
				_, err := tx.CountFailedJobs(ctx, store.FailedJobSearch{})
				return err
			}); err != nil {
				t.Errorf("the pool reads the schema the migrations wrote: %v", err)
			}
		})
	}
}

// A database in memory that has no shared cache is refused, because each
// connection of the pool would open a database of its own. The pool says so.
func TestAPrivateDatabaseInMemoryIsRefused(t *testing.T) {
	s, err := sqlite.Open(t.Context(), ":memory:")
	if err == nil {
		s.Close()
		t.Fatal("Open(\":memory:\") opened a store, want the pool to refuse it")
	}
	if !strings.Contains(err.Error(), "multiple connections") {
		t.Errorf("Open(\":memory:\") = %v, want the pool to say why", err)
	}
}
