package sqlite

import (
	"database/sql"
	"fmt"
	"sync"
)

// A tokenizer splits a query into the terms that an index holds.
//
// It runs the text through an index of its own, built with the tokenizer that
// the real indexes use. A search reads the vocabulary of an index to learn how
// many records hold each word of a query, and the vocabulary holds the terms
// as that tokenizer wrote them: lowered, with the Latin diacritics off, and
// split where a character is neither a letter nor a digit. A query split any
// other way looks up a word the index never wrote, reads as held by no record,
// and is weighed as if it matched nothing.
//
// Letting the tokenizer answer keeps nothing in step by hand. A table of the
// same rules written here would be a copy of what SQLite does, correct until
// the tokenizer or its settings change.
//
// The database is in memory and holds one row at a time. It costs about fifty
// microseconds for each query, against the hundreds of milliseconds that
// turning that query into a vector costs.
type tokenizer struct {
	// mu holds the one row that the database keeps, so two searches do not
	// write it at the same time.
	mu sync.Mutex
	db *sql.DB
}

// tokenizerSetup is the index that the terms come from. It uses the tokenizer
// of the indexes that a search reads, so the terms match.
var tokenizerSetup = []string{
	`CREATE VIRTUAL TABLE query USING fts5(text, tokenize='unicode61')`,
	`CREATE VIRTUAL TABLE query_terms USING fts5vocab(query, 'instance')`,
}

// newTokenizer opens the database that a tokenizer runs on.
func newTokenizer() (*tokenizer, error) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return nil, fmt.Errorf("open the tokenizer: %w", err)
	}
	// One connection, because the index lives in the memory of that
	// connection and another would find no such table.
	db.SetMaxOpenConns(1)
	for _, statement := range tokenizerSetup {
		if _, err := db.Exec(statement); err != nil {
			db.Close()
			return nil, fmt.Errorf("build the tokenizer: %w", err)
		}
	}
	return &tokenizer{db: db}, nil
}

// terms returns the terms of a text, in the order the text holds them and each
// one time.
//
// The order is the offset that the index gives each term, so it is the order
// the words were written in. A search breaks a tie between two words held by
// the same number of records by which came first, and that tie has to break
// the same way every time.
func (t *tokenizer) terms(text string) ([]string, error) {
	if text == "" {
		return nil, nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()

	if _, err := t.db.Exec(`DELETE FROM query`); err != nil {
		return nil, fmt.Errorf("tokenize a query: %w", err)
	}
	if _, err := t.db.Exec(`INSERT INTO query(rowid, text) VALUES (1, ?)`, text); err != nil {
		return nil, fmt.Errorf("tokenize a query: %w", err)
	}
	rows, err := t.db.Query(`SELECT term FROM query_terms ORDER BY offset`)
	if err != nil {
		return nil, fmt.Errorf("tokenize a query: %w", err)
	}
	defer rows.Close()

	var out []string
	seen := make(map[string]bool)
	for rows.Next() {
		var term string
		if err := rows.Scan(&term); err != nil {
			return nil, fmt.Errorf("tokenize a query: %w", err)
		}
		if seen[term] {
			continue
		}
		seen[term] = true
		out = append(out, term)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("tokenize a query: %w", err)
	}
	return out, nil
}

// Close releases the database that the tokenizer runs on.
func (t *tokenizer) Close() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.db.Close()
}
