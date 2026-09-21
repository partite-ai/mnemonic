package sqlite

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mnemonic/page"
	"github.com/partite-ai/mnemonic/store"
	"github.com/partite-ai/mnemonic/store/sqlite/models"
)

// searchFor turns the text of a search into the match that the index reads. It
// reports false when the search has no word that the index can match, which
// is a search that matches nothing rather than a search that matches all.
func (c *conn) searchFor(ctx context.Context, text string) (optional.Optional[string], bool, error) {
	if text == "" {
		return optional.Nil[string](), true, nil
	}
	words, err := c.queryWords(text)
	if err != nil {
		return optional.Nil[string](), false, err
	}
	if len(words) == 0 {
		return optional.Nil[string](), false, nil
	}
	return optional.Of(matchAny(words)), true, nil
}

// cursorOf turns the cursor of a page into what a query reads. An empty cursor
// reads from the first record.
func cursorOf(c string) optional.Optional[string] {
	if c == "" {
		return optional.Nil[string]()
	}
	return optional.Of(c)
}

// limitOf turns the limit of a page into what a query reads. A limit of zero or
// less reads [DefaultPageSize] records.
func limitOf(n int) optional.Optional[int64] {
	if n <= 0 {
		n = DefaultPageSize
	}
	return optional.Of(int64(n))
}

// order and scopeSort turn what a caller asked for into what a query writes.
func order(o page.Order) models.Order {
	if o == page.Descending {
		return models.Descending
	}
	return models.Ascending
}

// clearScope removes what a scope produced and its work that has not run yet.
// The scope itself is not stored, so there is nothing else to remove.
func (c *conn) clearScope(ctx context.Context, id store.ScopeID) error {
	if _, err := c.partitionID(ctx); err != nil {
		return err
	}
	if err := c.q.extraction.DeleteScopeMergeJobs(ctx, string(id)); err != nil {
		return fmt.Errorf("remove the merge jobs of a scope: %w", err)
	}
	if err := c.q.extraction.DeleteScopeExtractionJobs(ctx, string(id)); err != nil {
		return fmt.Errorf("remove the extraction jobs of a scope: %w", err)
	}
	if err := c.q.extraction.DeleteScopePendingExtraction(ctx, string(id)); err != nil {
		return fmt.Errorf("remove the chunks that wait for a scope: %w", err)
	}
	if err := c.q.extraction.DeleteScopeObservations(ctx, string(id)); err != nil {
		return fmt.Errorf("remove the observations of a scope: %w", err)
	}
	if err := c.q.extraction.DeleteScopeFacts(ctx, string(id)); err != nil {
		return fmt.Errorf("remove the facts of a scope: %w", err)
	}
	return nil
}

// A planScope is one scope as the planning statements read it. They take the
// scopes of a call as a JSON array of these, and expand that array in a CTE.
//
// The field names are short because the array is built for every planning call.
// Labels holds the scope's vocabulary, and two scopes group into one
// extraction call when their instructions, their model and its text agree.
type planScope struct {
	ID           store.ScopeID `json:"id"`
	Kind         uint8         `json:"kind"`
	Key          string        `json:"key"`
	Match        string        `json:"match"`
	Instructions string        `json:"instructions"`
	Model        string        `json:"model"`
	Labels       []store.Label `json:"labels,omitempty"`
}

// scopesJSON encodes the scopes a call was given, for the statements that match
// content against them. An empty set encodes as an empty array, which selects
// nothing.
func scopesJSON(scopes []store.Scope) (string, error) {
	out := make([]planScope, len(scopes))
	for i, s := range scopes {
		out[i] = planScope{
			ID:           s.ID,
			Kind:         uint8(s.Kind),
			Key:          s.Key,
			Match:        s.Match,
			Instructions: s.ExtractionInstructions,
			Model:        s.ExtractionModel,
			Labels:       s.Labels,
		}
	}
	held, err := json.Marshal(out)
	if err != nil {
		return "", fmt.Errorf("encode the scopes of a planning call: %w", err)
	}
	return string(held), nil
}

// backfillScope queues the extraction of the content the partition held before
// a scope.
func (c *conn) backfillScope(ctx context.Context, s store.Scope, from time.Time) error {
	pid, err := c.partitionID(ctx)
	if err != nil || pid == 0 {
		return err
	}
	held, err := scopesJSON([]store.Scope{s})
	if err != nil {
		return err
	}
	err = c.q.extraction.InsertBackfillPendingExtraction(ctx, held, pid,
		fromStamp(from), stamp(time.Now()))
	if err != nil {
		return fmt.Errorf("write the chunks that a backfill reads: %w", err)
	}
	return nil
}

// fromStamp is the day a backfill starts at, and nothing for a backfill that
// takes every document.
func fromStamp(t time.Time) optional.Optional[time.Time] {
	if t.IsZero() {
		return optional.Nil[time.Time]()
	}
	return optional.Of(stamp(t))
}
