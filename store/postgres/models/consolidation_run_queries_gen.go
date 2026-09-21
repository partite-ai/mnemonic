// Generated source. DO NOT EDIT
package models

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"github.com/partite-ai/mnemonic/store/postgres/converters"
	"github.com/partite-ai/modelg"
	"github.com/partite-ai/optional"
	"strings"
	"time"
)

// sometimes required, sometimes not, avoid a compile error
var _ = strings.Contains
var _ = fmt.Errorf
var _ = errors.Join
var _ = sql.Drivers

type ConsolidationRunQueries struct {
	*generatedConsolidationRunQueries
}

func NewConsolidationRunQueries(db modelg.DB) ConsolidationRunQueries {
	return ConsolidationRunQueries{&generatedConsolidationRunQueries{db}}
}

type generatedConsolidationRunQueries struct {
	db modelg.DB
}

func (q *generatedConsolidationRunQueries) getDb() modelg.DB {
	return q.db
}

var _ consolidationRunQueries = (*generatedConsolidationRunQueries)(nil)

func (q *generatedConsolidationRunQueries) CountConsolidationRuns(ctx context.Context, partitionID int64, scopeID optional.Optional[string], from optional.Optional[time.Time], before optional.Optional[time.Time]) (int64, error) {
	var sqlText__ string
	vars__ := q.db.CreateVariablesScope()
	var queryBuildErrs__ []error
	collectErr__ := func(s string, err error) string {
		if err != nil {
			queryBuildErrs__ = append(queryBuildErrs__, err)
		}
		return s
	}
	_ = collectErr__

	sqlText__ += "SELECT count(*) FROM consolidation_runs r "
	sqlText__ += "WHERE r.partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	if scopeID.HasValue() {
		sqlText__ += "AND r.scope_id = "
		sqlText__ += vars__.CreatePlaceholder("scope_id", converters.Valuer(scopeID, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	if from.HasValue() {
		sqlText__ += "AND r.started_at >= "
		sqlText__ += vars__.CreatePlaceholder("from", converters.Valuer(from, func(src__ time.Time) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	if before.HasValue() {
		sqlText__ += "AND r.started_at < "
		sqlText__ += vars__.CreatePlaceholder("before", converters.Valuer(before, func(src__ time.Time) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	sqlText__ += "; "

	var result__ int64

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	var targets__ []any

	for row__, err__ := range rowIter__ {
		if err__ != nil {
			return result__, err__
		}

		if targets__ == nil {

			targets__ = []any{

				&result__,
			}

		}

		if err := row__.Scan(targets__...); err != nil {
			return result__, err
		}
		return result__, nil
	}

	return result__, sql.ErrNoRows

}

func (q *generatedConsolidationRunQueries) InsertConsolidationRun(ctx context.Context, params *ConsolidationRunCreateParams) (*ConsolidationRun, error) {
	var sqlText__ string
	vars__ := q.db.CreateVariablesScope()
	var queryBuildErrs__ []error
	collectErr__ := func(s string, err error) string {
		if err != nil {
			queryBuildErrs__ = append(queryBuildErrs__, err)
		}
		return s
	}
	_ = collectErr__

	sqlText__ += "INSERT INTO consolidation_runs ( "
	sqlText__ += "partition_id, scope_id, scope_tag_key, scope_tag_value, class, "
	sqlText__ += "started_at, finished_at, error, "
	sqlText__ += "facts, refused, unassigned, duplicates, restored, failed, "
	sqlText__ += "rebuilt, archived, stale, "
	sqlText__ += "created, updated, deleted, merged, split, "
	sqlText__ += "batches, calls, waves, open_batches, open_facts, oversized, "
	sqlText__ += "wave_ns, open_ns, contend_ns, split_ns, embed_ns, "
	sqlText__ += "input_tokens, cached_tokens, output_tokens, tokens "
	sqlText__ += ") VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("partition_id", params.PartitionID)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("scope_id", converters.Valuer(params.ScopeID, func(src__ string) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("scope_tag_key", params.ScopeTagKey)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("scope_tag_value", params.ScopeTagValue)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("class", params.Class)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("started_at", params.StartedAt)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("finished_at", params.FinishedAt)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("error", params.Error)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("facts", params.Facts)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("refused", params.Refused)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("unassigned", params.Unassigned)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("duplicates", params.Duplicates)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("restored", params.Restored)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("failed", params.Failed)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("rebuilt", params.Rebuilt)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("archived", params.Archived)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("stale", params.Stale)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("created", params.Created)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("updated", params.Updated)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("deleted", params.Deleted)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("merged", params.Merged)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("split", params.Split)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("batches", params.Batches)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("calls", params.Calls)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("waves", params.Waves)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("open_batches", params.OpenBatches)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("open_facts", params.OpenFacts)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("oversized", params.Oversized)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("wave_ns", params.WaveNs)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("open_ns", params.OpenNs)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("contend_ns", params.ContendNs)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("split_ns", params.SplitNs)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("embed_ns", params.EmbedNs)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("input_tokens", params.InputTokens)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("cached_tokens", params.CachedTokens)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("output_tokens", params.OutputTokens)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("tokens", params.Tokens)
	sqlText__ += " "
	sqlText__ += ") "
	sqlText__ += "RETURNING *; "

	var result__ ConsolidationRun

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__2 := converters.Scanner(&result__.ScopeID, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	var targets__ []any

	for row__, err__ := range rowIter__ {
		if err__ != nil {
			return &result__, err__
		}

		if targets__ == nil {

			cols__, err__ := row__.Columns()
			if err__ != nil {
				return &result__, err__
			}

			targets__ = make([]any, len(cols__))
			for i__, colName__ := range cols__ {
				switch colName__ {

				case "id":
					targets__[i__] = &result__.ID

				case "partition_id":
					targets__[i__] = &result__.PartitionID

				case "scope_id":
					targets__[i__] = cvt__2

				case "scope_tag_key":
					targets__[i__] = &result__.ScopeTagKey

				case "scope_tag_value":
					targets__[i__] = &result__.ScopeTagValue

				case "class":
					targets__[i__] = &result__.Class

				case "started_at":
					targets__[i__] = &result__.StartedAt

				case "finished_at":
					targets__[i__] = &result__.FinishedAt

				case "error":
					targets__[i__] = &result__.Error

				case "facts":
					targets__[i__] = &result__.Facts

				case "refused":
					targets__[i__] = &result__.Refused

				case "unassigned":
					targets__[i__] = &result__.Unassigned

				case "duplicates":
					targets__[i__] = &result__.Duplicates

				case "restored":
					targets__[i__] = &result__.Restored

				case "failed":
					targets__[i__] = &result__.Failed

				case "rebuilt":
					targets__[i__] = &result__.Rebuilt

				case "archived":
					targets__[i__] = &result__.Archived

				case "stale":
					targets__[i__] = &result__.Stale

				case "created":
					targets__[i__] = &result__.Created

				case "updated":
					targets__[i__] = &result__.Updated

				case "deleted":
					targets__[i__] = &result__.Deleted

				case "merged":
					targets__[i__] = &result__.Merged

				case "split":
					targets__[i__] = &result__.Split

				case "batches":
					targets__[i__] = &result__.Batches

				case "calls":
					targets__[i__] = &result__.Calls

				case "waves":
					targets__[i__] = &result__.Waves

				case "open_batches":
					targets__[i__] = &result__.OpenBatches

				case "open_facts":
					targets__[i__] = &result__.OpenFacts

				case "oversized":
					targets__[i__] = &result__.Oversized

				case "wave_ns":
					targets__[i__] = &result__.WaveNs

				case "open_ns":
					targets__[i__] = &result__.OpenNs

				case "contend_ns":
					targets__[i__] = &result__.ContendNs

				case "split_ns":
					targets__[i__] = &result__.SplitNs

				case "embed_ns":
					targets__[i__] = &result__.EmbedNs

				case "input_tokens":
					targets__[i__] = &result__.InputTokens

				case "cached_tokens":
					targets__[i__] = &result__.CachedTokens

				case "output_tokens":
					targets__[i__] = &result__.OutputTokens

				case "tokens":
					targets__[i__] = &result__.Tokens

				default:
					if !strings.HasPrefix(colName__, "$$") {
						return &result__, fmt.Errorf("unexpected column %s", colName__)
					}
					contextVarTarget__ := modelg.ContextVarsFromContext(ctx).GetScanTarget(colName__[2:])
					if contextVarTarget__ == nil {
						var dummy any
						contextVarTarget__ = &dummy
					}
					targets__[i__] = contextVarTarget__
				}
			}

		}

		if err := row__.Scan(targets__...); err != nil {
			return &result__, err
		}
		return &result__, nil
	}

	return &result__, sql.ErrNoRows

}

func (q *generatedConsolidationRunQueries) ListConsolidationRuns(ctx context.Context, sort RunSort, order Order, partitionID int64, cursor optional.Optional[string], scopeID optional.Optional[string], from optional.Optional[time.Time], before optional.Optional[time.Time], limit optional.Optional[int64]) (PagedRowSet[ConsolidationRun, string], error) {
	var sqlText__ string
	vars__ := q.db.CreateVariablesScope()
	var queryBuildErrs__ []error
	collectErr__ := func(s string, err error) string {
		if err != nil {
			queryBuildErrs__ = append(queryBuildErrs__, err)
		}
		return s
	}
	_ = collectErr__

	sqlText__ += "SELECT "
	sqlText__ += "r.*, "
	sqlText__ += collectErr__(sort.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += "AS __cursor, "
	sqlText__ += "lead(r.id) OVER (ORDER BY "
	sqlText__ += collectErr__(sort.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += collectErr__(order.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += ") IS NULL AS __last "
	sqlText__ += "FROM consolidation_runs r "
	sqlText__ += "WHERE r.partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	if cursor.HasValue() {
		sqlText__ += "AND "
		sqlText__ += collectErr__(sort.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
		sqlText__ += collectErr__(order.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: "compare"})) + " "
		sqlText__ += vars__.CreatePlaceholder("cursor", converters.Valuer(cursor, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	if scopeID.HasValue() {
		sqlText__ += "AND r.scope_id = "
		sqlText__ += vars__.CreatePlaceholder("scope_id", converters.Valuer(scopeID, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	if from.HasValue() {
		sqlText__ += "AND r.started_at >= "
		sqlText__ += vars__.CreatePlaceholder("from", converters.Valuer(from, func(src__ time.Time) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	if before.HasValue() {
		sqlText__ += "AND r.started_at < "
		sqlText__ += vars__.CreatePlaceholder("before", converters.Valuer(before, func(src__ time.Time) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	sqlText__ += "ORDER BY "
	sqlText__ += collectErr__(sort.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += collectErr__(order.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	if limit.HasValue() {
		sqlText__ += "LIMIT "
		sqlText__ += vars__.CreatePlaceholder("limit", converters.Valuer(limit, func(src__ int64) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*PagedRow[ConsolidationRun, string]

	rowItr__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	var targets__ []any
	for row__, err__ := range rowItr__ {
		if err__ != nil {
			return nil, err__
		}

		cols__, err__ := row__.Columns()
		if err__ != nil {
			return nil, err__
		}
		if targets__ == nil {
			targets__ = make([]any, len(cols__))
		}

		var result__ PagedRow[ConsolidationRun, string]

		cvt__5 := converters.Scanner(&result__.Row.ScopeID, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = &result__.Row.ID

			case "partition_id":
				targets__[i__] = &result__.Row.PartitionID

			case "scope_id":
				targets__[i__] = cvt__5

			case "scope_tag_key":
				targets__[i__] = &result__.Row.ScopeTagKey

			case "scope_tag_value":
				targets__[i__] = &result__.Row.ScopeTagValue

			case "class":
				targets__[i__] = &result__.Row.Class

			case "started_at":
				targets__[i__] = &result__.Row.StartedAt

			case "finished_at":
				targets__[i__] = &result__.Row.FinishedAt

			case "error":
				targets__[i__] = &result__.Row.Error

			case "facts":
				targets__[i__] = &result__.Row.Facts

			case "refused":
				targets__[i__] = &result__.Row.Refused

			case "unassigned":
				targets__[i__] = &result__.Row.Unassigned

			case "duplicates":
				targets__[i__] = &result__.Row.Duplicates

			case "restored":
				targets__[i__] = &result__.Row.Restored

			case "failed":
				targets__[i__] = &result__.Row.Failed

			case "rebuilt":
				targets__[i__] = &result__.Row.Rebuilt

			case "archived":
				targets__[i__] = &result__.Row.Archived

			case "stale":
				targets__[i__] = &result__.Row.Stale

			case "created":
				targets__[i__] = &result__.Row.Created

			case "updated":
				targets__[i__] = &result__.Row.Updated

			case "deleted":
				targets__[i__] = &result__.Row.Deleted

			case "merged":
				targets__[i__] = &result__.Row.Merged

			case "split":
				targets__[i__] = &result__.Row.Split

			case "batches":
				targets__[i__] = &result__.Row.Batches

			case "calls":
				targets__[i__] = &result__.Row.Calls

			case "waves":
				targets__[i__] = &result__.Row.Waves

			case "open_batches":
				targets__[i__] = &result__.Row.OpenBatches

			case "open_facts":
				targets__[i__] = &result__.Row.OpenFacts

			case "oversized":
				targets__[i__] = &result__.Row.Oversized

			case "wave_ns":
				targets__[i__] = &result__.Row.WaveNs

			case "open_ns":
				targets__[i__] = &result__.Row.OpenNs

			case "contend_ns":
				targets__[i__] = &result__.Row.ContendNs

			case "split_ns":
				targets__[i__] = &result__.Row.SplitNs

			case "embed_ns":
				targets__[i__] = &result__.Row.EmbedNs

			case "input_tokens":
				targets__[i__] = &result__.Row.InputTokens

			case "cached_tokens":
				targets__[i__] = &result__.Row.CachedTokens

			case "output_tokens":
				targets__[i__] = &result__.Row.OutputTokens

			case "tokens":
				targets__[i__] = &result__.Row.Tokens

			case "row":
				targets__[i__] = &result__.Row

			case "__cursor":
				targets__[i__] = &result__.Cursor

			case "__last":
				targets__[i__] = &result__.IsLast

			default:
				if !strings.HasPrefix(colName__, "$$") {
					return nil, fmt.Errorf("unexpected column %s", colName__)
				}
				contextVarTarget__ := modelg.ContextVarsFromContext(ctx).GetScanTarget(colName__[2:])
				if contextVarTarget__ == nil {
					var dummy any
					contextVarTarget__ = &dummy
				}
				targets__[i__] = contextVarTarget__
			}
		}

		if err := row__.Scan(targets__...); err != nil {
			return nil, err
		}

		allRows__ = append(allRows__, &result__)

	}

	return allRows__, nil

}

func (q *generatedConsolidationRunQueries) TrimConsolidationRuns(ctx context.Context, scopeID string, class string, key string, value string, cap int64) error {
	var sqlText__ string
	vars__ := q.db.CreateVariablesScope()
	var queryBuildErrs__ []error
	collectErr__ := func(s string, err error) string {
		if err != nil {
			queryBuildErrs__ = append(queryBuildErrs__, err)
		}
		return s
	}
	_ = collectErr__

	sqlText__ += "DELETE FROM consolidation_runs "
	sqlText__ += "WHERE scope_id = "
	sqlText__ += vars__.CreatePlaceholder("scope_id", scopeID)
	sqlText__ += " "
	sqlText__ += "AND class = "
	sqlText__ += vars__.CreatePlaceholder("class", class)
	sqlText__ += " "
	sqlText__ += "AND scope_tag_key = "
	sqlText__ += vars__.CreatePlaceholder("key", key)
	sqlText__ += " "
	sqlText__ += "AND scope_tag_value = "
	sqlText__ += vars__.CreatePlaceholder("value", value)
	sqlText__ += " "
	sqlText__ += "AND id NOT IN ( "
	sqlText__ += "SELECT id FROM consolidation_runs "
	sqlText__ += "WHERE scope_id = "
	sqlText__ += vars__.CreatePlaceholder("scope_id", scopeID)
	sqlText__ += " "
	sqlText__ += "AND class = "
	sqlText__ += vars__.CreatePlaceholder("class", class)
	sqlText__ += " "
	sqlText__ += "AND scope_tag_key = "
	sqlText__ += vars__.CreatePlaceholder("key", key)
	sqlText__ += " "
	sqlText__ += "AND scope_tag_value = "
	sqlText__ += vars__.CreatePlaceholder("value", value)
	sqlText__ += " "
	sqlText__ += "ORDER BY id DESC LIMIT "
	sqlText__ += vars__.CreatePlaceholder("cap", cap)
	sqlText__ += " "
	sqlText__ += "); "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}
