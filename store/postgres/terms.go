package postgres

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/partite-ai/mnemonic/store"
)

// commonTermFloor is how many records the index holds before a search leaves
// out a word for being common.
//
// The share of a small index says little about a word. In twenty records a word
// that nine of them hold is almost half of the index, and it can still be the
// word that separates the records a query is about. Below the floor a search
// keeps every word, and the cap on how many terms it keeps still applies.
const commonTermFloor = 1000

// selective returns the terms of a query that a search asks for, in the order
// the query was written.
//
// Two filters run, and each one drops terms and reorders none.
//
// The first leaves out the terms that too great a share of the records hold.
// A term that most records hold separates none of them: it matches nearly
// everything, so it costs the search time and moves its order towards whatever
// record is longest. It takes the place of a fixed list of stopwords, and what
// the store actually holds answers it, in whatever language.
//
// The second caps how many terms are left, keeping the ones that fewest
// records hold. A long question carries more terms than a search needs, and
// the rarest of them are the ones that separate records.
//
// The share of a term is what the last ANALYZE of the index recorded, and it
// records the lexemes that most rows hold. A term the catalog does not name is
// in too few rows to be collected, so it is rare and both filters keep it: the
// first leaves out the common ones, and the second keeps the rarest.
//
// The first filter runs only once the index holds [commonTermFloor] records,
// which the catalog states beside the shares, so reading it reads no record.
func (c *conn) selective(ctx context.Context, text string) ([]string, error) {
	if text == "" {
		return nil, nil
	}
	// A store that searches with pg_textsearch keeps every term, so it reads
	// the terms alone. Choosing terms is what keeps a search off the words that
	// nearly every record holds, and the configuration of the index drops those
	// as stopwords before they reach a query. What is left, BM25 weighs by how
	// rare it is, so a common word that survives the stopwords moves an order
	// very little.
	//
	// It also holds no index over the lexemes for the probe below to read.
	if c.textSearchMethod == PgTextSearch {
		return c.queryWords(ctx, text)
	}
	rows, err := c.q.chunk.SelectQueryTermStats(ctx, text)
	if err != nil {
		return nil, fmt.Errorf("choose the terms of a search: %w", err)
	}
	terms := make([]string, 0, len(rows))
	for _, r := range rows {
		terms = append(terms, r.Term)
	}
	if len(terms) == 0 {
		return nil, nil
	}
	common := c.commonTerm > 0 && c.commonTerm < 1
	capped := c.queryTerms > 0 && len(terms) > c.queryTerms
	if !common && !capped {
		return terms, nil
	}

	var total int64
	share := make(map[string]float64, len(rows))
	held := make(map[string]bool, len(rows))
	for _, r := range rows {
		total = r.Total
		share[r.Term] = r.Share
		held[r.Term] = r.Held
	}
	if common && total < int64(c.commonFloor) {
		common = false
		if !capped {
			return terms, nil
		}
	}

	// The place each term holds in the query, so that what comes back is in
	// that order however it was chosen.
	at := make(map[string]int, len(terms))
	for i, t := range terms {
		at[t] = i
	}

	// A term no record holds matches nothing, so a search that kept it would
	// search for nothing.
	inIndex := make([]string, 0, len(terms))
	for _, t := range terms {
		if held[t] {
			inIndex = append(inIndex, t)
		}
	}

	kept := make([]string, 0, len(inIndex))
	for _, t := range inIndex {
		if common && share[t] > c.commonTerm {
			continue
		}
		kept = append(kept, t)
	}
	// Every term the index holds is too common, so they go to the cap instead:
	// they still match the records that hold them, and a search for nothing
	// matches none.
	if len(kept) == 0 {
		kept = append(kept, inIndex...)
	}

	// Fewest records first, and the place in the query breaks a tie, so the
	// words the query stated first survive the cap.
	slices.SortStableFunc(kept, func(a, b string) int {
		if held := cmp.Compare(share[a], share[b]); held != 0 {
			return held
		}
		return cmp.Compare(at[a], at[b])
	})
	if capped && len(kept) > c.queryTerms {
		kept = kept[:c.queryTerms]
	}
	slices.SortFunc(kept, func(a, b string) int { return cmp.Compare(at[a], at[b]) })
	return kept, nil
}

// SearchTerms returns the terms that a search over words asks for, given a
// query. It runs the same two filters that the search runs and searches for
// nothing.
//
// It is here so that a caller can see what a query became: which words the
// database split it into, which the catalog left out for being in too many
// records, and which the cap kept.
func (s *Store) SearchTerms(ctx context.Context, p store.Partition, query string) ([]string, error) {
	var out []string
	err := s.Read(ctx, p, func(ctx context.Context, tx store.ReadTx) error {
		c := tx.(*readTx).conn
		var err error
		out, err = c.selective(ctx, query)
		return err
	})
	return out, err
}
