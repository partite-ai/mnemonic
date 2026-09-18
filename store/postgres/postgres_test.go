package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/partite-ai/mnemonic/store"
)

// TestURL names the database the tests run against. A run with none set skips
// every test here, because a store of this kind needs a real PostgreSQL.
const TestURL = "MNEMONIC_POSTGRES_TEST_URL"

// TestPgTextSearch asks that every store the tests open searches words with BM25, so
// one run covers the built-in full-text search and another covers the
// one pg_textsearch holds. It needs a database started with pg_textsearch
// preloaded; a run against one without it opens stores that fall back, and the
// tests that state BM25 skip.
const TestPgTextSearch = "MNEMONIC_POSTGRES_TEST_PG_TEXTSEARCH"

// askedMethod is the way of searching that this run asks every store it opens
// to use.
func askedMethod() TextSearchMethod {
	if os.Getenv(TestPgTextSearch) != "" {
		return PgTextSearch
	}
	return FTS
}

// databases numbers the database of each store a test opens, so two tests of
// one run share no table, and opened holds the database of each open store.
var (
	databases atomic.Int64
	opened    sync.Map
)

// template is the database that every test is given a copy of. It holds the
// extensions and the tables that the migrations create.
//
// PostgreSQL copies the files of a database, which costs a fraction of what the
// migrations cost. The tables of a store are many, because the vectors are
// divided into 32 buckets and each bucket into one table for each kind of
// record, so a run that migrates for each test spends most of its time on DDL
// that produces the same tables every time.
var template = fmt.Sprintf("mnemonic_template_%d", os.Getpid())

// TestMain builds the template that the tests are given copies of, and removes
// it when the run ends.
func TestMain(m *testing.M) {
	base := os.Getenv(TestURL)
	if base == "" {
		// Every test skips, and none of them needs a template.
		os.Exit(m.Run())
	}
	if err := buildTemplate(context.Background(), base); err != nil {
		fmt.Fprintln(os.Stderr, "build the template database:", err)
		os.Exit(1)
	}
	code := m.Run()
	dropDatabase(context.Background(), base, template)
	os.Exit(code)
}

// buildTemplate creates the database that each test is given a copy of, and
// runs the migrations in it one time.
func buildTemplate(ctx context.Context, base string) error {
	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		return err
	}
	defer admin.Close(ctx)
	if _, err := admin.Exec(ctx, "DROP DATABASE IF EXISTS "+template+" WITH (FORCE)"); err != nil {
		return err
	}
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+template); err != nil {
		return err
	}

	url := databaseNamed(base, template)
	held, err := pgx.Connect(ctx, url)
	if err != nil {
		return err
	}
	// A store creates no extension, so the tests stand in for the application
	// that does. They belong to a database, so the template has them and every
	// copy of it does as well.
	//
	// pg_textsearch is created where the server loaded the library. A server
	// that did not is the one the tests of the fallback read, and creating it
	// there fails and is passed over.
	for _, name := range RequiredExtensions {
		if _, err := held.Exec(ctx, "CREATE EXTENSION IF NOT EXISTS "+name); err != nil {
			held.Close(ctx)
			return err
		}
	}
	held.Exec(ctx, "CREATE EXTENSION IF NOT EXISTS pg_textsearch")
	held.Close(ctx)
	return Migrate(ctx, url)
}

// dropDatabase removes a database and ends the connections that are left on it.
func dropDatabase(ctx context.Context, base, name string) {
	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		return
	}
	defer admin.Close(ctx)
	admin.Exec(ctx, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
}

// databaseNamed returns the connection string with the database replaced.
func databaseNamed(url, name string) string {
	cut := strings.LastIndex(url, "/")
	tail := ""
	if q := strings.Index(url[cut:], "?"); q >= 0 {
		tail = url[cut:][q:]
	}
	return url[:cut] + "/" + name + tail
}

// testURL is the database the tests run against, and it skips a test that runs
// where none is named.
func testURL(t *testing.T) string {
	t.Helper()
	base := os.Getenv(TestURL)
	if base == "" {
		t.Skipf("set %s to run the PostgreSQL tests", TestURL)
	}
	return base
}

// schemaOf returns the schema that a store the tests opened writes in. Each
// store is given a database of its own, so that schema is the public one.
func schemaOf(t *testing.T, s *Store) string {
	t.Helper()
	databaseOf(t, s)
	return "public"
}

// databaseOf returns the database that a store the tests opened writes in.
func databaseOf(t *testing.T, s *Store) string {
	t.Helper()
	held, ok := opened.Load(s)
	if !ok {
		t.Fatalf("the store was not opened by the tests")
	}
	return held.(string)
}

// openDatabase opens a database/sql handle over the database of a store, which
// is what the migrations run on.
func openDatabase(t *testing.T, s *Store) (*sql.DB, error) {
	t.Helper()
	return sql.Open("pgx", databaseNamed(testURL(t), databaseOf(t, s)))
}

// open returns a store over a database of its own, and removes that database
// when the test ends.
//
// The database is a copy of the template, which holds the extensions and the
// tables that the migrations create. The store still runs its migrations and
// finds that there is nothing left to do.
func open(t *testing.T, opts ...Option) *Store {
	t.Helper()
	return openMode(t, askedMethod(), opts...)
}

// lexemeStore returns a store that searches words with PostgreSQL's built-in
// full-text search, whichever way the run asks for.
//
// A test of that search covers what it does and not what the store was opened
// for, so it names the mode rather than take the one of the run. The tests of
// choosing the terms of a query are the ones that need it: a store that ranks
// with BM25 chooses none.
func lexemeStore(t *testing.T, opts ...Option) *Store {
	t.Helper()
	return openMode(t, FTS, opts...)
}

func openMode(t *testing.T, method TextSearchMethod, opts ...Option) *Store {
	t.Helper()
	base := testURL(t)
	ctx := t.Context()

	name := fmt.Sprintf("mnemonic_test_%d_%d", os.Getpid(), databases.Add(1))
	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatalf("connect to the test database: %v", err)
	}
	_, err = admin.Exec(ctx, "CREATE DATABASE "+name+" TEMPLATE "+template)
	admin.Close(ctx)
	if err != nil {
		t.Fatalf("copy the template for a test: %v", err)
	}

	// This runs after the store below is closed, because a cleanup runs before
	// the ones that were added ahead of it.
	t.Cleanup(func() {
		dropDatabase(context.WithoutCancel(ctx), base, name)
	})

	if method == PgTextSearch {
		opts = append([]Option{WithPgTextSearch()}, opts...)
	}
	s, err := Open(ctx, databaseNamed(base, name), opts...)
	if err != nil {
		t.Fatalf("Open() = %v", err)
	}
	opened.Store(s, name)
	t.Cleanup(func() {
		opened.Delete(s)
		s.Close()
	})
	return s
}

// analyze writes the statistics that a search reads to tell how common a word
// is. Nothing writes them as rows arrive, so a test that reads them runs this
// first.
func analyze(t *testing.T, s *Store) {
	t.Helper()
	if _, err := s.pool.Exec(t.Context(), "ANALYZE memory_search"); err != nil {
		t.Fatalf("ANALYZE memory_search = %v", err)
	}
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
