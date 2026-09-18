package sqlite

import (
	"context"
	"errors"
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

func TestCreatePartitionWritesNoScope(t *testing.T) {
	s := open(t)
	ctx := t.Context()

	if err := s.Write(ctx, "tenant", func(ctx context.Context, tx store.WriteTx) error {
		return tx.CreatePartition(ctx)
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
	if len(got) != 0 {
		t.Errorf("Scopes() = %v, want none for a new partition", got)
	}
}

func TestCreatePartitionTwiceReportsTheSecond(t *testing.T) {
	s := open(t)
	ctx := t.Context()
	create := func() error {
		return s.Write(ctx, "tenant", func(ctx context.Context, tx store.WriteTx) error {
			return tx.CreatePartition(ctx)
		})
	}
	if err := create(); err != nil {
		t.Fatalf("CreatePartition() = %v", err)
	}
	if err := create(); !errors.Is(err, store.ErrPartitionExists) {
		t.Errorf("a second CreatePartition() = %v, want ErrPartitionExists", err)
	}
	var n int
	if err := s.ReadSystem(ctx, func(ctx context.Context, tx store.SystemReadTx) error {
		var err error
		n, err = tx.CountPartitions(ctx)
		return err
	}); err != nil {
		t.Fatalf("ReadSystem() = %v", err)
	}
	if n != 1 {
		t.Errorf("CountPartitions() = %d, want 1 after two creates", n)
	}
}

func TestPartitionsDoNotSeeEachOther(t *testing.T) {
	s := open(t)
	ctx := t.Context()
	if err := s.Write(ctx, "one", func(ctx context.Context, tx store.WriteTx) error {
		return tx.CreatePartition(ctx)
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
		if err := tx.CreatePartition(ctx); err != nil {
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
