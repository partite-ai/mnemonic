package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/partite-ai/mnemonic/store/postgres/models"
)

// The indexes that a search by words reads when the store searches with BM25,
// and the columns of the search index that each one covers.
//
// One index covers what a record says and the names of what it links to, and
// the other covers one token for each record it links to. They are apart
// because BM25 scores one expression: a search reads each of them for its own
// best records and weighs the two scores against each other, which is what lets
// a word of the query count for more than a link.
const (
	bodyTextIndex  = models.SQLName(models.BodyTextIndex)
	linksTextIndex = models.SQLName(models.LinksTextIndex)

	// lexemeIndex is the index over the lexemes of a record, which PostgreSQL's
	// built-in full-text search reads. A store that searches with the extension
	// removes it: nothing reads it there, and it costs every write.
	lexemeIndex models.SQLName = "memory_search_terms"

	// lexemeColumn is the column of lexemes that PostgreSQL's built-in
	// full-text search reads, and lexemesOf is what it is computed from. This
	// file is where both are stated: the migration creates the text of a
	// record and leaves what each way of searching needs to the store.
	lexemeColumn models.SQLName = "search"
	lexemesOf    models.SQLName = "setweight(to_tsvector('" + textConfig + "', body), 'A')" +
		" || setweight(to_tsvector('" + textConfig + "', links), 'B')"

	// The text search configurations that the migrations create. The store
	// reads the plain one, and a store searching with pg_textsearch reads the
	// one that drops the English stopwords.
	textConfig        = "mnemonic"
	englishTextConfig = "mnemonic_english"

	// pgTextSearchExtension is the extension that [PgTextSearch] reads.
	pgTextSearchExtension = "pg_textsearch"

	// searchTable is the table the indexes above are built on.
	searchTable = "memory_search"
)

// textIndexMarker is the entity token that stands for every record in the index
// over the links. See [models.TextIndexMarker].
//
// The statements in models/memory_search.sql name the same expression that the
// index is built on. An index is read only where a search names that
// expression, so the two must say the same thing, and
// TestABM25SearchReadsBothIndexes fails where they stop saying it.
const textIndexMarker = models.TextIndexMarker

// RequiredExtensions are the extensions that the schema of a store is built on.
//
// A store creates none of them. CREATE EXTENSION needs privileges over the
// database that a deployment grants to a person rather than to the role a store
// runs as, so an application creates them and [Open] reports the ones that are
// missing.
//
// pgvector holds an embedding and measures the distance between two of them,
// pg_trgm finds the entities whose name is near a name that resolution asks
// about, and unaccent folds the marks off a letter for the text search
// configurations.
//
// pg_textsearch is not one of them. A store reads it where [WithPgTextSearch]
// asks for it and the database has it, and searches with [FTS] where it does
// not.
var RequiredExtensions = []string{"vector", "pg_trgm", "unaccent"}

// checkExtensions returns an error naming the extensions of
// [RequiredExtensions] that the database does not have.
func (s *Store) checkExtensions(ctx context.Context) error {
	var missing models.Names
	err := s.read(ctx, func(ctx context.Context, c *conn) error {
		var err error
		missing, err = c.q.memorySearch.SelectMissingExtensions(ctx, RequiredExtensions)
		return err
	})
	if err != nil {
		return fmt.Errorf("read the extensions of the database: %w", err)
	}
	if len(missing) == 0 {
		return nil
	}
	held := "no " + missing[0]
	if len(missing) > 1 {
		held = "none of " + strings.Join(missing, ", ")
	}
	return fmt.Errorf("the database has %s: an application creates an extension,"+
		" because CREATE EXTENSION needs privileges the role a store runs as is"+
		" rarely granted", held)
}

// A TextSearchMethod is the way a store searches the words of a query. Each one
// reads structures of its own, which the store builds when it opens.
type TextSearchMethod string

const (
	// FTS is the full-text search that PostgreSQL has built in. It reads a
	// column of lexemes and an index over them, and ranks with ts_rank_cd,
	// which weighs no term against another. A search leaves out the words that
	// too great a share of the records hold, which is what takes the place of
	// weighing one term against another.
	FTS TextSearchMethod = "fts"

	// PgTextSearch is the pg_textsearch extension. It reads two BM25 indexes,
	// one over what a record says and one over what it links to, and ranks by
	// how rare a term is, so a record with an uncommon word of the query ranks
	// above one with a common word. A search keeps every term.
	//
	// The server loads the extension at its start, so a store asked for this
	// against a database started without it opens with [FTS] instead.
	PgTextSearch TextSearchMethod = "pg_textsearch"
)

// TextSearchMethod returns the way the store searches the words of a query.
//
// It is [PgTextSearch] where the store was opened with [WithPgTextSearch] and
// the extension is installed, and [FTS] otherwise.
func (s *Store) TextSearchMethod() TextSearchMethod { return s.textSearchMethod }

// ensureTextShape builds what the store's way of searching words reads, and
// removes what the other way reads.
//
// The migration creates the text of a record and nothing more. Everything each
// way of searching needs beside it is created here and removed here, so one
// object has one owner. It runs on every open, and an open that finds the shape
// it needs writes nothing.
func (s *Store) ensureTextShape(ctx context.Context) error {
	if s.textSearchMethod == PgTextSearch {
		return s.usePgTextSearch(ctx)
	}
	return s.useFTS(ctx)
}

// usePgTextSearch builds the BM25 indexes and removes the lexemes of a record
// with the index over them.
//
// It fails where pg_textsearch is not installed. The server loads the extension
// at its start rather than on a statement, so a database that was not started
// with it cannot be given it here.
func (s *Store) usePgTextSearch(ctx context.Context) error {
	return s.write(ctx, func(ctx context.Context, c *conn) error {
		missing, err := c.q.memorySearch.SelectMissingExtensions(ctx,
			models.Names{pgTextSearchExtension})
		if err != nil {
			return fmt.Errorf("read the extensions of the database: %w", err)
		}
		if len(missing) > 0 {
			return errors.New("build the text indexes: the database has no " +
				pgTextSearchExtension)
		}
		config, err := c.q.memorySearch.SelectTextSearchConfig(ctx, englishTextConfig)
		if err != nil {
			return fmt.Errorf("read the text search configuration: %w", err)
		}
		if !config.HasValue() {
			return fmt.Errorf("read the text search configuration: the store has no %s",
				englishTextConfig)
		}
		// The body of a record is never empty, so its index is built on the
		// column. A record links to nothing often, and a row whose column is
		// empty is left out of an index, so the links carry a token that stands
		// for every record and the two indexes then cover the same records.
		for _, index := range []struct{ name, over models.SQLName }{
			{bodyTextIndex, models.SQLName(models.BodyIndexed(searchTable))},
			{linksTextIndex, models.SQLName(models.LinksIndexed(searchTable))},
		} {
			err := c.q.memorySearch.CreateBM25Index(ctx, index.name, index.over,
				models.SQLName(config.Value()))
			if err != nil {
				return fmt.Errorf("build the index %s: %w", index.name, err)
			}
		}
		// Nothing reads the lexemes of a record here: this store ranks and
		// matches with the indexes above. The column is written on every write
		// and the index over it is kept on every write, so both go.
		if err := c.q.memorySearch.DropLexemes(ctx, lexemeColumn); err != nil {
			return fmt.Errorf("remove the lexemes of a record: %w", err)
		}
		return nil
	})
}

// useFTS writes the lexemes of a record with the index over them, and removes
// the BM25 indexes.
func (s *Store) useFTS(ctx context.Context) error {
	return s.write(ctx, func(ctx context.Context, c *conn) error {
		for _, name := range []models.SQLName{bodyTextIndex, linksTextIndex} {
			if err := c.q.memorySearch.DropBM25Index(ctx, name); err != nil {
				return fmt.Errorf("remove the index %s: %w", name, err)
			}
		}
		// A store that held no lexemes writes them for every record it holds,
		// which costs as long as the records are many. Only the first open
		// after the extension is turned off pays it.
		if err := c.q.memorySearch.CreateLexemes(ctx, lexemeColumn, lexemesOf); err != nil {
			return fmt.Errorf("write the lexemes of a record: %w", err)
		}
		if err := c.q.memorySearch.CreateLexemeIndex(ctx, lexemeIndex, lexemeColumn); err != nil {
			return fmt.Errorf("build the index over the lexemes of a record: %w", err)
		}
		return nil
	})
}

// textSearchReady reports whether the database has pg_textsearch.
//
// It reports false and no error where the database does not. The extension is
// created by an application, as those of [RequiredExtensions] are, and a store
// that was asked for it and does not find it searches with [FTS].
func (s *Store) textSearchReady(ctx context.Context) (bool, error) {
	var missing models.Names
	err := s.read(ctx, func(ctx context.Context, c *conn) error {
		var err error
		missing, err = c.q.memorySearch.SelectMissingExtensions(ctx,
			models.Names{pgTextSearchExtension})
		return err
	})
	if err != nil {
		return false, fmt.Errorf("read the extensions of the database: %w", err)
	}
	return len(missing) == 0, nil
}
