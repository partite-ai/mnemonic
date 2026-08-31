package main

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"

	"github.com/partite-ai/mnemonic"
	"github.com/partite-ai/mnemonic/store/postgres"
)

// A request is one line of the input: an operation, a number that names it, and
// the arguments of that operation.
//
// The number comes back on the answer, so the caller can have more than one
// operation in flight. A request that leaves it out is answered with zero.
type request struct {
	ID int64           `json:"id"`
	Op string          `json:"op"`
	Of json.RawMessage `json:"arg"`
}

// A response is one line of the output: the number of the request it answers,
// and either the result or why the operation failed.
type response struct {
	ID     int64  `json:"id"`
	OK     bool   `json:"ok"`
	Error  string `json:"error,omitempty"`
	Result any    `json:"result,omitempty"`
}

// A server holds the store and the engine that the operations run against.
//
// Open and close replace both, so they hold the lock for writing. Every other
// operation holds it for reading, and several of them run at a time: mnemonic
// is safe to call from several goroutines, and a benchmark asks its questions
// in parallel.
type server struct {
	o options

	mu     sync.RWMutex
	store  database
	engine *mnemonic.Engine

	// counts reads the numbers that the drain and the stats report. It is a
	// handle of its own, because those counts belong to no transaction of
	// mnemonic and the store exposes no depth of its queue.
	counts *sql.DB

	// sequence is the last sequence given out in each unit, which orders the
	// documents of a dataset that supplies no order of its own.
	order    sync.Mutex
	sequence map[string]int64

	// out writes the answers. The lock keeps one answer from being written
	// into the middle of another.
	out   *json.Encoder
	write sync.Mutex

	// stop closes when a close operation arrives.
	stop     chan struct{}
	stopOnce sync.Once
}

// serve reads operations from in and writes their answers to out until the
// input ends or a close operation arrives.
//
// The operations are:
//
//	open    {"db":"path","reset":true}
//	        Open a store, and remove the file first when reset is true.
//	ingest  {"unit":"u","documents":[...],"drain":true}
//	        Ingest documents into one partition, and wait for the embedding
//	        and the extraction they queue.
//	recall  {"unit":"u","query":"q","k":10,"budget":4000,"at":"RFC3339"}
//	        Return the records that answer a query, within a token budget.
//	stats   {"unit":"u"}
//	        Say what the store holds and what is left in its queue.
//	close   {}
//	        Close the store and stop.
func serve(ctx context.Context, o options, in io.Reader, out io.Writer) error {
	s := &server{o: o, out: json.NewEncoder(out), stop: make(chan struct{})}
	defer s.shut()

	// A store named on the command line is open before the first operation,
	// so a caller that passes -db needs no open.
	if o.db != "" {
		if err := s.open(ctx, openArg{DB: o.db}); err != nil {
			return err
		}
	}

	lines := bufio.NewScanner(in)
	// A document arrives whole on one line, and a dataset holds long ones.
	lines.Buffer(make([]byte, 0, 64*1024), 64*1024*1024)

	var running sync.WaitGroup
	for lines.Scan() {
		line := lines.Bytes()
		if len(line) == 0 {
			continue
		}
		var r request
		if err := json.Unmarshal(line, &r); err != nil {
			s.answer(response{OK: false, Error: fmt.Sprintf("read the request: %v", err)})
			continue
		}
		// Open, close and ingest each change what the operations after them
		// read, so they wait for what is in flight and then run on this
		// goroutine. A recall changes nothing, and several run at a time.
		if r.Op == "open" || r.Op == "close" || r.Op == "ingest" {
			running.Wait()
			s.handle(ctx, r)
			if r.Op == "close" {
				break
			}
			continue
		}
		running.Add(1)
		go func() {
			defer running.Done()
			s.handle(ctx, r)
		}()
	}
	running.Wait()
	if err := lines.Err(); err != nil {
		return fmt.Errorf("read the input: %w", err)
	}
	return nil
}

// handle runs one operation and writes its answer.
func (s *server) handle(ctx context.Context, r request) {
	result, err := s.dispatch(ctx, r)
	if err != nil {
		s.answer(response{ID: r.ID, OK: false, Error: err.Error()})
		return
	}
	s.answer(response{ID: r.ID, OK: true, Result: result})
}

// dispatch runs the operation of a request and returns what it produced.
func (s *server) dispatch(ctx context.Context, r request) (any, error) {
	switch r.Op {
	case "open":
		var arg openArg
		if err := decode(r.Of, &arg); err != nil {
			return nil, err
		}
		if err := s.open(ctx, arg); err != nil {
			return nil, err
		}
		return map[string]any{"db": shownDB(s.o.db)}, nil

	case "ingest":
		var arg ingestArg
		if err := decode(r.Of, &arg); err != nil {
			return nil, err
		}
		// An ingest holds the lock for writing, so it finishes before any
		// recall that follows it reads. Recalls still run several at a time.
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.ingest(ctx, arg)

	case "recall":
		var arg recallArg
		if err := decode(r.Of, &arg); err != nil {
			return nil, err
		}
		s.mu.RLock()
		defer s.mu.RUnlock()
		return s.recall(ctx, arg)

	case "stats":
		s.mu.RLock()
		defer s.mu.RUnlock()
		return s.stats(ctx)

	case "close":
		s.shut()
		return map[string]any{"closed": true}, nil

	default:
		return nil, fmt.Errorf("no operation %q", r.Op)
	}
}

// An openArg names the database to open.
type openArg struct {
	DB string `json:"db"`

	// Reset removes the file before it opens, so a run starts on an empty
	// store.
	Reset bool `json:"reset"`
}

// open replaces the store and the engine of the server.
func (s *server) open(ctx context.Context, arg openArg) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.close()

	if arg.DB != "" {
		s.o.db = arg.DB
	}
	if arg.Reset {
		if err := reset(ctx, s.o.db); err != nil {
			return err
		}
	}
	st, e, err := open(ctx, s.o)
	if err != nil {
		return err
	}
	counts, err := openCounts(ctx, s.o.db)
	if err != nil {
		e.Close(false)
		st.Close()
		return err
	}
	s.store, s.engine, s.counts = st, e, counts
	s.sequence = nil
	return nil
}

// close closes the store and the engine. The caller holds the lock.
func (s *server) close() {
	if s.counts != nil {
		s.counts.Close()
		s.counts = nil
	}
	if s.engine != nil {
		s.engine.Close(false)
		s.engine = nil
	}
	if s.store != nil {
		s.store.Close()
		s.store = nil
	}
}

// shut closes the store and the engine one time, whichever of the end of the
// input and a close operation comes first.
func (s *server) shut() {
	s.stopOnce.Do(func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.close()
		close(s.stop)
	})
}

// ready returns the engine, and an error when no store is open.
func (s *server) ready() (*mnemonic.Engine, error) {
	if s.engine == nil {
		return nil, errors.New("no store is open: send an open operation first")
	}
	return s.engine, nil
}

// answer writes one response.
func (s *server) answer(r response) {
	s.write.Lock()
	defer s.write.Unlock()
	if err := s.out.Encode(r); err != nil {
		fmt.Fprintln(os.Stderr, "amb: could not write the answer:", err)
	}
}

// logf writes a line to the error output, which the benchmark shows as the log
// of the run. It writes nothing unless -v is set.
func (s *server) logf(format string, args ...any) {
	if s.o.verbose {
		fmt.Fprintf(os.Stderr, "amb: "+format+"\n", args...)
	}
}

// decode reads the arguments of a request, and takes an absent argument as an
// empty one.
func decode(raw json.RawMessage, into any) error {
	if len(raw) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, into); err != nil {
		return fmt.Errorf("read the arguments: %w", err)
	}
	return nil
}

// reset takes away what a database holds, so the run that follows reads a store
// that holds nothing.
//
// A store over a file goes with the file, and the files that SQLite keeps
// beside it. A store in PostgreSQL keeps its schema and gives up its records,
// because the schema is not the run's to remove.
func reset(ctx context.Context, db string) error {
	if db == "" {
		return nil
	}
	if postgresDB(db) {
		return postgres.Reset(ctx, db)
	}
	for _, also := range []string{"", "-wal", "-shm"} {
		switch err := os.Remove(db + also); {
		case err == nil, os.IsNotExist(err):
		default:
			return err
		}
	}
	return nil
}
