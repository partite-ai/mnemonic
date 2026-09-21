package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mnemonic/page"
	"github.com/partite-ai/mnemonic/store"
	"github.com/partite-ai/mnemonic/store/postgres/models"
)

// How many runs a store keeps.
//
// A pass writes one run for each group it reads, and a unit of extraction work
// writes one for each batch and each merge, so the rows of a busy store would
// grow without a bound. What is kept is the newest: enough to read what the
// work costs and how that moves, and not a history of every call ever made.
const (
	consolidationRunCap = 200
	extractionRunCap    = 1000
)

// recordConsolidation writes what one pass did and trims the runs of its scope
// to the number this store keeps.
func (c *conn) recordConsolidation(ctx context.Context, r store.ConsolidationRun) error {
	pid, err := c.requirePartition(ctx)
	if err != nil {
		return err
	}
	if _, err := c.q.consolidationRun.InsertConsolidationRun(ctx, &models.ConsolidationRunCreateParams{
		PartitionID:   pid,
		ScopeID:       nameOf((r.Scope)),
		ScopeTagKey:   r.Tag.Key,
		ScopeTagValue: r.Tag.Value,
		Class:         string(r.Class),
		StartedAt:     stamp(r.Started),
		FinishedAt:    stamp(r.Finished),
		Error:         r.Error,

		Facts:      int64(r.Facts),
		Refused:    int64(r.Refused),
		Unassigned: int64(r.Unassigned),
		Duplicates: int64(r.Duplicates),
		Restored:   int64(r.Restored),
		Failed:     int64(r.Failed),

		Rebuilt:  int64(r.Rebuilt),
		Archived: int64(r.Archived),
		Stale:    int64(r.Stale),

		Created: int64(r.Created),
		Updated: int64(r.Updated),
		Deleted: int64(r.Deleted),
		Merged:  int64(r.Merged),
		Split:   int64(r.Split),

		Batches:     int64(r.Batches),
		Calls:       int64(r.Calls),
		Waves:       int64(r.Waves),
		OpenBatches: int64(r.OpenBatches),
		OpenFacts:   int64(r.OpenFacts),
		Oversized:   int64(r.Oversized),

		WaveNs:    r.WaveTime.Nanoseconds(),
		OpenNs:    r.OpenTime.Nanoseconds(),
		ContendNs: r.ContendTime.Nanoseconds(),
		SplitNs:   r.SplitTime.Nanoseconds(),
		EmbedNs:   r.EmbedTime.Nanoseconds(),

		InputTokens:  int64(r.Input),
		CachedTokens: int64(r.Cached),
		OutputTokens: int64(r.Output),
		Tokens:       int64(r.Tokens),
	}); err != nil {
		return fmt.Errorf("record what a consolidation pass did: %w", err)
	}
	if r.Scope == "" {
		return nil
	}
	if err := c.q.consolidationRun.TrimConsolidationRuns(ctx, string(r.Scope), string(r.Class),
		r.Tag.Key, r.Tag.Value, consolidationRunCap); err != nil {
		return fmt.Errorf("trim the runs of a group: %w", err)
	}
	return nil
}

// recordExtraction writes what one unit of extraction work did and trims the
// runs of its partition.
func (c *conn) recordExtraction(ctx context.Context, r store.ExtractionRun) error {
	pid, err := c.requirePartition(ctx)
	if err != nil {
		return err
	}
	if _, err := c.q.extractionRun.InsertExtractionRun(ctx, &models.ExtractionRunCreateParams{
		PartitionID: pid,
		Kind:        string(r.Kind),
		StartedAt:   stamp(r.Started),
		FinishedAt:  stamp(r.Finished),
		Error:       r.Error,

		Scopes:     int64(r.Scopes),
		Chunks:     int64(r.Chunks),
		Background: int64(r.Background),

		Facts:     int64(r.Facts),
		Rows:      int64(r.Rows),
		Conflicts: int64(r.Conflicts),
		Merged:    int64(r.Merged),

		Calls: int64(r.Calls),

		InputTokens:  int64(r.Input),
		CachedTokens: int64(r.Cached),
		OutputTokens: int64(r.Output),
	}); err != nil {
		return fmt.Errorf("record what a unit of extraction work did: %w", err)
	}
	if err := c.q.extractionRun.TrimExtractionRuns(ctx, pid, extractionRunCap); err != nil {
		return fmt.Errorf("trim the runs of a partition: %w", err)
	}
	return nil
}

// consolidationRuns returns one page of the passes of this partition.
func (c *conn) consolidationRuns(ctx context.Context, s store.RunSearch) (page.Set[store.ConsolidationRun], error) {
	var out page.Set[store.ConsolidationRun]
	pid, err := c.partitionID(ctx)
	if err != nil || pid == 0 {
		out.Last = true
		return out, err
	}
	rows, err := c.q.consolidationRun.ListConsolidationRuns(ctx, models.RunByTime, order(s.Order),
		pid, cursorOf(s.Cursor), scopeNameOf(s.Scope),
		stampOf(s.Window.From), stampOf(s.Window.Before), limitOf(s.Limit))
	if err != nil {
		return out, fmt.Errorf("read what the passes of a partition did: %w", err)
	}
	for row := range rows.Rows() {
		out.Records = append(out.Records, consolidationRunFrom(row))
	}
	out.Cursor, _ = rows.EndCursor()
	out.Last = rows.IsLast()
	return out, nil
}

// countConsolidationRuns returns how many passes the search matches.
func (c *conn) countConsolidationRuns(ctx context.Context, s store.RunSearch) (int, error) {
	pid, err := c.partitionID(ctx)
	if err != nil || pid == 0 {
		return 0, err
	}
	n, err := c.q.consolidationRun.CountConsolidationRuns(ctx, pid, scopeNameOf(s.Scope),
		stampOf(s.Window.From), stampOf(s.Window.Before))
	if err != nil {
		return 0, fmt.Errorf("count what the passes of a partition did: %w", err)
	}
	return int(n), nil
}

// extractionRuns returns one page of the units of extraction work of this
// partition.
func (c *conn) extractionRuns(ctx context.Context, s store.RunSearch) (page.Set[store.ExtractionRun], error) {
	var out page.Set[store.ExtractionRun]
	pid, err := c.partitionID(ctx)
	if err != nil || pid == 0 {
		out.Last = true
		return out, err
	}
	kind := optional.Nil[string]()
	if s.Kind.HasValue() {
		kind = optional.Of(string(s.Kind.Value()))
	}
	rows, err := c.q.extractionRun.ListExtractionRuns(ctx, models.RunByTime, order(s.Order),
		pid, cursorOf(s.Cursor), kind,
		stampOf(s.Window.From), stampOf(s.Window.Before), limitOf(s.Limit))
	if err != nil {
		return out, fmt.Errorf("read what the extraction of a partition did: %w", err)
	}
	for row := range rows.Rows() {
		out.Records = append(out.Records, extractionRunFrom(row))
	}
	out.Cursor, _ = rows.EndCursor()
	out.Last = rows.IsLast()
	return out, nil
}

// countExtractionRuns returns how many units the search matches.
func (c *conn) countExtractionRuns(ctx context.Context, s store.RunSearch) (int, error) {
	pid, err := c.partitionID(ctx)
	if err != nil || pid == 0 {
		return 0, err
	}
	kind := optional.Nil[string]()
	if s.Kind.HasValue() {
		kind = optional.Of(string(s.Kind.Value()))
	}
	n, err := c.q.extractionRun.CountExtractionRuns(ctx, pid, kind,
		stampOf(s.Window.From), stampOf(s.Window.Before))
	if err != nil {
		return 0, fmt.Errorf("count what the extraction of a partition did: %w", err)
	}
	return int(n), nil
}

func consolidationRunFrom(r *models.ConsolidationRun) store.ConsolidationRun {
	return store.ConsolidationRun{
		ID:       store.RunID(r.ID),
		Scope:    store.ScopeID(value(r.ScopeID)),
		Tag:      store.Tag{Key: r.ScopeTagKey, Value: r.ScopeTagValue},
		Class:    store.Class(r.Class),
		Started:  r.StartedAt,
		Finished: r.FinishedAt,
		Error:    r.Error,
		ConsolidationCounts: store.ConsolidationCounts{
			Facts:      int(r.Facts),
			Refused:    int(r.Refused),
			Unassigned: int(r.Unassigned),
			Duplicates: int(r.Duplicates),
			Restored:   int(r.Restored),
			Failed:     int(r.Failed),

			Rebuilt:  int(r.Rebuilt),
			Archived: int(r.Archived),
			Stale:    int(r.Stale),

			Created: int(r.Created),
			Updated: int(r.Updated),
			Deleted: int(r.Deleted),
			Merged:  int(r.Merged),
			Split:   int(r.Split),

			Batches:     int(r.Batches),
			Calls:       int(r.Calls),
			Waves:       int(r.Waves),
			OpenBatches: int(r.OpenBatches),
			OpenFacts:   int(r.OpenFacts),
			Oversized:   int(r.Oversized),

			WaveTime:    time.Duration(r.WaveNs),
			OpenTime:    time.Duration(r.OpenNs),
			ContendTime: time.Duration(r.ContendNs),
			SplitTime:   time.Duration(r.SplitNs),
			EmbedTime:   time.Duration(r.EmbedNs),

			Input:  int(r.InputTokens),
			Cached: int(r.CachedTokens),
			Output: int(r.OutputTokens),
			Tokens: int(r.Tokens),
		},
	}
}

func extractionRunFrom(r *models.ExtractionRun) store.ExtractionRun {
	return store.ExtractionRun{
		ID:       store.RunID(r.ID),
		Kind:     store.RunKind(r.Kind),
		Started:  r.StartedAt,
		Finished: r.FinishedAt,
		Error:    r.Error,
		ExtractionCounts: store.ExtractionCounts{
			Scopes:     int(r.Scopes),
			Chunks:     int(r.Chunks),
			Background: int(r.Background),

			Facts:     int(r.Facts),
			Rows:      int(r.Rows),
			Conflicts: int(r.Conflicts),
			Merged:    int(r.Merged),

			Calls: int(r.Calls),

			Input:  int(r.InputTokens),
			Cached: int(r.CachedTokens),
			Output: int(r.OutputTokens),
		},
	}
}

// scopeNameOf turns the scope a search of runs names into what a query reads.
func scopeNameOf(s optional.Optional[store.ScopeID]) optional.Optional[string] {
	if !s.HasValue() {
		return optional.Nil[string]()
	}
	return optional.Of(string(s.Value()))
}
