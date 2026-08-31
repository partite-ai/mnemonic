package sqlite

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/partite-ai/mnemonic/store"
	"github.com/partite-ai/mnemonic/store/sqlite/models"
)

// commonTermFloor is how many records the index holds before a search leaves
// out a word for being common.
//
// The share of a small index says little about a word. In twenty records a word
// that nine of them hold is almost half of the index, and it can still be the
// word that separates the records a query is about. Below the floor a search
// keeps every word the index holds, and the cap on how many terms it keeps
// still applies.
const commonTermFloor = 1000

// selective returns the terms of a query that a search asks for, in the order
// the query was written.
//
// Two filters run, and each one drops terms and reorders none.
//
// The first leaves out the terms that too great a share of the records hold.
// A term that most records hold separates none of them: it matches nearly
// everything, so it costs the search time and moves its order towards whatever
// record is longest. It takes the place of a fixed list of stopwords, and the
// vocabulary of the index answers it for whatever the store holds, in whatever
// language.
//
// The second caps how many terms are left, keeping the ones that fewest
// records hold. A long question carries more terms than a search needs, and
// the rarest of them are the ones that separate records.
//
// A term that no record holds is absent from the vocabulary of the index, so
// either filter drops it: a search matches a record that holds any of its
// terms, and such a term matches no record. A query that holds no term the
// index holds therefore searches for nothing, and matches nothing.
//
// When every term the index holds is too common, the first filter would leave
// none of them, and those terms go to the cap instead: they still match the
// records that hold them, and a search for nothing matches none.
//
// The first filter runs only once the index holds [commonTermFloor] records.
// The count of records comes with the counts of the terms, from a row that
// triggers keep, so reading it reads no record.
func (c *conn) selective(ctx context.Context, terms []string) ([]string, error) {
	if len(terms) == 0 {
		return nil, nil
	}
	common := c.commonTerm > 0 && c.commonTerm < 1
	capped := c.queryTerms > 0 && len(terms) > c.queryTerms
	if !common && !capped {
		return terms, nil
	}

	rows, err := c.q.chunk.SelectTermCounts(ctx, inStrings(terms))
	if err != nil {
		return nil, fmt.Errorf("choose the terms of a search: %w", err)
	}
	var total int64
	if len(rows) > 0 {
		total = rows[0].Total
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

	// A term that no record holds is absent from the vocabulary, so it is
	// absent here too.
	kept := make([]*models.TermCount, 0, len(rows))
	for _, r := range rows {
		if _, asked := at[r.Term]; !asked {
			continue
		}
		if common && float64(r.Records) > c.commonTerm*float64(total) {
			continue
		}
		kept = append(kept, r)
	}
	if len(kept) == 0 {
		for _, r := range rows {
			if _, asked := at[r.Term]; asked {
				kept = append(kept, r)
			}
		}
	}

	// Fewest records first, and the place in the query breaks a tie, so the
	// words the query stated first survive the cap.
	slices.SortStableFunc(kept, func(a, b *models.TermCount) int {
		if a.Records != b.Records {
			return cmp.Compare(a.Records, b.Records)
		}
		return cmp.Compare(at[a.Term], at[b.Term])
	})
	if capped && len(kept) > c.queryTerms {
		kept = kept[:c.queryTerms]
	}

	out := make([]string, 0, len(kept))
	for _, r := range kept {
		out = append(out, r.Term)
	}
	slices.SortFunc(out, func(a, b string) int { return cmp.Compare(at[a], at[b]) })
	return out, nil
}

// SearchTerms returns the terms that a search over words asks for, given a
// query. It runs the same two filters that the search runs and searches for
// nothing.
//
// It is here so that a caller can see what a query became: which words the
// tokenizer wrote, which the vocabulary of the index left out for being in too
// many records, and which the cap kept.
func (s *Store) SearchTerms(ctx context.Context, p store.Partition, query string) ([]string, error) {
	var out []string
	err := s.Read(ctx, p, func(ctx context.Context, tx store.ReadTx) error {
		c := tx.(*readTx).conn
		terms, err := c.queryWords(query)
		if err != nil {
			return err
		}
		out, err = c.selective(ctx, terms)
		return err
	})
	return out, err
}
