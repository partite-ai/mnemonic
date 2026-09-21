// Package sqlite holds the SQLite store for mnemonic.
//
// It is the reference provider. An application that runs SQLite supplies the
// uri of a database and needs nothing else: the store creates its schema, keeps
// it up to date, and serves every read and write that mnemonic makes.
//
// SQLite takes one writer at a time, so mnemonic embeds a model, computes an
// embedding, and decides what to write before it opens a write transaction.
package sqlite

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"iter"
	"sync"
	"time"

	"github.com/partite-ai/modelg"
	"github.com/pressly/goose/v3"
	_ "modernc.org/sqlite"     // the database/sql driver that migrations run on
	_ "modernc.org/sqlite/vec" // vec_distance_cosine, which a search by meaning reads
	"zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/partite-ai/mnemonic/store"
	"github.com/partite-ai/mnemonic/store/sqlite/models"
)

//go:embed migrations/*.sql
var migrations embed.FS

var _ store.Store = (*Store)(nil)

// DefaultPoolSize is the number of connections a store opens when the
// application names none.
const DefaultPoolSize = 8

// DefaultQueryTerms is how many words of a query the search over words keeps
// unless the application sets another number. It keeps the ones that fewest
// records hold.
const DefaultQueryTerms = 16

// DefaultCommonTerm is the share of the records a word is in before a search
// leaves it out, unless the application sets another share.
//
// A word that most records hold separates none of them. It matches nearly
// everything, so it costs the search time and moves its order towards whatever
// record is longest.
const DefaultCommonTerm = 0.4

// DefaultBusyTimeout is how long a connection waits for the write lock before
// it gives up.
//
// SQLite takes one writer at a time, and a writer that finds the lock held
// fails at once unless it is told to wait. Mnemonic keeps a write short, so a
// wait of this length covers the writes of a busy store and still reports a
// writer that has stopped.
const DefaultBusyTimeout = 10 * time.Second

// DefaultPageSize is how many records a page of a list holds when the search
// has no limit. A list reads one page into memory, so a search with no limit
// still reads a bounded number of records.
const DefaultPageSize = 50

// A Store keeps the records of mnemonic in a SQLite database.
type Store struct {
	pool *sqlitex.Pool
	db   *modelg.SqliteDB

	// queryTerms is how many words of a query the search over words keeps, and
	// commonTerm is the share of the records a word is in before it is left
	// out. commonFloor is how many records the index holds before a word is
	// left out for being common.
	queryTerms  int
	commonTerm  float64
	commonFloor int

	// tok splits a query into the terms that the indexes hold.
	tok *tokenizer

	// claimants counts the claimants this store has opened and not closed.
	// [Store.ReleaseAllClaims] reads it: freeing every claim while one of them
	// works would take that work from it.
	claimantsMu sync.Mutex
	claimants   int
}

// An Option changes how a store opens.
type Option func(*options)

type options struct {
	poolSize    int
	busy        time.Duration
	queryTerms  int
	commonTerm  float64
	commonFloor int
}

// WithBusyTimeout sets how long a connection waits for the write lock before
// it gives up. It defaults to [DefaultBusyTimeout].
func WithBusyTimeout(d time.Duration) Option {
	return func(o *options) { o.busy = d }
}

// WithPoolSize sets the number of connections the store opens. It defaults to
// [DefaultPoolSize].
//
// One write runs at a time whatever this is set to, because that is all SQLite
// allows. The size bounds the reads that run beside it.
func WithPoolSize(n int) Option {
	return func(o *options) { o.poolSize = n }
}

// WithQueryTerms sets how many words of a query the search over words keeps.
// It defaults to [DefaultQueryTerms], and a value below one keeps every word.
//
// The words it keeps are the ones that fewest records hold. A long question
// carries a few words that separate records and many that nearly every record
// of the store holds, and the common ones match almost everything: they cost
// the search time and they move the order towards whatever is longest.
func WithQueryTerms(n int) Option {
	return func(o *options) { o.queryTerms = n }
}

// WithCommonTerms sets the share of the records a word is in before a search
// over words leaves it out. It defaults to [DefaultCommonTerm], and a value of
// one or more keeps every word. An index of fewer than 1000 records leaves out
// no word for being common, whatever the share.
//
// It takes the place of a fixed list of stopwords. A list holds for one
// language and one kind of content, and it decides at write time, so a word it
// drops is gone from the index. This decides at read time from what the store
// actually holds, so a word that is common in a store of Go questions and rare
// in a store of recipes is left out of one and kept in the other.
func WithCommonTerms(share float64) Option {
	return func(o *options) { o.commonTerm = share }
}

// Open returns a store over the database that uri names, creating it and its
// schema if they are absent and bringing an older schema up to date.
//
// The uri is what sqlitex.NewPool reads, passed through as it is given: the
// path of a file, or a URI that names one with parameters after it, such as
// "file:memory.db?_txlock=immediate". A database that lives in memory is named
// "file::memory:?cache=shared" or "file:<name>?mode=memory&cache=shared"; a
// plain ":memory:" is refused, because a store holds a pool of connections and
// each of them would open a database of its own.
//
// The store runs in WAL mode, so a read runs while a write runs.
func Open(ctx context.Context, uri string, opts ...Option) (*Store, error) {
	o := options{
		poolSize:    DefaultPoolSize,
		busy:        DefaultBusyTimeout,
		queryTerms:  DefaultQueryTerms,
		commonTerm:  DefaultCommonTerm,
		commonFloor: commonTermFloor,
	}
	for _, opt := range opts {
		opt(&o)
	}
	if err := registerPadName(); err != nil {
		return nil, err
	}
	// The migrations run on a handle of their own, which stays open until the
	// pool is up. A database that lives in memory is destroyed when the last
	// connection to it closes, so a handle closed before the pool opened would
	// leave the pool an empty database.
	held, err := sql.Open("sqlite", uri)
	if err != nil {
		return nil, fmt.Errorf("open sqlite for migration: %w", err)
	}
	defer held.Close()
	if err := migrate(ctx, held); err != nil {
		return nil, err
	}
	pool, err := sqlitex.NewPool(uri, sqlitex.PoolOptions{
		PoolSize: o.poolSize,
		PrepareConn: func(conn *sqlite.Conn) error {
			if err := addPadName(conn); err != nil {
				return err
			}
			pragmas := []string{
				"PRAGMA foreign_keys = ON;",
				fmt.Sprintf("PRAGMA busy_timeout = %d;", o.busy.Milliseconds()),
			}
			for _, p := range pragmas {
				if err := sqlitex.ExecuteTransient(conn, p, nil); err != nil {
					return err
				}
			}
			return nil
		},
	})
	if err != nil {
		return nil, fmt.Errorf("open sqlite pool: %w", err)
	}
	tok, err := newTokenizer()
	if err != nil {
		pool.Close()
		return nil, err
	}
	return &Store{
		pool:        pool,
		db:          modelg.NewSqliteDB(pool),
		queryTerms:  o.queryTerms,
		commonTerm:  o.commonTerm,
		commonFloor: o.commonFloor,
		tok:         tok,
	}, nil
}

// Close releases the connections of the store.
func (s *Store) Close() error {
	return errors.Join(s.tok.Close(), s.pool.Close())
}

// migrate brings the schema up to date on the handle given. Migrations run one
// time when the store opens, before it takes its pool.
//
// The handle reads the same uri that the pool does. The two drivers take the
// same forms and each passes over the parameters of the other.
func migrate(ctx context.Context, db *sql.DB) error {
	// WAL stays with the file, so this is set one time.
	if _, err := db.ExecContext(ctx, "PRAGMA journal_mode = WAL;"); err != nil {
		return fmt.Errorf("set wal mode: %w", err)
	}
	if _, err := db.ExecContext(ctx, "PRAGMA busy_timeout = 10000;"); err != nil {
		return fmt.Errorf("set busy timeout: %w", err)
	}
	dir, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return fmt.Errorf("read migrations: %w", err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, db, dir)
	if err != nil {
		return fmt.Errorf("prepare migrations: %w", err)
	}
	if _, err := p.Up(ctx); err != nil {
		return fmt.Errorf("run migrations: %w", err)
	}
	return nil
}

// Read runs fn in a transaction that reads.
func (s *Store) Read(ctx context.Context, p store.Partition, fn func(context.Context, store.ReadTx) error) error {
	return s.run(ctx, p, true, func(ctx context.Context, tx *conn) error {
		return fn(ctx, &readTx{conn: tx})
	})
}

// Write runs fn in a transaction that reads and writes.
func (s *Store) Write(ctx context.Context, p store.Partition, fn func(context.Context, store.WriteTx) error) error {
	return s.run(ctx, p, false, func(ctx context.Context, tx *conn) error {
		return fn(ctx, &writeTx{conn: tx})
	})
}

// ReadSystem runs fn in a transaction that reads the records which sit beside
// the partitions, and WriteSystem in one that writes them.
func (s *Store) ReadSystem(ctx context.Context, fn func(context.Context, store.SystemReadTx) error) error {
	return s.read(ctx, func(ctx context.Context, tx *conn) error {
		return fn(ctx, &systemTx{conn: tx})
	})
}

func (s *Store) WriteSystem(ctx context.Context, fn func(context.Context, store.SystemWriteTx) error) error {
	return s.write(ctx, func(ctx context.Context, tx *conn) error {
		return fn(ctx, &systemTx{conn: tx})
	})
}

// write runs fn in a write transaction that belongs to no partition. The queue
// and its claimants sit beside the partitions rather than inside one.
func (s *Store) write(ctx context.Context, fn func(context.Context, *conn) error) error {
	return s.run(ctx, "", false, fn)
}

// read runs fn in a read transaction that belongs to no partition.
func (s *Store) read(ctx context.Context, fn func(context.Context, *conn) error) error {
	return s.run(ctx, "", true, fn)
}

// run opens a transaction, hands it to fn, and commits when fn returns
// nothing. It rolls back on any error, so a transaction never outlives the
// call that made it.
func (s *Store) run(ctx context.Context, p store.Partition, readOnly bool, fn func(context.Context, *conn) error) (err error) {
	tx, err := s.db.Begin(ctx, &modelg.TxOpts{ReadOnly: readOnly})
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	c := &conn{
		tx: tx, db: s.db, partition: p,
		queryTerms: s.queryTerms, commonTerm: s.commonTerm, commonFloor: s.commonFloor, tok: s.tok,
	}
	c.q = queries{
		document:         models.NewDocumentQueries(c),
		chunk:            models.NewChunkQueries(c),
		job:              models.NewJobQueries(c),
		partition:        models.NewPartitionQueries(c),
		claimant:         models.NewClaimantQueries(c),
		failedJob:        models.NewFailedJobQueries(c),
		embedding:        models.NewEmbeddingQueries(c),
		sourceChunk:      models.NewSourceChunkQueries(c),
		fact:             models.NewFactQueries(c),
		observation:      models.NewObservationQueries(c),
		memorySearch:     models.NewMemorySearchQueries(c),
		entity:           models.NewEntityQueries(c),
		extraction:       models.NewExtractionQueries(c),
		consolidationRun: models.NewConsolidationRunQueries(c),
		extractionRun:    models.NewExtractionRunQueries(c),
	}

	// The rollback runs while a panic unwinds as well as on an error, so a
	// transaction never outlives the call that made it and its connection
	// always returns to the pool.
	committed := false
	defer func() {
		if !committed {
			tx.Rollback(context.WithoutCancel(ctx))
		}
	}()
	if err = fn(ctx, c); err != nil {
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	committed = true
	return nil
}

// A conn is the handle one transaction runs on. It adapts a [modelg.Tx] to a
// [modelg.DB], because generated queries take the second and modelg supplies
// no bridge between them.
type conn struct {
	tx modelg.Tx
	db *modelg.SqliteDB

	partition store.Partition
	q         queries

	// queryTerms is how many words of a query the search over words keeps, and
	// commonTerm is the share of the records a word is in before it is left
	// out. commonFloor is how many records the index holds before a word is
	// left out for being common.
	queryTerms  int
	commonTerm  float64
	commonFloor int

	// tok splits a query into the terms that the indexes hold.
	tok *tokenizer

	// id is the identity of the partition, and it is zero until something
	// reads or creates it.
	id int64
}

// queries are the generated query sets, each one running on the transaction
// that holds them.
type queries struct {
	document         models.DocumentQueries
	chunk            models.ChunkQueries
	job              models.JobQueries
	partition        models.PartitionQueries
	claimant         models.ClaimantQueries
	failedJob        models.FailedJobQueries
	embedding        models.EmbeddingQueries
	sourceChunk      models.SourceChunkQueries
	fact             models.FactQueries
	observation      models.ObservationQueries
	memorySearch     models.MemorySearchQueries
	entity           models.EntityQueries
	extraction       models.ExtractionQueries
	consolidationRun models.ConsolidationRunQueries
	extractionRun    models.ExtractionRunQueries
}

func (c *conn) Exec(ctx context.Context, query string, args ...any) (modelg.Result, error) {
	return c.tx.Exec(ctx, query, args...)
}

func (c *conn) Query(ctx context.Context, query string, args ...any) iter.Seq2[modelg.Row, error] {
	return c.tx.Query(ctx, query, args...)
}

func (c *conn) CreateVariablesScope() modelg.QueryVariablesScope {
	return c.db.CreateVariablesScope()
}

var _ modelg.DB = (*conn)(nil)
