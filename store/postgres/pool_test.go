package postgres

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/partite-ai/modelg"

	"github.com/partite-ai/mnemonic/store"
)

// application stands in for the application that holds the pool: a database of
// its own, a schema for its own tables and a schema for the store's, and a pool
// whose search path names its own.
type application struct {
	pool   *pgxpool.Pool
	url    string
	schema string
}

// openApplication makes that database and returns the pool over it. The tables
// of the store are migrated into the schema named, and the pool is opened with
// a search path that holds the application's schema first and the store's after
// it, which is what an application that shares its pool has to do.
func openApplication(t *testing.T, schema string) *application {
	t.Helper()
	base := testURL(t)
	ctx := t.Context()

	name := fmt.Sprintf("mnemonic_pool_%d_%d", os.Getpid(), databases.Add(1))
	admin, err := pgxpool.New(ctx, base)
	if err != nil {
		t.Fatalf("connect to the test database: %v", err)
	}
	_, err = admin.Exec(ctx, "CREATE DATABASE "+name+" TEMPLATE template0")
	admin.Close()
	if err != nil {
		t.Fatalf("create the database of an application: %v", err)
	}
	t.Cleanup(func() { dropDatabase(context.WithoutCancel(ctx), base, name) })

	url := databaseNamed(base, name)
	setup, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatalf("connect to the database of an application: %v", err)
	}
	for _, ext := range RequiredExtensions {
		if _, err := setup.Exec(ctx, "CREATE EXTENSION IF NOT EXISTS "+ext); err != nil {
			setup.Close()
			t.Fatalf("create the extension %s: %v", ext, err)
		}
	}
	// The application's own schema, and the one the store's tables go in.
	for _, s := range []string{"app", schema} {
		if _, err := setup.Exec(ctx, "CREATE SCHEMA IF NOT EXISTS "+s); err != nil {
			setup.Close()
			t.Fatalf("create the schema %s: %v", s, err)
		}
	}
	if _, err := setup.Exec(ctx, "CREATE TABLE app.thing (id bigint PRIMARY KEY)"); err != nil {
		setup.Close()
		t.Fatalf("create a table of the application: %v", err)
	}
	setup.Close()

	// The migration writes the store's tables into the schema its own
	// connection string names.
	if err := Migrate(ctx, withSearchPath(t, url, schema+",public")); err != nil {
		t.Fatalf("Migrate() = %v", err)
	}

	pool, err := pgxpool.New(ctx, withSearchPath(t, url, "app,"+schema+",public"))
	if err != nil {
		t.Fatalf("open the pool of an application: %v", err)
	}
	t.Cleanup(pool.Close)
	return &application{pool: pool, url: url, schema: schema}
}

// withSearchPath returns the connection string with search_path set to path.
// The connection string may have a query or not.
func withSearchPath(t *testing.T, conn, path string) string {
	t.Helper()
	u, err := url.Parse(conn)
	if err != nil {
		t.Fatalf("parse the connection string: %v", err)
	}
	q := u.Query()
	q.Set("search_path", path)
	u.RawQuery = q.Encode()
	return u.String()
}

// A store over the pool of an application reads and writes through it, resolves
// its own tables from the schema it was given, and closes none of that pool.
func TestAStoreOverAnApplicationPoolReadsItsOwnSchema(t *testing.T) {
	app := openApplication(t, "memory")
	ctx := t.Context()

	s, err := OpenPool(ctx, app.pool)
	if err != nil {
		t.Fatalf("OpenPool() = %v", err)
	}
	if err := s.Write(ctx, "tenant", func(ctx context.Context, tx store.WriteTx) error {
		_, err := tx.PutDocument(ctx, store.DocumentInput{ExternalID: "one"})
		return err
	}); err != nil {
		t.Fatalf("Write() = %v", err)
	}

	var held int64
	if err := app.pool.QueryRow(ctx,
		"SELECT count(*) FROM memory.documents").Scan(&held); err != nil {
		t.Fatalf("read the documents of the store: %v", err)
	}
	if held != 1 {
		t.Errorf("%d documents in the schema of the store, want the one that was written", held)
	}

	// The search path of the pool is the application's, and the store changed
	// nothing on the connection it gave back.
	var path string
	if err := app.pool.QueryRow(ctx, "SHOW search_path").Scan(&path); err != nil {
		t.Fatalf("read the search path of the pool: %v", err)
	}
	if !strings.HasPrefix(path, "app") {
		t.Errorf("the search path of the pool is %q, want the one the application opened with", path)
	}

	// Closing the store leaves the pool of the application open.
	if err := s.Close(); err != nil {
		t.Fatalf("Close() = %v", err)
	}
	if _, err := app.pool.Exec(ctx, "SELECT 1"); err != nil {
		t.Errorf("the pool of the application after the store closed = %v, want it open", err)
	}
}

// ambientKey marks the context with the transaction that an application
// opened, the way an application holds one.
type ambientKey struct{}

// An appDatabase is the database an application supplies. It opens the store's
// transactions on the one the application already has, where there is one.
type appDatabase struct {
	Database
}

func (d appDatabase) Begin(ctx context.Context, opts *modelg.TxOpts) (modelg.Tx, error) {
	app, ok := ctx.Value(ambientKey{}).(modelg.Tx)
	if !ok {
		return d.Database.Begin(ctx, opts)
	}
	return joinedTx{app}, nil
}

// A joinedTx is the application's transaction. The store never ends it.
type joinedTx struct {
	modelg.Tx
}

func (j joinedTx) Commit(ctx context.Context) error   { return nil }
func (j joinedTx) Rollback(ctx context.Context) error { return nil }

// appStore opens a store that joins the transactions of an application.
func appStore(t *testing.T, app *application) *Store {
	t.Helper()
	s, err := New(t.Context(), appDatabase{NewPgxDatabase(app.pool)})
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	return s
}

// inTransaction opens one transaction of the application and runs fn inside it,
// with that transaction in the context for the store to find. fn writes the
// rows of the application on the transaction it is given.
func inTransaction(t *testing.T, db *modelg.PgxDB, fn func(ctx context.Context, tx modelg.Tx) error) error {
	t.Helper()
	ctx := t.Context()
	tx, err := db.Begin(ctx, &modelg.TxOpts{})
	if err != nil {
		t.Fatalf("Begin() = %v", err)
	}
	if err := fn(context.WithValue(ctx, ambientKey{}, tx), tx); err != nil {
		tx.Rollback(context.WithoutCancel(ctx))
		return err
	}
	return tx.Commit(ctx)
}

// A store that joins the transaction of an application writes on it, so what
// the store wrote and what the application wrote commit together, and a
// rollback takes both.
func TestAStoreJoinsTheTransactionOfTheApplication(t *testing.T) {
	app := openApplication(t, "memory")
	ctx := t.Context()
	db := modelg.NewPgxDB(app.pool)

	s := appStore(t, app)

	documents := func() int64 {
		t.Helper()
		var held int64
		if err := app.pool.QueryRow(ctx, "SELECT count(*) FROM memory.documents").Scan(&held); err != nil {
			t.Fatalf("read the documents of the store: %v", err)
		}
		return held
	}
	things := func() int64 {
		t.Helper()
		var held int64
		if err := app.pool.QueryRow(ctx, "SELECT count(*) FROM app.thing").Scan(&held); err != nil {
			t.Fatalf("read the rows of the application: %v", err)
		}
		return held
	}

	// A transaction that rolls back takes the write of the store with it.
	want := fmt.Errorf("the application gave up")
	err := inTransaction(t, db, func(ctx context.Context, tx modelg.Tx) error {
		if _, err := tx.Exec(ctx, "INSERT INTO app.thing (id) VALUES (1)"); err != nil {
			return err
		}
		if err := s.Write(ctx, "tenant", func(ctx context.Context, tx store.WriteTx) error {
			_, err := tx.PutDocument(ctx, store.DocumentInput{ExternalID: "rolled back"})
			return err
		}); err != nil {
			return err
		}
		// The store wrote on the transaction and committed nothing, so nothing
		// outside it reads either write yet.
		if got := documents(); got != 0 {
			t.Errorf("%d documents before the application committed, want none", got)
		}
		return want
	})
	if err != want {
		t.Fatalf("the transaction returned %v, want the error the application gave", err)
	}
	if got, other := documents(), things(); got != 0 || other != 0 {
		t.Errorf("%d documents and %d rows of the application after a rollback, want none of either",
			got, other)
	}

	// A transaction that commits keeps both.
	if err := inTransaction(t, db, func(ctx context.Context, tx modelg.Tx) error {
		if _, err := tx.Exec(ctx, "INSERT INTO app.thing (id) VALUES (2)"); err != nil {
			return err
		}
		return s.Write(ctx, "tenant", func(ctx context.Context, tx store.WriteTx) error {
			_, err := tx.PutDocument(ctx, store.DocumentInput{ExternalID: "kept"})
			return err
		})
	}); err != nil {
		t.Fatalf("the transaction returned %v", err)
	}
	if got, other := documents(), things(); got != 1 || other != 1 {
		t.Errorf("%d documents and %d rows of the application after a commit, want one of each",
			got, other)
	}
}

// The store does not change the settings of a transaction it joined, so the
// statements of the application after it read the schema they read before.
func TestAStoreChangesNoSettingOfTheApplication(t *testing.T) {
	app := openApplication(t, "memory")
	db := modelg.NewPgxDB(app.pool)

	s := appStore(t, app)
	if err := inTransaction(t, db, func(ctx context.Context, appTx modelg.Tx) error {
		if err := s.Write(ctx, "tenant", func(ctx context.Context, tx store.WriteTx) error {
			_, err := tx.PutDocument(ctx, store.DocumentInput{ExternalID: "one"})
			return err
		}); err != nil {
			return err
		}
		// The application's schema is first on the path, and the store left it
		// there.
		_, err := appTx.Exec(ctx, "INSERT INTO thing (id) VALUES (1)")
		return err
	}); err != nil {
		t.Fatalf("the application wrote its own table after the store = %v", err)
	}
}
