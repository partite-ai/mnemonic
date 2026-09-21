// Package postgres holds the PostgreSQL store for mnemonic.
//
// An application that runs PostgreSQL supplies a connection string and the
// extensions of [RequiredExtensions]: the store creates its schema, keeps it up
// to date, and serves every read and write that mnemonic makes.
//
// The extensions are the application's to create. CREATE EXTENSION needs
// privileges over the database that a deployment grants to a person rather than
// to the role a store runs as, so [Open] reads which are there and names the
// ones that are missing.
//
// A search over words uses the full-text search of PostgreSQL, under a
// configuration the migration writes. It lowercases, folds the marks off a
// letter so that a search for "cafe" finds "Café", stems nothing and drops no
// stopword. It ranks with ts_rank_cd, which scores a record from the query
// terms it holds, how near they lie to each other, and how long the record is,
// and which weighs no term against another.
//
// [WithPgTextSearch] ranks with BM25 instead, which weighs a term by how rare it is, so
// a record holding an uncommon word of the query ranks above one holding a
// common word. It reads two indexes, one over what a record says and one over
// what it links to, and adds their scores under a weight. It needs the
// pg_textsearch extension, which a server loads at its start, so a database
// started without it searches with the built-in ranking.
//
// A search that ranks with ts_rank_cd also leaves out the words that too great
// a share of the records hold. That ranking weighs no term against another, so
// a word most records hold would move an order as far as a word one record
// holds. The share is what the last ANALYZE of the index recorded, so a store
// that has never been analyzed leaves out no word. Autovacuum analyzes a table
// that has changed enough, and an application that loads a corpus at once runs
// an ANALYZE after it.
//
// A search that ranks with BM25 keeps every word. The stopwords are gone before
// a query is built, and BM25 weighs what is left by how rare it is, so a word
// most records hold moves an order very little.
//
// A search by meaning reads every vector its filter allows, which is correct at
// any size and costs more as a partition grows. [WithVectorIndex] builds an
// index over the vectors of one width, and a search that would have read many
// of them reads that instead. A search whose filter is narrow keeps reading the
// records of the filter, because the database holds those together already.
//
// Several claimants run at one time. A claim locks the rows it takes and passes
// over the rows another claimant holds, so two processes take disjoint work and
// neither waits for the other. Nothing here returns [store.ErrSuperseded],
// which a store returns only where one claimant runs at a time.
//
// The store does not change the settings of a session. Every connection it is
// given must be able to find its tables, so put their schema on the search path
// of the pool or of the connection string.
//
// An application that builds a vector index sets hnsw.iterative_scan to
// relaxed_order on those connections. pgvector walks an index until it has
// hnsw.ef_search candidates and then drops the ones the filter refuses, and
// every search mnemonic makes has a filter, so without this a search can come
// back empty when a store with no index would have found records.
//
// hnsw.ef_search is how much of the graph each walk covers. With a higher
// number the search finds nearer records and takes longer. Once the scan is
// iterative it does not change how many records come back.
//
// A claimant holds one connection for as long as it lives, and the lock on
// that connection is what says its process is alive. A connection that
// closes frees that lock at once, so the work of a process that stopped returns
// to the queue without a timeout, and the work of a process that is paused
// stays where it is. An application that runs a pooler in front of PostgreSQL
// therefore runs it in session mode.
package postgres

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"iter"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/partite-ai/modelg"
	"github.com/pressly/goose/v3"

	"github.com/partite-ai/mnemonic/store"
	"github.com/partite-ai/mnemonic/store/postgres/models"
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

// DefaultPageSize is how many records a page of a list holds when the search
// has no limit. A list reads one page into memory, so a search with no limit
// still reads a bounded number of records.
const DefaultPageSize = 50

// DefaultEntityFloor is the least trigram similarity that a probe for entity
// candidates returns, unless the application sets another.
//
// It is a floor and not a threshold. Mnemonic scores every candidate itself, so
// this only bounds how many rows the probe reads, and a value near zero returns
// more candidates and costs more.
const DefaultEntityFloor = 0.1

// A Store keeps the records of mnemonic in a PostgreSQL database.
type Store struct {
	db Database

	// close releases what [Open] opened. It is nil for a store over a database
	// the application gave, because the application closes that itself.
	close func()

	// queryTerms is how many words of a query the search over words keeps, and
	// commonTerm is the share of the records a word is in before it is left
	// out. commonFloor is how many records the index holds before a word is
	// left out for being common.
	queryTerms  int
	commonTerm  float64
	commonFloor int

	// textSearchMethod is the way the store searches the words of a query. It
	// is [FTS] where the store was not opened for the extension, and where the
	// database it opened has none to build the indexes with.
	textSearchMethod TextSearchMethod

	// linkWeight is what a record found by what it links to is worth against
	// one found by what it says.
	linkWeight float64
}

// An Option changes how a store opens.
type Option func(*options)

type options struct {
	poolSize    int
	queryTerms  int
	commonTerm  float64
	commonFloor int
	entityFloor float64
	migrate     bool

	// textSearchMethod is the way of searching that was asked for, and
	// linkWeight is what the links of a record are worth against its words
	// where that way weighs the two.
	textSearchMethod TextSearchMethod
	linkWeight       float64

	// vectorIndex are the widths of the formats to build a vector index over.
	vectorIndex []int
}

// WithPoolSize sets the number of connections the store opens. It defaults to
// [DefaultPoolSize].
//
// Each claimant holds one of them for as long as it lives, because the lock
// that says a claimant is alive belongs to a session. A process therefore opens
// a pool larger than the number of claimants it opens, and the rest of the pool
// is what its reads and writes run on.
func WithPoolSize(n int) Option {
	return func(o *options) { o.poolSize = n }
}

// WithQueryTerms sets how many words of a query the search over words keeps.
// It defaults to [DefaultQueryTerms], and a value below one keeps every word. A
// store that ranks with BM25 keeps every word and reads this not at all.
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
// no word for being common, whatever the share. A store that ranks with BM25
// keeps every word and reads this not at all.
//
// It takes the place of a fixed list of stopwords. A list holds for one
// language and one kind of content, and it decides at write time, so a word it
// drops is gone from the index. This decides at read time from what the store
// actually holds, so a word that is common in a store of Go questions and rare
// in a store of recipes is left out of one and kept in the other.
//
// The share is what the last ANALYZE of the index recorded. A store that has
// never been analyzed leaves out no word.
func WithCommonTerms(share float64) Option {
	return func(o *options) { o.commonTerm = share }
}

// WithEntityFloor sets the least trigram similarity that a probe for entity
// candidates returns. It defaults to [DefaultEntityFloor].
//
// Mnemonic scores every candidate itself, so a low floor costs time and a high
// one drops candidates that would have won.
func WithEntityFloor(f float64) Option {
	return func(o *options) { o.entityFloor = f }
}

// DefaultLinkWeight is what a record found by what it links to is worth
// against one found by what it says, unless the application sets another
// number.
//
// The entities of a search are not the words of the query. They are the
// entities of the records that the search by meaning ranked first, so a record
// that matches one of them is a record that something near the query mentioned.
// That is weaker evidence than a word the query holds, and this is how much
// weaker.
const DefaultLinkWeight = 0.1

// WithPgTextSearch searches the words of a query with the pg_textsearch
// extension rather than with PostgreSQL's built-in full-text search.
//
// The extension ranks with BM25, which weighs a term by how rare it is, so a
// record with an uncommon word of the query ranks above one with a common word.
// The built-in ranking weighs no term against another.
//
// It needs the pg_textsearch extension, which a server loads at its start
// rather than on a statement, so a database that was not started with
// shared_preload_libraries = 'pg_textsearch' cannot be given it. A store opened
// with this against such a database opens, searches with the built-in full-text
// search, and reports false from [Store.PgTextSearch].
//
// The first open of a store that holds records already builds the indexes,
// which takes as long as the records are many. Every open after that finds them
// built.
func WithPgTextSearch() Option {
	return func(o *options) { o.textSearchMethod = PgTextSearch }
}

// WithLinkWeight sets what a record found by what it links to is worth against
// one found by what it says. It defaults to [DefaultLinkWeight], and only a
// store that searches with pg_textsearch reads it.
func WithLinkWeight(w float64) Option {
	return func(o *options) { o.linkWeight = w }
}

// WithVectorIndex builds an index over the vectors of each width given, with
// the migrations.
//
// An application names the widths of the formats its embedders produce. A store
// that names none reads every vector a search allows, which is correct and
// costs more as a partition grows.
//
// Only the owner of a table can build an index on it, so this runs with the
// migrations. An application that migrates as one role and runs as another
// passes it to [Migrate] or [MigrateDB] as well as to [Open].
//
// The first migration of a schema that already holds vectors builds the index,
// which is slow when there are many. Later migrations find it built.
func WithVectorIndex(dimensions ...int) Option {
	return func(o *options) { o.vectorIndex = append(o.vectorIndex, dimensions...) }
}

// WithoutMigrations opens a store over a schema that something else keeps up to
// date. [Migrate] is what that something calls.
//
// Use it where the role the application connects as may not change the schema,
// which is how a deployment separates the two.
func WithoutMigrations() Option {
	return func(o *options) { o.migrate = false }
}

// Open returns a store over the database that url names, creating its schema if
// it is absent and bringing an older schema up to date.
//
// The url is what pgx reads, such as
// "postgres://user:password@host:5432/database". The store does not change the
// settings of a session, so name the schema of the tables in that url where the
// connection's search path does not reach them already.
func Open(ctx context.Context, url string, opts ...Option) (*Store, error) {
	o := defaultOptions()
	for _, opt := range opts {
		opt(&o)
	}
	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("read the connection string: %w", err)
	}
	config.MaxConns = int32(o.poolSize)

	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, fmt.Errorf("open postgres pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("reach postgres: %w", err)
	}
	s := newStore(NewPgxDatabase(pool), &o)
	s.close = pool.Close
	// The schema is built on extensions that a store creates none of, so it
	// says which are missing before a migration fails on one of them.
	if err := s.checkExtensions(ctx); err != nil {
		s.Close()
		return nil, err
	}
	if o.migrate {
		if err := Migrate(ctx, url, opts...); err != nil {
			s.Close()
			return nil, err
		}
	}
	if err := s.ready(ctx); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

// ready reads which kind of word search the schema was built for.
//
// The column and the indexes each kind needs are written by the migrations, so
// this only reads which is there. A store that shares a pool may run as a role
// that does not own those tables.
func (s *Store) ready(ctx context.Context) error {
	method, err := s.readTextShape(ctx)
	if err != nil {
		return err
	}
	s.textSearchMethod = method
	return nil
}

// OpenPool returns a store over a pool that the application already holds. It
// is [New] over [NewPgxDatabase].
func OpenPool(ctx context.Context, pool *pgxpool.Pool, opts ...Option) (*Store, error) {
	if pool == nil {
		return nil, errors.New("mnemonic: no pool, want one")
	}
	return New(ctx, NewPgxDatabase(pool), opts...)
}

// New returns a store over a database the application already holds.
//
// The store reads and writes through it, never closes it, and does not change
// the settings of a session on it. Every connection it is given must be able to
// find the store's tables, so put their schema on the search path of the pool or
// of the connection string it was opened with.
//
// It does not run migrations. Call [Migrate] yourself, with a connection string
// whose search path names that schema.
//
// Give a [Database] whose Begin returns a transaction the application already
// opened, and the store's writes commit with the application's.
func New(ctx context.Context, db Database, opts ...Option) (*Store, error) {
	if db == nil {
		return nil, errors.New("mnemonic: no database, want one")
	}
	o := defaultOptions()
	for _, opt := range opts {
		opt(&o)
	}
	s := newStore(db, &o)
	if err := s.checkExtensions(ctx); err != nil {
		return nil, err
	}
	if err := s.ready(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

// newStore builds the handle that the ways of opening share.
func newStore(db Database, o *options) *Store {
	return &Store{
		db:          db,
		queryTerms:  o.queryTerms,
		commonTerm:  o.commonTerm,
		commonFloor: o.commonFloor,
		linkWeight:  o.linkWeight,
	}
}

// defaultOptions are what a store opens with when an application names nothing.
func defaultOptions() options {
	return options{
		poolSize:         DefaultPoolSize,
		queryTerms:       DefaultQueryTerms,
		commonTerm:       DefaultCommonTerm,
		commonFloor:      commonTermFloor,
		entityFloor:      DefaultEntityFloor,
		migrate:          true,
		linkWeight:       DefaultLinkWeight,
		textSearchMethod: FTS,
	}
}

// Close releases the connections of the store. A store over a database the
// application gave leaves that open.
func (s *Store) Close() error {
	if s.close != nil {
		s.close()
	}
	return nil
}

// Migrate brings the schema of the database that url names up to date. [Open]
// calls it, and an application that opens with [WithoutMigrations] calls it
// from wherever it keeps its schema.
//
// The extensions of [RequiredExtensions] are there already, or this fails on
// the first statement that uses one. It creates none of them, because CREATE
// EXTENSION needs privileges a deployment gives to a person rather than to the
// role migrations run as. [Open] names any that are missing before it
// migrates.
//
// The tables go in the first schema of the connection's search path, and names
// they use are resolved in the schemas after it. So a connection string that
// puts the tables elsewhere must also name the schemas of the extensions, and
// the connections the store runs on must reach that schema too.
func Migrate(ctx context.Context, url string, opts ...Option) error {
	db, err := sql.Open("pgx", url)
	if err != nil {
		return fmt.Errorf("open postgres for migration: %w", err)
	}
	defer db.Close()
	return MigrateDB(ctx, db, opts...)
}

// MigrateDB does the same over a handle the application opened, and leaves it
// open.
//
// Use it when the credentials are not in a connection string — for example when
// each connection signs in with a fresh token, which [Migrate] cannot do.
//
// The tables go in the first schema of the handle's search path, so open the
// handle with the schema you want them in, and make sure the connections the
// store runs on reach that schema.
func MigrateDB(ctx context.Context, db *sql.DB, opts ...Option) error {
	o := defaultOptions()
	for _, opt := range opts {
		opt(&o)
	}
	dir, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return fmt.Errorf("read migrations: %w", err)
	}
	p, err := goose.NewProvider(goose.DialectPostgres, db, dir)
	if err != nil {
		return fmt.Errorf("prepare migrations: %w", err)
	}
	if _, err := p.Up(ctx); err != nil {
		return fmt.Errorf("run migrations: %w", err)
	}
	// Each kind of word search needs a column and indexes over it, and so does
	// a vector index. Only the owner of a table can write those, so they are
	// written here rather than when a store opens.
	if err := shape(ctx, db, &o); err != nil {
		return err
	}
	return migrateVectorIndexes(ctx, db, o.vectorIndex)
}

// stdlib registers the database/sql driver that the migrations run on.
var _ = stdlib.GetDefaultDriver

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
//
// The [Database] decides what Begin returns. When it returns a transaction the
// application already opened, the commit here does nothing: that transaction
// belongs to whoever opened it, and so does the choice to keep what fn wrote.
func (s *Store) run(ctx context.Context, p store.Partition, readOnly bool, fn func(context.Context, *conn) error) (err error) {
	tx, err := s.db.Begin(ctx, &modelg.TxOpts{ReadOnly: readOnly})
	if err != nil {
		return fmt.Errorf("begin: %w", err)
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
	if err = fn(ctx, s.connOn(tx, p)); err != nil {
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	committed = true
	return nil
}

// connOn is the handle that one transaction of one partition runs on.
func (s *Store) connOn(tx modelg.Tx, p store.Partition) *conn {
	c := &conn{
		tx: tx, db: s.db, partition: p,
		queryTerms: s.queryTerms, commonTerm: s.commonTerm, commonFloor: s.commonFloor,
		textSearchMethod: s.textSearchMethod, linkWeight: s.linkWeight,
	}
	c.q = newQueries(c)
	return c
}

// A conn is the handle one transaction runs on. It adapts a [modelg.Tx] to a
// [modelg.DB], because generated queries take the second and modelg supplies
// no bridge between them.
type conn struct {
	tx modelg.Tx
	db modelg.DB

	partition store.Partition
	q         queries

	// queryTerms is how many words of a query the search over words keeps, and
	// commonTerm is the share of the records a word is in before it is left
	// out. commonFloor is how many records the index holds before a word is
	// left out for being common.
	queryTerms  int
	commonTerm  float64
	commonFloor int

	// textSearchMethod is the way the store searches the words of a query, and
	// linkWeight is what the links of a record are worth against its words
	// where that way weighs the two.
	textSearchMethod TextSearchMethod
	linkWeight       float64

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

func newQueries(c *conn) queries {
	return queries{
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

// utc is a time as the store gives it out: the moment in UTC.
//
// The driver reads a time into the local zone of the process. The moment is the
// same either way, and every time this store holds is UTC, so every time a read
// returns is put back in UTC.
func utc(t time.Time) time.Time { return t.UTC() }

// stamp is a time as the store keeps it: the moment in UTC.
//
// PostgreSQL holds a timestamp to the microsecond, so a time reads back
// truncated to that. A time that is not known is the zero time, which is the
// first moment there is and reads back as the zero time.
func stamp(t time.Time) time.Time {
	return t.UTC()
}

// isUnique reports whether an error is a unique index that a write broke. A
// caller names the one index the write it made can break, and turns it into the
// error that mnemonic states for it.
func isUnique(err error) bool {
	var held *modelg.UniqueConstraintError
	return errors.As(err, &held)
}

// Reset empties a store: every record of every partition, the partitions
// themselves, the queue, the periodic work and the jobs that were abandoned.
// The schema stays as it is, and the identities start again from the first.
//
// It is what a test or a benchmark calls between two runs, where a store over a
// file would be deleted and opened again. An application does not call it: it
// takes away everything the store holds.
func Reset(ctx context.Context, url string) error {
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		return fmt.Errorf("open the store to empty it: %w", err)
	}
	defer conn.Close(context.WithoutCancel(ctx))

	// The tables of the store, which are the ones that are a division of no
	// other: a division is emptied with the table it belongs to. The table that
	// records the migrations stays, because the schema stays.
	rows, err := conn.Query(ctx, `
		SELECT c.relname FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = current_schema() AND c.relkind IN ('r', 'p')
		  AND c.relname <> 'goose_db_version'
		  AND NOT EXISTS (SELECT 1 FROM pg_inherits WHERE inhrelid = c.oid)
		ORDER BY c.relname`)
	if err != nil {
		return fmt.Errorf("read the tables of the store: %w", err)
	}
	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return fmt.Errorf("read the tables of the store: %w", err)
		}
		tables = append(tables, name)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read the tables of the store: %w", err)
	}
	if len(tables) == 0 {
		return nil
	}
	if _, err := conn.Exec(ctx,
		"TRUNCATE "+strings.Join(tables, ", ")+" RESTART IDENTITY CASCADE"); err != nil {
		return fmt.Errorf("empty the store: %w", err)
	}
	return nil
}
