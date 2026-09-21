package postgres

import (
	"context"
	"fmt"
	"iter"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/partite-ai/modelg"
)

// A Database is what a store reads and writes through.
//
// [NewPgxDatabase] returns one over a pgx pool, and [Open] and [OpenPool] use
// it. An application that opens transactions of its own implements this
// instead. Return the application's transaction from Begin, and the store's
// writes commit with the application's.
//
// The store does not change the settings of a session, so every connection this
// returns must already be able to find its tables. Put their schema on the
// search path of the pool or of the connection string it was opened with.
type Database interface {
	modelg.TxDB

	// Acquire returns one connection of the database, which belongs to the
	// caller until it is released. [Store.Claimant] needs it: the lock that
	// says a claimant is alive belongs to a session, so it stands only while
	// one connection stays open.
	//
	// It must not return the connection that an application's transaction runs
	// on. A sweep finds the claimants that are gone by taking their locks, and
	// a session already owns the locks it took, so a claimant that shared a
	// connection with a sweep would free its own claims.
	Acquire(ctx context.Context) (Connection, error)
}

// A Connection is one connection of the database. Statements run on it outside
// any transaction, and Release gives it back.
type Connection interface {
	modelg.DB
	Release()
}

// NewPgxDatabase returns a database over a pgx pool.
func NewPgxDatabase(pool *pgxpool.Pool) Database {
	return pgxDatabase{TxDB: modelg.NewPgxDB(pool), pool: pool}
}

type pgxDatabase struct {
	modelg.TxDB
	pool *pgxpool.Pool
}

func (d pgxDatabase) Acquire(ctx context.Context) (Connection, error) {
	conn, err := d.pool.Acquire(ctx)
	if err != nil {
		return nil, err
	}
	return NewPgxConnection(conn), nil
}

// NewPgxConnection returns a [Connection] over one connection of a pgx pool.
// An application that implements [Database] itself uses it for Acquire.
func NewPgxConnection(conn *pgxpool.Conn) Connection {
	return pgxConn{conn: conn}
}

// A pgxConn runs a statement on one connection of a pool, outside any
// transaction.
type pgxConn struct {
	conn *pgxpool.Conn
}

func (c pgxConn) Exec(ctx context.Context, query string, args ...any) (modelg.Result, error) {
	tag, err := c.conn.Exec(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	return commandTag{tag}, nil
}

func (c pgxConn) Query(ctx context.Context, query string, args ...any) iter.Seq2[modelg.Row, error] {
	return func(yield func(modelg.Row, error) bool) {
		rows, err := c.conn.Query(ctx, query, args...)
		if err != nil {
			yield(nil, err)
			return
		}
		defer rows.Close()
		var names []string
		for rows.Next() {
			if !yield(pgxRow{rows: rows, names: &names}, nil) {
				return
			}
		}
		if err := rows.Err(); err != nil {
			yield(nil, err)
		}
	}
}

func (c pgxConn) CreateVariablesScope() modelg.QueryVariablesScope {
	return modelg.NewPostgresQueryVariablesScope()
}

func (c pgxConn) Release() { c.conn.Release() }

var _ Connection = pgxConn{}

// A commandTag reports what a statement did.
type commandTag struct {
	tag pgconn.CommandTag
}

func (t commandTag) LastInsertId() (int64, error) {
	return 0, fmt.Errorf("postgres reports no last insert id")
}

func (t commandTag) RowsAffected() (int64, error) { return t.tag.RowsAffected(), nil }

// A pgxRow is one row of a query that ran on a connection.
type pgxRow struct {
	rows  pgx.Rows
	names *[]string
}

func (r pgxRow) Columns() ([]string, error) {
	if *r.names == nil {
		fields := r.rows.FieldDescriptions()
		out := make([]string, len(fields))
		for i, f := range fields {
			out[i] = f.Name
		}
		*r.names = out
	}
	return *r.names, nil
}

func (r pgxRow) Scan(dest ...any) error { return r.rows.Scan(dest...) }
