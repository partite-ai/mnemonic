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

type ExtractionRunQueries struct {
	*generatedExtractionRunQueries
}

func NewExtractionRunQueries(db modelg.DB) ExtractionRunQueries {
	return ExtractionRunQueries{&generatedExtractionRunQueries{db}}
}

type generatedExtractionRunQueries struct {
	db modelg.DB
}

func (q *generatedExtractionRunQueries) getDb() modelg.DB {
	return q.db
}

var _ extractionRunQueries = (*generatedExtractionRunQueries)(nil)

func (q *generatedExtractionRunQueries) CountExtractionRuns(ctx context.Context, partitionID int64, kind optional.Optional[string], from optional.Optional[time.Time], before optional.Optional[time.Time]) (int64, error) {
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

	sqlText__ += "SELECT count(*) FROM extraction_runs r "
	sqlText__ += "WHERE r.partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	if kind.HasValue() {
		sqlText__ += "AND r.kind = "
		sqlText__ += vars__.CreatePlaceholder("kind", converters.Valuer(kind, func(src__ string) driver.Valuer {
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

func (q *generatedExtractionRunQueries) InsertExtractionRun(ctx context.Context, params *ExtractionRunCreateParams) (*ExtractionRun, error) {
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

	sqlText__ += "INSERT INTO extraction_runs ( "
	sqlText__ += "partition_id, kind, started_at, finished_at, error, "
	sqlText__ += "scopes, chunks, background, facts, rows, conflicts, merged, "
	sqlText__ += "calls, input_tokens, cached_tokens, output_tokens "
	sqlText__ += ") VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("partition_id", params.PartitionID)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("kind", params.Kind)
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
	sqlText__ += vars__.CreatePlaceholder("scopes", params.Scopes)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("chunks", params.Chunks)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("background", params.Background)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("facts", params.Facts)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("rows", params.Rows)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("conflicts", params.Conflicts)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("merged", params.Merged)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("calls", params.Calls)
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
	sqlText__ += ") "
	sqlText__ += "RETURNING *; "

	var result__ ExtractionRun

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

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

				case "kind":
					targets__[i__] = &result__.Kind

				case "started_at":
					targets__[i__] = &result__.StartedAt

				case "finished_at":
					targets__[i__] = &result__.FinishedAt

				case "error":
					targets__[i__] = &result__.Error

				case "scopes":
					targets__[i__] = &result__.Scopes

				case "chunks":
					targets__[i__] = &result__.Chunks

				case "background":
					targets__[i__] = &result__.Background

				case "facts":
					targets__[i__] = &result__.Facts

				case "rows":
					targets__[i__] = &result__.Rows

				case "conflicts":
					targets__[i__] = &result__.Conflicts

				case "merged":
					targets__[i__] = &result__.Merged

				case "calls":
					targets__[i__] = &result__.Calls

				case "input_tokens":
					targets__[i__] = &result__.InputTokens

				case "cached_tokens":
					targets__[i__] = &result__.CachedTokens

				case "output_tokens":
					targets__[i__] = &result__.OutputTokens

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

func (q *generatedExtractionRunQueries) ListExtractionRuns(ctx context.Context, sort RunSort, order Order, partitionID int64, cursor optional.Optional[string], kind optional.Optional[string], from optional.Optional[time.Time], before optional.Optional[time.Time], limit optional.Optional[int64]) (PagedRowSet[ExtractionRun, string], error) {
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
	sqlText__ += "FROM extraction_runs r "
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
	if kind.HasValue() {
		sqlText__ += "AND r.kind = "
		sqlText__ += vars__.CreatePlaceholder("kind", converters.Valuer(kind, func(src__ string) driver.Valuer {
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

	var allRows__ []*PagedRow[ExtractionRun, string]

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

		var result__ PagedRow[ExtractionRun, string]

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = &result__.Row.ID

			case "partition_id":
				targets__[i__] = &result__.Row.PartitionID

			case "kind":
				targets__[i__] = &result__.Row.Kind

			case "started_at":
				targets__[i__] = &result__.Row.StartedAt

			case "finished_at":
				targets__[i__] = &result__.Row.FinishedAt

			case "error":
				targets__[i__] = &result__.Row.Error

			case "scopes":
				targets__[i__] = &result__.Row.Scopes

			case "chunks":
				targets__[i__] = &result__.Row.Chunks

			case "background":
				targets__[i__] = &result__.Row.Background

			case "facts":
				targets__[i__] = &result__.Row.Facts

			case "rows":
				targets__[i__] = &result__.Row.Rows

			case "conflicts":
				targets__[i__] = &result__.Row.Conflicts

			case "merged":
				targets__[i__] = &result__.Row.Merged

			case "calls":
				targets__[i__] = &result__.Row.Calls

			case "input_tokens":
				targets__[i__] = &result__.Row.InputTokens

			case "cached_tokens":
				targets__[i__] = &result__.Row.CachedTokens

			case "output_tokens":
				targets__[i__] = &result__.Row.OutputTokens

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

func (q *generatedExtractionRunQueries) TrimExtractionRuns(ctx context.Context, partitionID int64, cap int64) error {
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

	sqlText__ += "DELETE FROM extraction_runs "
	sqlText__ += "WHERE partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "AND id NOT IN ( "
	sqlText__ += "SELECT id FROM extraction_runs WHERE partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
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
