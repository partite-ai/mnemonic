package sqlite

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/partite-ai/mnemonic/page"
	"github.com/partite-ai/mnemonic/store"
)

func open(t *testing.T, opts ...Option) *Store {
	t.Helper()
	forgetScopes()
	return openAt(t, filepath.Join(t.TempDir(), "memory.db"), opts...)
}

// openAt opens a store over one file, so a test that wants two stores over one
// database opens the second with the path of the first.
func openAt(t *testing.T, path string, opts ...Option) *Store {
	t.Helper()
	s, err := Open(t.Context(), path, opts...)
	if err != nil {
		t.Fatalf("Open() = %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestOpenCreatesTheSchema(t *testing.T) {
	s := open(t)
	err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		_, err := tx.ListDocuments(ctx, store.DocumentSearch{})
		return err
	})
	if err != nil {
		t.Fatalf("Read() = %v", err)
	}
}

func TestPartitionsDoNotSeeEachOther(t *testing.T) {
	s := open(t)
	ctx := t.Context()
	if err := s.Write(ctx, "one", func(ctx context.Context, tx store.WriteTx) error {
		_, err := tx.PutDocument(ctx, store.DocumentInput{ExternalID: "one"})
		return err
	}); err != nil {
		t.Fatalf("Write() = %v", err)
	}
	var got page.Set[store.Document]
	if err := s.Read(ctx, "two", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		got, err = tx.ListDocuments(ctx, store.DocumentSearch{})
		return err
	}); err != nil {
		t.Fatalf("Read() = %v", err)
	}
	if len(got.Records) != 0 {
		t.Errorf("ListDocuments() = %v, want none", got.Records)
	}
}

func TestAWriteThatFailsRollsBack(t *testing.T) {
	s := open(t)
	ctx := t.Context()
	want := context.Canceled
	if err := s.Write(ctx, "tenant", func(ctx context.Context, tx store.WriteTx) error {
		if _, err := tx.PutDocument(ctx, store.DocumentInput{ExternalID: "one"}); err != nil {
			return err
		}
		return want
	}); err != want {
		t.Fatalf("Write() = %v, want %v", err, want)
	}
	// The partition the write named went back with it, and so did the document.
	if n := count(t, s, `SELECT count(*) FROM partitions`); n != 0 {
		t.Errorf("%d partitions, want none: the write rolled back", n)
	}
}
