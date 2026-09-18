package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/partite-ai/optional"
	"zombiezen.com/go/sqlite"

	"github.com/partite-ai/mnemonic/page"
	"github.com/partite-ai/mnemonic/store"
	"github.com/partite-ai/mnemonic/store/sqlite/models"
)

// scopeFrom turns a row into a scope. The vocabulary of the scope is JSON in
// the column and a value here, and the converter of the model writes and reads
// it, so nothing in this file encodes one.
func scopeFrom(r *models.Scope) (store.Scope, error) {
	return store.Scope{
		ID:                        store.ScopeID(r.ID),
		Name:                      r.Name,
		Description:               r.Description,
		Kind:                      store.ScopeKind(r.Kind),
		Key:                       r.Key,
		Value:                     r.Value,
		Match:                     r.MatchPrefix,
		ExtractionInstructions:    r.ExtractionInstructions,
		ConsolidationInstructions: r.ConsolidationInstructions,
		ExtractionModel:           r.ExtractionModel,
		ConsolidationModel:        r.ConsolidationModel,
		Labels:                    r.Labels,
		ExtractionEnabled:         r.ExtractionEnabled,
		ConsolidationEnabled:      r.ConsolidationEnabled,
		IngestWatermark:           store.DocumentID(r.IngestWatermark),
		BackfillPosition:          store.DocumentID(r.BackfillPosition),
		CreatedAt:                 r.CreatedAt,
		UpdatedAt:                 r.UpdatedAt,
	}, nil
}

// createScope writes a scope of this partition.
func (c *conn) createScope(ctx context.Context, s store.Scope) (store.ScopeID, error) {
	pid, err := c.requirePartition(ctx)
	if err != nil {
		return 0, err
	}
	// The content the partition holds now is what a backfill of this scope has
	// to read. Ingest covers every document that arrives after this, so the
	// watermark is written here and not when a backfill starts.
	latest, err := c.latestDocumentID(ctx)
	if err != nil {
		return 0, err
	}
	now := stamp(time.Now())
	row, err := c.q.scope.InsertScope(ctx, &models.ScopeCreateParams{
		PartitionID:               pid,
		Kind:                      int64(s.Kind),
		Key:                       s.Key,
		Value:                     s.Value,
		MatchPrefix:               s.Match,
		Name:                      s.Name,
		Description:               s.Description,
		ExtractionInstructions:    s.ExtractionInstructions,
		ConsolidationInstructions: s.ConsolidationInstructions,
		ExtractionModel:           s.ExtractionModel,
		ConsolidationModel:        s.ConsolidationModel,
		Labels:                    s.Labels,
		ExtractionEnabled:         true,
		ConsolidationEnabled:      true,
		IngestWatermark:           int64(latest),
		CreatedAt:                 now,
		UpdatedAt:                 now,
	})
	if err != nil {
		// The only unique index this insert can break is the one over the tag
		// key and the tag value of a partition.
		if sqlite.ErrCode(err) == sqlite.ResultConstraintUnique {
			return 0, store.ErrDuplicateScopeKey
		}
		return 0, fmt.Errorf("write scope: %w", err)
	}
	return store.ScopeID(row.ID), nil
}

// updateScope writes the fields that an update sets, and leaves the rest as
// they are. The kind, the key, the value, the backfill and the times are absent
// from the parameters, because the model holds them immutable.
//
// A match prefix belongs to an unsliced scope, so an update that sets one on a
// sliced scope is refused and writes nothing.
func (c *conn) updateScope(ctx context.Context, id store.ScopeID, u store.ScopeUpdate) error {
	pid, err := c.partitionID(ctx)
	if err != nil {
		return err
	}
	if pid == 0 {
		return store.ErrNotFound
	}
	if u.Match.IsSet() {
		held, err := c.scope(ctx, id)
		if err != nil {
			return err
		}
		if held.Kind == store.ScopeSliced {
			return fmt.Errorf("mnemonic: a match prefix on the sliced scope %d, which selects by its key", id)
		}
	}
	if _, err := c.q.scope.UpdateScope(ctx, int64(id), pid, stamp(time.Now()), &u); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return store.ErrNotFound
		}
		return fmt.Errorf("write scope: %w", err)
	}
	return nil
}

// scope returns one scope of this partition.
func (c *conn) scope(ctx context.Context, id store.ScopeID) (store.Scope, error) {
	pid, err := c.partitionID(ctx)
	if err != nil {
		return store.Scope{}, err
	}
	if pid == 0 {
		return store.Scope{}, store.ErrNotFound
	}
	row, err := c.q.scope.SelectScope(ctx, int64(id), pid)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return store.Scope{}, store.ErrNotFound
		}
		return store.Scope{}, fmt.Errorf("read a scope: %w", err)
	}
	return scopeFrom(row)
}

// listScopes returns one page of the scopes of this partition.
//
// The search reads the index that holds the name and the description of a
// scope. A search whose words the tokenizer keeps none of matches nothing,
// which is what a search for punctuation asks for.
func (c *conn) listScopes(ctx context.Context, p store.ScopeSearch) (page.Set[store.Scope], error) {
	var out page.Set[store.Scope]
	pid, err := c.partitionID(ctx)
	if err != nil || pid == 0 {
		out.Last = true
		return out, err
	}
	search, ok, err := c.searchFor(ctx, p.Search)
	if err != nil {
		return out, err
	}
	if !ok {
		out.Last = true
		return out, nil
	}
	cursor, limit := cursorOf(p.Cursor), limitOf(p.Limit)
	rows, err := c.q.scope.ListScopes(ctx, scopeSort(p.Sort), order(p.Order),
		pid, cursor, search, limit)
	if err != nil {
		return out, fmt.Errorf("list the scopes of a partition: %w", err)
	}
	for row := range rows.Rows() {
		s, err := scopeFrom(row)
		if err != nil {
			return page.Set[store.Scope]{}, err
		}
		out.Records = append(out.Records, s)
	}
	out.Cursor, _ = rows.EndCursor()
	out.Last = rows.IsLast()
	return out, nil
}

// countScopes returns how many scopes the search matches.
func (c *conn) countScopes(ctx context.Context, p store.ScopeSearch) (int, error) {
	pid, err := c.partitionID(ctx)
	if err != nil || pid == 0 {
		return 0, err
	}
	search, ok, err := c.searchFor(ctx, p.Search)
	if err != nil || !ok {
		return 0, err
	}
	n, err := c.q.scope.CountScopes(ctx, pid, search)
	if err != nil {
		return 0, fmt.Errorf("count the scopes of a partition: %w", err)
	}
	return int(n), nil
}

// searchFor turns the text of a search into the match that the index reads. It
// reports false when the search holds no word that the index can match, which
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

func scopeSort(s store.ScopeSort) models.ScopeSort {
	if s == store.ScopeByCreated {
		return models.ScopeByCreated
	}
	return models.ScopeByName
}

// scopeRows turns rows into scopes.
func scopeRows(rows []*models.Scope) ([]store.Scope, error) {
	out := make([]store.Scope, len(rows))
	for i, r := range rows {
		s, err := scopeFrom(r)
		if err != nil {
			return nil, err
		}
		out[i] = s
	}
	return out, nil
}

// deleteScope removes the scope record. The facts and the observations it
// produced stay, and the schema sets their scope to null, because their scope
// tag is what keeps them reachable.
func (c *conn) deleteScope(ctx context.Context, id store.ScopeID) error {
	pid, err := c.partitionID(ctx)
	if err != nil {
		return err
	}
	if pid == 0 {
		return store.ErrNotFound
	}
	if err := c.q.scope.DeleteScope(ctx, int64(id), pid); err != nil {
		return fmt.Errorf("remove a scope: %w", err)
	}
	return nil
}

// clearScope removes every fact and observation of one scope, and the work of
// that scope that has not run, and returns its backfill to the start.
//
// The work that has not run is the chunks that wait for the scope, the
// extraction jobs that hold them, and the merge jobs that hold the conflicts of
// its facts. Each of them was planned against what the clear removes. An
// extraction job left in the queue would write facts under the instructions a
// reprocess replaces, and the backfill that follows would queue the same chunk
// again, so the chunk would hold two sets of facts. A merge job left in the
// queue would compare the facts that the backfill writes for a chunk, and none
// of them is the fact it was queued for.
//
// A job that a claimant is running goes as well. Its claim is gone, so what it
// writes does not commit.
//
// The entities that only those facts named go with the facts. The scope
// record stays, so the work that reads the scopes of a partition is unchanged.
func (c *conn) clearScope(ctx context.Context, id store.ScopeID) error {
	if _, err := c.scope(ctx, id); err != nil {
		return err
	}
	pid, err := c.partitionID(ctx)
	if err != nil {
		return err
	}
	if err := c.q.scope.DeleteScopeMergeJobs(ctx, int64(id)); err != nil {
		return fmt.Errorf("remove the merge jobs of a scope: %w", err)
	}
	if err := c.q.scope.DeleteScopeExtractionJobs(ctx, int64(id)); err != nil {
		return fmt.Errorf("remove the extraction jobs of a scope: %w", err)
	}
	if err := c.q.scope.DeleteScopePendingExtraction(ctx, int64(id)); err != nil {
		return fmt.Errorf("remove the chunks that wait for a scope: %w", err)
	}
	if err := c.q.scope.DeleteScopeObservations(ctx, int64(id)); err != nil {
		return fmt.Errorf("remove the observations of a scope: %w", err)
	}
	if err := c.q.scope.DeleteScopeFacts(ctx, int64(id)); err != nil {
		return fmt.Errorf("remove the facts of a scope: %w", err)
	}
	// A clear takes out everything the scope produced, so the backfill that
	// follows reads the partition again from the start up to what it holds now.
	latest, err := c.latestDocumentID(ctx)
	if err != nil {
		return err
	}
	if err := c.q.scope.ResetBackfill(ctx, int64(latest), int64(id), pid); err != nil {
		return fmt.Errorf("return the backfill of a scope to its start: %w", err)
	}
	return nil
}

// backfillScope queues the extraction of the content the partition held before
// a scope, and records that the scope is backfilled, in two statements. The
// position moves only for a scope that is enabled, which is the scope that the
// first statement wrote rows for.
func (c *conn) backfillScope(ctx context.Context, id store.ScopeID, after store.DocumentID) error {
	pid, err := c.partitionID(ctx)
	if err != nil {
		return err
	}
	if pid == 0 {
		return store.ErrNotFound
	}
	err = c.q.extraction.InsertBackfillPendingExtraction(ctx, int64(id), pid, int64(after),
		int64(store.ScopeUnsliced), stamp(time.Now()))
	if err != nil {
		return fmt.Errorf("write the chunks that a backfill reads: %w", err)
	}
	if err := c.q.scope.CompleteBackfill(ctx, int64(id), pid); err != nil {
		return fmt.Errorf("record that a scope is backfilled: %w", err)
	}
	return nil
}
