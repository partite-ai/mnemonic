package sqlite

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/partite-ai/mnemonic/store"
)

func open(t *testing.T, opts ...Option) *Store {
	t.Helper()
	s, err := Open(t.Context(), filepath.Join(t.TempDir(), "memory.db"), opts...)
	if err != nil {
		t.Fatalf("Open() = %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestOpenCreatesTheSchema(t *testing.T) {
	s := open(t)
	err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		got, err := tx.Scopes(ctx)
		if err != nil {
			return err
		}
		if len(got) != 0 {
			t.Errorf("Scopes() = %v, want none for a partition that does not exist", got)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("Read() = %v", err)
	}
}

func TestEnsurePartitionCreatesTheGlobalScope(t *testing.T) {
	s := open(t)
	ctx := t.Context()

	if err := s.Write(ctx, "tenant", func(ctx context.Context, tx store.WriteTx) error {
		return tx.EnsurePartition(ctx)
	}); err != nil {
		t.Fatalf("Write() = %v", err)
	}

	var got []store.Scope
	if err := s.Read(ctx, "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		got, err = tx.Scopes(ctx)
		return err
	}); err != nil {
		t.Fatalf("Read() = %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("Scopes() = %v, want the global scope alone", got)
	}
	if !got[0].IsGlobal() {
		t.Errorf("Scopes() = %v, want a global scope", got[0])
	}
}

func TestEnsurePartitionRunsTwiceWithOneResult(t *testing.T) {
	s := open(t)
	ctx := t.Context()
	for range 2 {
		if err := s.Write(ctx, "tenant", func(ctx context.Context, tx store.WriteTx) error {
			return tx.EnsurePartition(ctx)
		}); err != nil {
			t.Fatalf("Write() = %v", err)
		}
	}
	var got []store.Scope
	if err := s.Read(ctx, "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		got, err = tx.Scopes(ctx)
		return err
	}); err != nil {
		t.Fatalf("Read() = %v", err)
	}
	if len(got) != 1 {
		t.Errorf("Scopes() = %v, want one scope after two ensures", got)
	}
}

func TestPartitionsDoNotSeeEachOther(t *testing.T) {
	s := open(t)
	ctx := t.Context()
	if err := s.Write(ctx, "one", func(ctx context.Context, tx store.WriteTx) error {
		return tx.EnsurePartition(ctx)
	}); err != nil {
		t.Fatalf("Write() = %v", err)
	}
	var got []store.Scope
	if err := s.Read(ctx, "two", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		got, err = tx.Scopes(ctx)
		return err
	}); err != nil {
		t.Fatalf("Read() = %v", err)
	}
	if len(got) != 0 {
		t.Errorf("Scopes() = %v, want none", got)
	}
}

func TestAWriteThatFailsRollsBack(t *testing.T) {
	s := open(t)
	ctx := t.Context()
	want := context.Canceled
	if err := s.Write(ctx, "tenant", func(ctx context.Context, tx store.WriteTx) error {
		if err := tx.EnsurePartition(ctx); err != nil {
			return err
		}
		return want
	}); err != want {
		t.Fatalf("Write() = %v, want %v", err, want)
	}
	var got []store.Scope
	if err := s.Read(ctx, "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		got, err = tx.Scopes(ctx)
		return err
	}); err != nil {
		t.Fatalf("Read() = %v", err)
	}
	if len(got) != 0 {
		t.Errorf("Scopes() = %v, want none: the write rolled back", got)
	}
}
