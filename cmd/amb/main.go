// Command amb runs mnemonic behind the Agent Memory Benchmark.
//
// AMB is at https://github.com/vectorize-io/agent-memory-benchmark. It drives a
// memory system from Python: it ingests the documents of a dataset, asks a
// question of each, and scores what comes back. This command is the other half
// of that. It reads operations as JSON on its input and writes the answers as
// JSON on its output, one object to a line, so the benchmark runs one process
// for a whole dataset instead of one for each call.
//
//	amb serve                    read operations until the input ends
//	amb ingest -db x.db -unit u  ingest the JSON documents on the input
//	amb recall -db x.db -unit u "a question"
//
// The -db of a run is a file that SQLite opens, or a PostgreSQL connection
// string such as postgres://user:password@host:5432/memory. A run over
// PostgreSQL that embeds asks the store for an index over the vectors of the
// width it embeds at.
//
// The operations are open, ingest, recall, stats and close. Package serve.go
// states what each one takes and returns.
//
// An ingest waits for the work it queued and then consolidates the facts of
// that ingest into observations, so a recall that follows it reads the whole
// of what the documents said. Consolidation runs one time for an ingest and
// not one time for each document.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/partite-ai/mnemonic"
	"github.com/partite-ai/mnemonic/provider/anthropic"
	"github.com/partite-ai/mnemonic/provider/backoff"
	"github.com/partite-ai/mnemonic/provider/embedding"
	"github.com/partite-ai/mnemonic/provider/model"
	"github.com/partite-ai/mnemonic/provider/openai"
	"github.com/partite-ai/mnemonic/store"
	"github.com/partite-ai/mnemonic/store/postgres"
	"github.com/partite-ai/mnemonic/store/sqlite"
)

// options are what the process is configured with. Every one of them has an
// environment variable behind it, because the benchmark starts this process
// from Python and sets the environment rather than the command line.
type options struct {
	// db is the database file. The open operation replaces it, so a process
	// started with no database still serves.
	db string

	// budget is the token budget of a recall that names none, and k is the
	// largest number of records a recall returns.
	budget int
	k      int

	// similar is how near a record must be to a query to enter the scoring of
	// a recall.
	similar float64

	// types are the kinds of record a recall searches: chunk, fact,
	// observation, conclusion, or several separated by commas. An empty types
	// searches every kind.
	types string

	// withoutWork builds an engine that takes no work. A command that only
	// reads, or writes the store directly, sets it: an engine that took work
	// would claim the queued jobs of every partition in the database, send
	// their requests, and drop the answers when the process exits.
	withoutWork bool

	// poolSize is how many connections a PostgreSQL store opens. Zero leaves
	// the number the store itself chooses. It has no meaning for SQLite.
	poolSize int

	// pgTextSearch asks a PostgreSQL store to search words with the
	// pg_textsearch extension, which ranks with BM25, rather than with
	// PostgreSQL's built-in full-text search. It needs a server started with
	// that extension, and it has no meaning for SQLite.
	pgTextSearch bool

	// workers is how many pieces of background work run at a time, and drain
	// is how long an ingest waits for that work.
	workers int
	drain   time.Duration

	// The embedder. It is left out when no key and no address are given, and
	// a recall then finds a record by its words alone.
	embedModel string
	embedURL   string
	embedDims  int
	// embedModelDims is the size the model produces when it is not asked for
	// one. Mnemonic reads the format of an embedder before it calls it, so one
	// of the two sizes is always set.
	embedModelDims int
	embedBatch     int
	openAIKey      string

	// The extractor. It is left out when no model is named, and the store then
	// holds no facts. The provider is anthropic or openai.
	extractProvider string
	extractModel    string
	extractURL      string
	anthropicKey    string
	agent           string

	// recorder writes the request a call would have made and sends nothing. It
	// is nil for every run that calls a model.
	recorder http.RoundTripper

	// The consolidator, which folds the facts of an ingest into observations.
	// Each of these defaults to the extraction setting beside it, so a run that
	// extracts also consolidates, with one model and one key.
	//
	// consolidateBatch is how many facts one call reads, and
	// consolidateBudget is what the variable part of that call may come to. A
	// batch stops at whichever it reaches first.
	consolidateProvider string
	consolidateModel    string
	consolidateURL      string
	consolidateEffort   string
	consolidateBatch    int
	consolidateBudget   int

	// consolidateWidth is how many batches of one group run at once. A width
	// of one is the serial pass.
	consolidateWidth int

	// consolidateCreation is how many facts one call of the pass that opens
	// observations reads.
	consolidateCreation int

	// consolidate states whether an ingest consolidates the facts it produced
	// before it answers.
	//
	// It follows the kinds of record a recall searches: a run that reads facts
	// alone never returns an observation, so it does not pay for one. A run
	// that states MNEMONIC_CONSOLIDATE gets what it states. A run with no
	// consolidation model does none whatever it says.
	consolidate bool

	// effort is how much the extraction model thinks before it answers. An
	// empty effort leaves the service to its own default.
	effort string

	// cacheBreak marks the end of the instructions as what the service caches
	// up to. It needs a model that takes the mark, which is GPT-5.6 and later.
	cacheBreak bool

	// splitBudget is what an observation may grow by, in tokens, before
	// mnemonic asks whether it can be split.
	splitBudget int

	// requestTimeout is how long one call to a model service may take before
	// it is given up on. A call that hangs holds a worker, and a run has as
	// many workers as it has, so one that never returns takes a worker out of
	// the run for good.
	requestTimeout time.Duration

	// chunk is the number of characters a chunk stays under.
	chunk int

	// The stretch of a conversation that one extraction call reads.
	window       int
	windowTokens int

	// timelines asks every recall for the events under each observation it
	// returns. They count against the budget with the text of the observation,
	// and a recall that reads them returns none of the facts they state.
	timelines bool

	// explain asks every recall for the account of what it did.
	explain bool

	// verbose writes what each operation did to the error output, which the
	// benchmark shows as the log of the run.
	verbose bool

	// traceFile is where a consolidate command writes what every batch did:
	// the records of the call, the message, the answer of the model, and the
	// writes that answer became. It is empty for a run that traces nothing.
	traceFile string
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "amb:", err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) < 2 {
		usage()
		return nil
	}
	command := os.Args[1]
	flags := flag.NewFlagSet(command, flag.ExitOnError)

	var o options
	flags.StringVar(&o.db, "db", env("MNEMONIC_DB", ""),
		"the database: a PostgreSQL connection string, or a file that SQLite opens")
	flags.IntVar(&o.budget, "budget", envInt("MNEMONIC_BUDGET", 4000),
		"the token budget of a recall that names none")
	flags.IntVar(&o.k, "k", envInt("MNEMONIC_K", 20),
		"the largest number of records a recall returns")
	flags.Float64Var(&o.similar, "min-similarity",
		envFloat("MNEMONIC_MIN_SIMILARITY", mnemonic.DefaultMinSimilarity),
		"how near a record must be to a query, in cosine similarity, to be scored")
	flags.StringVar(&o.types, "types", env("MNEMONIC_TYPES", "fact,observation"),
		"the kinds of record to search, separated by commas: chunk, fact, observation, conclusion")
	flags.IntVar(&o.poolSize, "pool-size", envInt("MNEMONIC_POOL_SIZE", 0),
		"how many connections a PostgreSQL store opens, or 0 for its own default")
	flags.BoolVar(&o.pgTextSearch, "pg-textsearch", envInt("MNEMONIC_PG_TEXTSEARCH", 0) != 0,
		"search words with the pg_textsearch extension, which ranks with BM25")
	flags.IntVar(&o.workers, "workers", envInt("MNEMONIC_WORKERS", mnemonic.DefaultWorkers),
		"how many pieces of background work to run at a time")
	flags.DurationVar(&o.drain, "drain", envDuration("MNEMONIC_DRAIN", 30*time.Minute),
		"how long an ingest waits for the work it queued")
	flags.StringVar(&o.embedModel, "embed-model", env("MNEMONIC_EMBED_MODEL", "text-embedding-3-small"),
		"the embedding model")
	flags.StringVar(&o.embedURL, "embed-url", env("MNEMONIC_EMBED_URL", ""),
		"the address of the embedding API, if not OpenAI")
	flags.IntVar(&o.embedDims, "embed-dimensions", envInt("MNEMONIC_EMBED_DIMENSIONS", 0),
		"the size to ask the embedding model for, if it takes one")
	flags.IntVar(&o.embedModelDims, "embed-model-dimensions",
		envInt("MNEMONIC_EMBED_MODEL_DIMENSIONS", 1536),
		"the size the embedding model produces, for a model that takes no size")
	flags.IntVar(&o.embedBatch, "embed-batch", envInt("MNEMONIC_EMBED_BATCH", mnemonic.DefaultEmbedBatch),
		"the largest number of texts to send in one embedding request")
	flags.StringVar(&o.openAIKey, "api-key", os.Getenv("OPENAI_API_KEY"),
		"the key for the OpenAI API, which defaults to OPENAI_API_KEY")
	flags.StringVar(&o.extractProvider, "extract-provider", env("MNEMONIC_EXTRACT_PROVIDER", "anthropic"),
		"which API extraction calls: anthropic or openai")
	flags.StringVar(&o.extractModel, "extract-model", env("MNEMONIC_EXTRACT_MODEL", ""),
		"the model that reads chunks into facts; extraction runs only when this is set")
	flags.StringVar(&o.extractURL, "extract-url", env("MNEMONIC_EXTRACT_URL", ""),
		"the address of the extraction API, if not the provider's own")
	flags.StringVar(&o.anthropicKey, "anthropic-key", os.Getenv("ANTHROPIC_API_KEY"),
		"the key for the Anthropic API, which defaults to ANTHROPIC_API_KEY")
	flags.StringVar(&o.effort, "reasoning-effort", env("MNEMONIC_REASONING_EFFORT", ""),
		"how much the extraction model thinks before it answers: none, low, medium, high")
	flags.BoolVar(&o.cacheBreak, "cache-breakpoint", os.Getenv("MNEMONIC_CACHE_BREAKPOINT") != "",
		"mark the end of the extraction instructions for the cache; needs GPT-5.6 or later")
	flags.StringVar(&o.consolidateProvider, "consolidate-provider",
		env("MNEMONIC_CONSOLIDATE_PROVIDER", ""),
		"which API consolidation calls: anthropic or openai; it defaults to -extract-provider")
	flags.StringVar(&o.consolidateModel, "consolidate-model",
		env("MNEMONIC_CONSOLIDATE_MODEL", ""),
		"the model that folds facts into observations; it defaults to -extract-model")
	flags.StringVar(&o.consolidateURL, "consolidate-url", env("MNEMONIC_CONSOLIDATE_URL", ""),
		"the address of the consolidation API, if not the provider's own; it defaults to -extract-url")
	flags.StringVar(&o.consolidateEffort, "consolidate-reasoning-effort",
		env("MNEMONIC_CONSOLIDATE_REASONING_EFFORT", ""),
		"how hard the model that folds facts into observations thinks; it defaults "+
			"to -reasoning-effort")
	flags.IntVar(&o.consolidateBatch, "consolidate-batch",
		envInt("MNEMONIC_CONSOLIDATE_BATCH", mnemonic.DefaultConsolidationBatch),
		"how many facts one consolidation call reads at most")
	flags.IntVar(&o.consolidateWidth, "consolidate-width",
		envInt("MNEMONIC_CONSOLIDATE_WIDTH", 1),
		"how many consolidation batches of one group run at once; one is the serial pass")
	flags.IntVar(&o.consolidateCreation, "consolidate-creation",
		envInt("MNEMONIC_CONSOLIDATE_CREATION", mnemonic.DefaultCreationBatch),
		"how many facts one call that opens observations reads")
	flags.IntVar(&o.consolidateBudget, "consolidate-budget",
		envInt("MNEMONIC_CONSOLIDATE_BUDGET", mnemonic.DefaultConsolidationBudget),
		"what one consolidation call may come to in tokens: its facts, the "+
			"observations they belong to, and the facts under those observations")
	flags.DurationVar(&o.requestTimeout, "request-timeout",
		envDuration("MNEMONIC_REQUEST_TIMEOUT", 2*time.Minute),
		"how long one call to a model service may take; zero waits for ever")
	flags.IntVar(&o.splitBudget, "split-budget",
		envInt("MNEMONIC_SPLIT_BUDGET", mnemonic.DefaultSplitBudget),
		"what an observation may grow by in tokens before mnemonic asks whether "+
			"it can be split; zero asks for no split")
	flags.BoolVar(&o.timelines, "timelines",
		env("MNEMONIC_TIMELINES", "1") != "0",
		"ask each recall for the events under every observation it returns; "+
			"they count against the budget and the facts they state are left out")
	flags.BoolVar(&o.consolidate, "consolidate",
		env("MNEMONIC_CONSOLIDATE", "1") != "0",
		"fold the facts of an ingest into observations before the ingest answers; "+
			"it defaults to whether -types searches observations")
	flags.StringVar(&o.agent, "agent", env("MNEMONIC_AGENT", ""),
		"the name of the agent whose memory this is")
	flags.IntVar(&o.chunk, "chunk", envInt("MNEMONIC_CHUNK", 0),
		"the number of characters a chunk stays under, or zero for the default")
	byDefault := mnemonic.DefaultExtractionChunkWindow()
	flags.IntVar(&o.window, "window", envInt("MNEMONIC_WINDOW", byDefault.Size),
		"how many turns one extraction call reads, counting the turn it is reading")
	flags.IntVar(&o.windowTokens, "window-tokens",
		envInt("MNEMONIC_WINDOW_TOKENS", byDefault.Tokens),
		"what the chunks before the one being read may cost")
	flags.BoolVar(&o.explain, "explain", os.Getenv("MNEMONIC_EXPLAIN") != "",
		"say what each recall did, as a tree of spans")
	flags.BoolVar(&o.verbose, "v", os.Getenv("MNEMONIC_VERBOSE") != "",
		"write what each operation did to the error output")
	flags.StringVar(&o.traceFile, "trace-file", env("MNEMONIC_TRACE_FILE", ""),
		"where a consolidate command writes what each batch read, was told and wrote, "+
			"one JSON object to a line")

	var unit string
	switch command {
	case "ingest", "recall", "stats", "consolidate", "clear", "extract":
		flags.StringVar(&unit, "unit", "default", "the partition to work in")
	}
	var trial extractArg
	if command == "extract" {
		flags.Int64Var(&trial.Chunk, "of-chunk", 0,
			"the chunk whose batch to read; the batch is the one a planner would pack around it")
		flags.IntVar(&trial.Chunks, "batch-chunks",
			envInt("MNEMONIC_EXTRACT_BATCH_CHUNKS", mnemonic.DefaultExtractionBatchChunks),
			"how many chunks one call reads at most")
		flags.IntVar(&trial.Tokens, "batch-tokens",
			envInt("MNEMONIC_EXTRACT_BATCH_TOKENS", mnemonic.DefaultExtractionBatchTokens),
			"what the text of one call comes to at most")
		flags.BoolVar(&trial.Prompt, "prompt", false,
			"write the instructions and the input that were sent")
		flags.BoolVar(&trial.Raw, "raw", false,
			"write the answer as the service returned it, rather than a table")
		flags.BoolVar(&trial.Dry, "dry-run", false,
			"write the request that would have been sent, and send nothing")
		flags.IntVar(&trial.Width, "width", envInt("COLUMNS", 100),
			"how wide to write the tables")
		flags.BoolVar(&trial.Text, "fact-text-only", false,
			"write the text of each fact and nothing else, one to a line")
	}
	words, err := parse(flags, os.Args[2:])
	if err != nil {
		return err
	}

	// A recall that returns no observation has no use for one, so an ingest
	// that reads facts alone does not consolidate. A run that states the
	// setting gets what it states.
	if !stated(flags, "consolidate", "MNEMONIC_CONSOLIDATE") {
		o.consolidate = searchesObservations(o.types)
	}

	// Consolidation reads the same content as extraction, so its settings
	// follow the extraction settings unless a run states its own.
	if o.consolidateProvider == "" {
		o.consolidateProvider = o.extractProvider
	}
	if o.consolidateModel == "" {
		o.consolidateModel = o.extractModel
	}
	if o.consolidateURL == "" {
		o.consolidateURL = o.extractURL
	}
	if !stated(flags, "consolidate-reasoning-effort", "MNEMONIC_CONSOLIDATE_REASONING_EFFORT") {
		o.consolidateEffort = o.effort
	}

	ctx := context.Background()
	switch command {
	case "serve":
		return serve(ctx, o, os.Stdin, os.Stdout)
	case "ingest", "recall", "stats", "consolidate", "clear":
		return once(ctx, o, command, unit, strings.Join(words, " "))
	case "extract":
		if trial.Chunk == 0 {
			return fmt.Errorf("no chunk to read: state one with -of-chunk")
		}
		trial.Unit, trial.Window, trial.WindowTokens = unit, o.window, o.windowTokens
		return tryExtraction(ctx, o, trial)
	default:
		usage()
		return fmt.Errorf("no command %q", command)
	}
}

// parse reads the flags of a command and returns everything that is not one.
//
// The flag package stops at the first word that is not a flag, so this keeps
// going and gathers the words up.
func parse(flags *flag.FlagSet, args []string) ([]string, error) {
	var words []string
	for {
		if err := flags.Parse(args); err != nil {
			return nil, err
		}
		if flags.NArg() == 0 {
			return words, nil
		}
		words = append(words, flags.Arg(0))
		args = flags.Args()[1:]
	}
}

func usage() {
	fmt.Println(`amb runs mnemonic behind the Agent Memory Benchmark.

  amb serve                                 read operations as JSON, one to a line
  amb ingest -db x.db -unit u               ingest the JSON documents on the input
  amb recall -db x.db -unit u "a question"  read the store back
  amb stats  -db x.db                       say what the store holds
  amb consolidate -db x.db -unit u          fold the pending facts into observations
  amb clear  -db x.db -unit u               remove the observations and make the facts pending
  amb extract -db x.db -unit u -of-chunk 264  read one batch of chunks into facts and write them

The -db of a run is a file that SQLite opens, or a PostgreSQL connection string:

  amb stats -db postgres://user:password@localhost:5432/memory

Every flag has an environment variable behind it, named MNEMONIC_ and the flag
in capitals. Run any command with -h for the flags.`)
}

// env returns an environment variable, or a default when it holds nothing.
func env(name, byDefault string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return byDefault
}

// envInt returns an environment variable as a number, or a default when it
// holds nothing or holds something that is not one.
func envInt(name string, byDefault int) int {
	if v, err := strconv.Atoi(os.Getenv(name)); err == nil {
		return v
	}
	return byDefault
}

// envFloat returns an environment variable as a number, or a default when it
// holds nothing or holds something that is not one.
func envFloat(name string, byDefault float64) float64 {
	if v, err := strconv.ParseFloat(os.Getenv(name), 64); err == nil {
		return v
	}
	return byDefault
}

// envDuration returns an environment variable as a duration, or a default when
// it holds nothing or holds something that is not one.
func envDuration(name string, byDefault time.Duration) time.Duration {
	if v, err := time.ParseDuration(os.Getenv(name)); err == nil {
		return v
	}
	return byDefault
}

// recordTypes reads the -types flag into the kinds of record a recall
// searches. An empty string searches every kind.
func recordTypes(s string) ([]mnemonic.RecordType, error) {
	var out []mnemonic.RecordType
	for _, name := range strings.Split(s, ",") {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		switch mnemonic.RecordType(name) {
		case mnemonic.RecordChunk, mnemonic.RecordFact, mnemonic.RecordObservation:
			out = append(out, mnemonic.RecordType(name))
		default:
			return nil, fmt.Errorf("no record type %q, want chunk, fact, observation or conclusion", name)
		}
	}
	return out, nil
}

// searchesObservations reports whether a recall of these types returns an
// observation. An empty types searches every kind.
func searchesObservations(types string) bool {
	if strings.TrimSpace(types) == "" {
		return true
	}
	for _, name := range strings.Split(types, ",") {
		if mnemonic.RecordType(strings.TrimSpace(name)) == mnemonic.RecordObservation {
			return true
		}
	}
	return false
}

// stated reports whether a setting was given on the command line or in the
// environment. It is what tells a value the caller chose from one that a
// default supplied, which a boolean flag cannot say on its own.
func stated(flags *flag.FlagSet, name, variable string) bool {
	if os.Getenv(variable) != "" {
		return true
	}
	given := false
	flags.Visit(func(f *flag.Flag) {
		if f.Name == name {
			given = true
		}
	})
	return given
}

// A database is a store that amb opened. amb runs over either of the two
// stores, and it reads them both through this.
type database interface {
	store.Store

	// Close releases what the store holds.
	Close() error
}

// postgres reports whether a database is named by a connection string rather
// than by a file. Anything else is a file that the SQLite store opens.
func postgresDB(db string) bool {
	return strings.HasPrefix(db, "postgres://") || strings.HasPrefix(db, "postgresql://")
}

// shownDB is the database as an error and a log are allowed to show it.
//
// A PostgreSQL connection string holds a password. The output of a run is read
// by a person and kept by the benchmark, so the password is replaced. A
// connection string that no parse reads is shown as the scheme, because what
// follows it is the part that holds the password.
func shownDB(db string) string {
	if !postgresDB(db) {
		return db
	}
	u, err := url.Parse(db)
	if err != nil {
		return "postgres://"
	}
	if _, set := u.User.Password(); set {
		u.User = url.UserPassword(u.User.Username(), "xxxxx")
	}
	return u.String()
}

// open returns a store over a database and an engine that takes work.
//
// The database is a PostgreSQL connection string, or a file that the SQLite
// store opens.
//
// The engine runs the embedding and the extraction that ingest queues, so the
// process that ingests is the process that distills.
func open(ctx context.Context, o options) (database, *mnemonic.Engine, error) {
	if o.db == "" {
		return nil, nil, errors.New("no database: pass -db, or send an open operation")
	}
	s, err := openStore(ctx, o)
	if err != nil {
		return nil, nil, err
	}
	e, err := engineOver(s, o)
	if err != nil {
		s.Close()
		return nil, nil, err
	}
	return s, e, nil
}

// openStore opens the store that the database names.
//
// A PostgreSQL store is asked for an index over the vectors of the width this
// run embeds at, so a search by meaning reads that index rather than every
// vector. A run that embeds at no width asks for none, and a width that no
// index covers is no error: the store says so and searches those vectors by
// reading them.
func openStore(ctx context.Context, o options) (database, error) {
	if !postgresDB(o.db) {
		if err := os.MkdirAll(dir(o.db), 0o755); err != nil {
			return nil, err
		}
		return sqlite.Open(ctx, o.db)
	}
	var opts []postgres.Option
	if width := o.embedWidth(); width > 0 && width <= postgres.MaxIndexedDimensions {
		opts = append(opts, postgres.WithVectorIndex(width))
	}
	// The work of an ingest runs on as many goroutines as there are workers,
	// and each holds a connection while it reads or writes, so a pool smaller
	// than that makes them wait on each other rather than on the database.
	if o.poolSize > 0 {
		opts = append(opts, postgres.WithPoolSize(o.poolSize))
	}
	if o.pgTextSearch {
		opts = append(opts, postgres.WithPgTextSearch())
	}
	return postgres.Open(ctx, o.db, opts...)
}

// embedWidth is the number of dimensions that this run embeds at, and zero
// where it embeds nothing.
//
// A model that is asked for a size answers with it, so the size the model
// produces is read only where nothing asked for one.
func (o options) embedWidth() int {
	if o.openAIKey == "" && o.embedURL == "" {
		return 0
	}
	if o.embedDims > 0 {
		return o.embedDims
	}
	return o.embedModelDims
}

// engineOver returns an engine over a store that is already open.
func engineOver(s database, o options) (*mnemonic.Engine, error) {
	opts := []mnemonic.Option{
		mnemonic.WithWorkers(o.workers),
		mnemonic.WithWorkFailurePolicy(reportFailure(o.verbose)),
		// A run of amb drives its own work: an ingest packs what it wrote and
		// waits for it, and consolidation runs when the operator asks. The
		// schedules of an engine would plan the same work on a clock, which a
		// run that reports what one ingest produced cannot read.
		mnemonic.WithoutSweeps(),
	}
	if em, err := embedder(o); err != nil {
		return nil, err
	} else if em != nil {
		opts = append(opts, mnemonic.WithEmbedder(em), mnemonic.WithEmbedBatch(o.embedBatch))
	}
	x, err := extractionModel(o)
	if err != nil {
		return nil, err
	}
	c, err := consolidationModel(o)
	if err != nil {
		return nil, err
	}
	if x != nil || c != nil {
		opts = append(opts, mnemonic.WithModelProvider(byJob{extract: x, consolidate: c}))
	}
	if c != nil {
		opts = append(opts,
			mnemonic.WithConsolidationBatch(o.consolidateBatch),
			mnemonic.WithConsolidationWaves(o.consolidateWidth),
			mnemonic.WithCreationBatch(o.consolidateCreation),
			mnemonic.WithConsolidationBudget(o.consolidateBudget),
			mnemonic.WithSplitBudget(o.splitBudget))
	}
	if o.agent != "" {
		opts = append(opts, mnemonic.WithAgentName(o.agent))
	}
	if o.chunk > 0 {
		opts = append(opts, mnemonic.WithChunkBudget(o.chunk), mnemonic.WithStructuredBudget(o.chunk))
	}
	opts = append(opts, mnemonic.WithExtractionChunkWindow(mnemonic.ExtractionChunkWindow{
		Size:   o.window,
		Tokens: o.windowTokens,
	}))
	if o.withoutWork {
		opts = append(opts, mnemonic.WithoutWork())
	}
	return mnemonic.New(s, opts...)
}

// embedder returns the embedder to use, and nothing when no key and no address
// were given.
func embedder(o options) (embedding.Embedder, error) {
	if o.openAIKey == "" && o.embedURL == "" {
		return nil, nil
	}
	cfg := openai.EmbedderConfig{
		Model:      o.embedModel,
		Dimensions: o.embedDims,
		APIKey:     o.openAIKey,
		BaseURL:    o.embedURL,
		HTTPClient: o.httpClient(),
	}
	// A model that is asked for a size answers with it, so the size the model
	// produces is read only when nothing asked for one.
	if cfg.Dimensions == 0 {
		cfg.ModelDimensions = o.embedModelDims
	}
	em, err := openai.NewEmbedder(cfg)
	if err != nil {
		return nil, err
	}
	// The batcher keeps several requests in flight, so one limit of the
	// service would be met by each of them.
	return backoff.Embedder(em), nil
}

// httpClient returns the client that carries the calls of this run, and nothing
// when the run set no timeout.
//
// Neither the OpenAI nor the Anthropic client sets a timeout of its own, and
// the client they fall back to has none either, so a call that the service
// never answers holds its worker until the process ends.
func (o options) httpClient() *http.Client {
	if o.recorder != nil {
		// A run that only wants to see the request writes it here and sends
		// nothing, so what it shows is what the provider builds and not a
		// second copy of it.
		return &http.Client{Transport: o.recorder}
	}
	if o.requestTimeout <= 0 {
		return nil
	}
	return &http.Client{Timeout: o.requestTimeout}
}

// byJob answers each kind of work with the model that the flags of the run
// named for it. The benchmark configures its models on the command line and
// writes no model id on a scope, so the selection it reads is the job.
type byJob struct {
	extract     model.Model
	consolidate model.Model
}

func (b byJob) Model(_ context.Context, s model.Selection) (model.Model, error) {
	if s.UsageType == model.UsageTypeConsolidation {
		return b.consolidate, nil
	}
	return b.extract, nil
}

// extractionModel returns the model that reads chunks into facts, and nothing
// when no model is named.
func extractionModel(o options) (model.Model, error) {
	if o.extractModel == "" {
		return nil, nil
	}
	return newModel(o, o.extractProvider, o.extractModel, o.extractURL, o.effort)
}

// consolidationModel returns the model that folds facts into observations, and
// nothing when no model is named.
//
// An ingest folds the facts it produced into observations before it answers, so
// this is what decides whether a run holds observations at all.
func consolidationModel(o options) (model.Model, error) {
	if o.consolidateModel == "" {
		return nil, nil
	}
	return newModel(o, o.consolidateProvider, o.consolidateModel,
		o.consolidateURL, o.consolidateEffort)
}

// newModel returns a model of one provider, under the layer that waits out a
// service that is busy.
//
// The retry of each SDK is off, so one layer does the waiting: the SDK waits
// for the time a rate limit names and puts no ceiling on it, and a run that
// meets a long limit would hold every worker rather than report it. A fault
// that is not a limit is answered by the queue, which returns the work and
// holds it back.
func newModel(o options, which, name, url, effort string) (model.Model, error) {
	m, err := newProviderModel(o, which, name, url, effort)
	if err != nil {
		return nil, err
	}
	return backoff.Model(m), nil
}

// newProviderModel returns the model of one provider as it comes.
func newProviderModel(o options, which, name, url, effort string) (model.Model, error) {
	switch which {
	case "anthropic":
		opts := []anthropic.Option{anthropic.WithMaxRetries(0)}
		if url != "" {
			opts = append(opts, anthropic.WithBaseURL(url))
		}
		if c := o.httpClient(); c != nil {
			opts = append(opts, anthropic.WithHTTPClient(c))
		}
		return anthropic.New(o.anthropicKey, name, opts...)
	case "openai":
		opts := []openai.Option{openai.WithMaxRetries(0)}
		if url != "" {
			opts = append(opts, openai.WithBaseURL(url))
		}
		if c := o.httpClient(); c != nil {
			opts = append(opts, openai.WithHTTPClient(c))
		}
		if o.cacheBreak {
			opts = append(opts, openai.WithCacheBreakpoint())
		}
		if effort != "" {
			opts = append(opts, openai.WithReasoningEffort(effort))
		}
		return openai.New(o.openAIKey, name, opts...)
	default:
		return nil, fmt.Errorf("unknown provider %q, want anthropic or openai", which)
	}
}

// reportFailure is the failure policy of this command.
//
// Work that this process has no provider for waits an hour, so a run without an
// extractor does not turn its queue over for nothing. The drain counts that
// work as parked and stops rather than wait for it.
func reportFailure(verbose bool) mnemonic.WorkFailurePolicy {
	return func(_ context.Context, f mnemonic.WorkFailure) mnemonic.WorkAction {
		if f.Unready {
			return mnemonic.RetryAfter(time.Hour)
		}
		if errors.Is(f.Err, context.Canceled) || errors.Is(f.Err, context.DeadlineExceeded) {
			return mnemonic.RetryAfter(0)
		}
		if verbose {
			fmt.Fprintf(os.Stderr, "amb: %s work failed: %v\n", f.Type, f.Err)
		}
		if f.Refused {
			return mnemonic.AbandonWork()
		}
		return mnemonic.RetryAfter(5 * time.Second)
	}
}

// dir returns the directory of a path, and the current directory for a path
// that names no directory.
func dir(path string) string {
	if i := strings.LastIndex(path, string(os.PathSeparator)); i > 0 {
		return path[:i]
	}
	return "."
}
