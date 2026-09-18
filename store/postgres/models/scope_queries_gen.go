// Generated source. DO NOT EDIT
package models

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"github.com/partite-ai/mnemonic/store"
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

type ScopeQueries struct {
	*generatedScopeQueries
}

func NewScopeQueries(db modelg.DB) ScopeQueries {
	return ScopeQueries{&generatedScopeQueries{db}}
}

type generatedScopeQueries struct {
	db modelg.DB
}

func (q *generatedScopeQueries) getDb() modelg.DB {
	return q.db
}

var _ scopeQueries = (*generatedScopeQueries)(nil)

func (q *generatedScopeQueries) CompleteBackfill(ctx context.Context, scopeID int64, partitionID int64) error {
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

	sqlText__ += "UPDATE scopes SET backfill_position = ingest_watermark "
	sqlText__ += "WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("scope_id", scopeID)
	sqlText__ += " "
	sqlText__ += "AND partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "AND extraction_enabled; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedScopeQueries) CountScopes(ctx context.Context, partitionID int64, search optional.Optional[string]) (int64, error) {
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

	sqlText__ += "SELECT count(*) FROM scopes s "
	sqlText__ += "WHERE s.partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	if search.HasValue() {
		sqlText__ += "AND s.search @@ ( "
		sqlText__ += vars__.CreatePlaceholder("search", converters.Valuer(search, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
		sqlText__ += ") ::tsquery "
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

func (q *generatedScopeQueries) DeleteScope(ctx context.Context, scopeID int64, partitionID int64) error {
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

	sqlText__ += "DELETE FROM scopes WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("scope_id", scopeID)
	sqlText__ += " "
	sqlText__ += "AND partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedScopeQueries) DeleteScopeExtractionJobs(ctx context.Context, scopeID int64) error {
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

	sqlText__ += "DELETE FROM jobs "
	sqlText__ += "WHERE id IN ( "
	sqlText__ += "SELECT job_id FROM pending_extraction "
	sqlText__ += "WHERE scope_id = "
	sqlText__ += vars__.CreatePlaceholder("scope_id", scopeID)
	sqlText__ += " "
	sqlText__ += "AND job_id IS NOT NULL "
	sqlText__ += "); "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedScopeQueries) DeleteScopeFacts(ctx context.Context, scopeID int64) error {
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

	sqlText__ += "DELETE FROM facts WHERE scope_id = "
	sqlText__ += vars__.CreatePlaceholder("scope_id", scopeID)
	sqlText__ += " "
	sqlText__ += "AND chunk_id IS NOT NULL; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedScopeQueries) DeleteScopeMergeJobs(ctx context.Context, scopeID int64) error {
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

	sqlText__ += "DELETE FROM jobs "
	sqlText__ += "WHERE id IN ( "
	sqlText__ += "SELECT xc.job_id FROM extraction_conflict xc "
	sqlText__ += "JOIN facts f ON f.id = xc.fact_id "
	sqlText__ += "WHERE f.scope_id = "
	sqlText__ += vars__.CreatePlaceholder("scope_id", scopeID)
	sqlText__ += " "
	sqlText__ += "AND xc.job_id IS NOT NULL "
	sqlText__ += "); "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedScopeQueries) DeleteScopeObservations(ctx context.Context, scopeID int64) error {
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

	sqlText__ += "DELETE FROM observations WHERE scope_id = "
	sqlText__ += vars__.CreatePlaceholder("scope_id", scopeID)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedScopeQueries) DeleteScopePendingExtraction(ctx context.Context, scopeID int64) error {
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

	sqlText__ += "DELETE FROM pending_extraction WHERE scope_id = "
	sqlText__ += vars__.CreatePlaceholder("scope_id", scopeID)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedScopeQueries) InsertScope(ctx context.Context, params *ScopeCreateParams) (*Scope, error) {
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

	sqlText__ += "INSERT INTO scopes (partition_id, kind, key, value, match_prefix, name, description, "
	sqlText__ += "extraction_instructions, consolidation_instructions, "
	sqlText__ += "extraction_model, consolidation_model, labels, "
	sqlText__ += "extraction_enabled, consolidation_enabled, "
	sqlText__ += "ingest_watermark, created_at, updated_at) "
	sqlText__ += "VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("partition_id", params.PartitionID)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("kind", params.Kind)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("key", params.Key)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("value", params.Value)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("match_prefix", params.MatchPrefix)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("name", params.Name)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("description", params.Description)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("extraction_instructions", params.ExtractionInstructions)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("consolidation_instructions", params.ConsolidationInstructions)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("extraction_model", params.ExtractionModel)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("consolidation_model", params.ConsolidationModel)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("labels", converters.JSONValuer(params.Labels))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("extraction_enabled", params.ExtractionEnabled)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("consolidation_enabled", params.ConsolidationEnabled)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("ingest_watermark", params.IngestWatermark)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("created_at", params.CreatedAt)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("updated_at", params.UpdatedAt)
	sqlText__ += " "
	sqlText__ += ") "
	sqlText__ += "RETURNING id, partition_id, kind, key, value, match_prefix, extraction_instructions, "
	sqlText__ += "consolidation_instructions, extraction_model, consolidation_model, "
	sqlText__ += "ingest_watermark, backfill_position, labels, name, description, "
	sqlText__ += "extraction_enabled, consolidation_enabled, created_at, updated_at; "

	var result__ Scope

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__12 := converters.JSONScanner(&result__.Labels)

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

				case "key":
					targets__[i__] = &result__.Key

				case "value":
					targets__[i__] = &result__.Value

				case "match_prefix":
					targets__[i__] = &result__.MatchPrefix

				case "name":
					targets__[i__] = &result__.Name

				case "description":
					targets__[i__] = &result__.Description

				case "extraction_instructions":
					targets__[i__] = &result__.ExtractionInstructions

				case "consolidation_instructions":
					targets__[i__] = &result__.ConsolidationInstructions

				case "extraction_model":
					targets__[i__] = &result__.ExtractionModel

				case "consolidation_model":
					targets__[i__] = &result__.ConsolidationModel

				case "labels":
					targets__[i__] = cvt__12

				case "extraction_enabled":
					targets__[i__] = &result__.ExtractionEnabled

				case "consolidation_enabled":
					targets__[i__] = &result__.ConsolidationEnabled

				case "ingest_watermark":
					targets__[i__] = &result__.IngestWatermark

				case "backfill_position":
					targets__[i__] = &result__.BackfillPosition

				case "created_at":
					targets__[i__] = &result__.CreatedAt

				case "updated_at":
					targets__[i__] = &result__.UpdatedAt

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

func (q *generatedScopeQueries) ListScopes(ctx context.Context, sort ScopeSort, order Order, partitionID int64, cursor optional.Optional[string], search optional.Optional[string], limit optional.Optional[int64]) (PagedRowSet[Scope, string], error) {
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
	sqlText__ += "s.id, s.partition_id, s.kind, s.key, s.value, s.match_prefix, "
	sqlText__ += "s.extraction_instructions, s.consolidation_instructions, s.ingest_watermark, "
	sqlText__ += "s.backfill_position, s.labels, s.name, s.description, "
	sqlText__ += "s.extraction_enabled, s.consolidation_enabled, "
	sqlText__ += "s.created_at, s.updated_at, "
	sqlText__ += collectErr__(sort.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += "AS __cursor, "
	sqlText__ += "lead(s.id) OVER (ORDER BY "
	sqlText__ += collectErr__(sort.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += collectErr__(order.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += ") IS NULL AS __last "
	sqlText__ += "FROM scopes s "
	sqlText__ += "WHERE s.partition_id = "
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
	if search.HasValue() {
		sqlText__ += "AND s.search @@ ( "
		sqlText__ += vars__.CreatePlaceholder("search", converters.Valuer(search, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
		sqlText__ += ") ::tsquery "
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

	var allRows__ []*PagedRow[Scope, string]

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

		var result__ PagedRow[Scope, string]

		cvt__15 := converters.JSONScanner(&result__.Row.Labels)

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = &result__.Row.ID

			case "partition_id":
				targets__[i__] = &result__.Row.PartitionID

			case "kind":
				targets__[i__] = &result__.Row.Kind

			case "key":
				targets__[i__] = &result__.Row.Key

			case "value":
				targets__[i__] = &result__.Row.Value

			case "match_prefix":
				targets__[i__] = &result__.Row.MatchPrefix

			case "name":
				targets__[i__] = &result__.Row.Name

			case "description":
				targets__[i__] = &result__.Row.Description

			case "extraction_instructions":
				targets__[i__] = &result__.Row.ExtractionInstructions

			case "consolidation_instructions":
				targets__[i__] = &result__.Row.ConsolidationInstructions

			case "extraction_model":
				targets__[i__] = &result__.Row.ExtractionModel

			case "consolidation_model":
				targets__[i__] = &result__.Row.ConsolidationModel

			case "labels":
				targets__[i__] = cvt__15

			case "extraction_enabled":
				targets__[i__] = &result__.Row.ExtractionEnabled

			case "consolidation_enabled":
				targets__[i__] = &result__.Row.ConsolidationEnabled

			case "ingest_watermark":
				targets__[i__] = &result__.Row.IngestWatermark

			case "backfill_position":
				targets__[i__] = &result__.Row.BackfillPosition

			case "created_at":
				targets__[i__] = &result__.Row.CreatedAt

			case "updated_at":
				targets__[i__] = &result__.Row.UpdatedAt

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

func (q *generatedScopeQueries) PSpace(ctx context.Context, search string) ([]int64, error) {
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

	sqlText__ += "SELECT id FROM scopes WHERE search @@ "
	sqlText__ += vars__.CreatePlaceholder("search", search)
	sqlText__ += " "
	sqlText__ += "::tsquery; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []int64

	rowItr__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	var targets__ []any
	for row__, err__ := range rowItr__ {
		if err__ != nil {
			return nil, err__
		}

		var result__ int64

		targets__ = []any{

			&result__,
		}

		if err := row__.Scan(targets__...); err != nil {
			return nil, err
		}

		allRows__ = append(allRows__, result__)

	}

	return allRows__, nil

}

func (q *generatedScopeQueries) ResetBackfill(ctx context.Context, watermark int64, scopeID int64, partitionID int64) error {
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

	sqlText__ += "UPDATE scopes SET ingest_watermark = "
	sqlText__ += vars__.CreatePlaceholder("watermark", watermark)
	sqlText__ += " "
	sqlText__ += ", backfill_position = 0 "
	sqlText__ += "WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("scope_id", scopeID)
	sqlText__ += " "
	sqlText__ += "AND partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedScopeQueries) SelectScope(ctx context.Context, scopeID int64, partitionID int64) (*Scope, error) {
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

	sqlText__ += "SELECT id, partition_id, kind, key, value, match_prefix, extraction_instructions, "
	sqlText__ += "consolidation_instructions, extraction_model, consolidation_model, "
	sqlText__ += "ingest_watermark, backfill_position, labels, name, description, "
	sqlText__ += "extraction_enabled, consolidation_enabled, created_at, updated_at "
	sqlText__ += "FROM scopes WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("scope_id", scopeID)
	sqlText__ += " "
	sqlText__ += "AND partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "; "

	var result__ Scope

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__12 := converters.JSONScanner(&result__.Labels)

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

				case "key":
					targets__[i__] = &result__.Key

				case "value":
					targets__[i__] = &result__.Value

				case "match_prefix":
					targets__[i__] = &result__.MatchPrefix

				case "name":
					targets__[i__] = &result__.Name

				case "description":
					targets__[i__] = &result__.Description

				case "extraction_instructions":
					targets__[i__] = &result__.ExtractionInstructions

				case "consolidation_instructions":
					targets__[i__] = &result__.ConsolidationInstructions

				case "extraction_model":
					targets__[i__] = &result__.ExtractionModel

				case "consolidation_model":
					targets__[i__] = &result__.ConsolidationModel

				case "labels":
					targets__[i__] = cvt__12

				case "extraction_enabled":
					targets__[i__] = &result__.ExtractionEnabled

				case "consolidation_enabled":
					targets__[i__] = &result__.ConsolidationEnabled

				case "ingest_watermark":
					targets__[i__] = &result__.IngestWatermark

				case "backfill_position":
					targets__[i__] = &result__.BackfillPosition

				case "created_at":
					targets__[i__] = &result__.CreatedAt

				case "updated_at":
					targets__[i__] = &result__.UpdatedAt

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

func (q *generatedScopeQueries) SelectScopes(ctx context.Context, partitionID int64) ([]*Scope, error) {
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

	sqlText__ += "SELECT id, partition_id, kind, key, value, match_prefix, extraction_instructions, "
	sqlText__ += "consolidation_instructions, extraction_model, consolidation_model, "
	sqlText__ += "ingest_watermark, backfill_position, labels, name, description, "
	sqlText__ += "extraction_enabled, consolidation_enabled, created_at, updated_at "
	sqlText__ += "FROM scopes WHERE partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "ORDER BY id; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*Scope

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

		var result__ Scope

		cvt__12 := converters.JSONScanner(&result__.Labels)

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = &result__.ID

			case "partition_id":
				targets__[i__] = &result__.PartitionID

			case "kind":
				targets__[i__] = &result__.Kind

			case "key":
				targets__[i__] = &result__.Key

			case "value":
				targets__[i__] = &result__.Value

			case "match_prefix":
				targets__[i__] = &result__.MatchPrefix

			case "name":
				targets__[i__] = &result__.Name

			case "description":
				targets__[i__] = &result__.Description

			case "extraction_instructions":
				targets__[i__] = &result__.ExtractionInstructions

			case "consolidation_instructions":
				targets__[i__] = &result__.ConsolidationInstructions

			case "extraction_model":
				targets__[i__] = &result__.ExtractionModel

			case "consolidation_model":
				targets__[i__] = &result__.ConsolidationModel

			case "labels":
				targets__[i__] = cvt__12

			case "extraction_enabled":
				targets__[i__] = &result__.ExtractionEnabled

			case "consolidation_enabled":
				targets__[i__] = &result__.ConsolidationEnabled

			case "ingest_watermark":
				targets__[i__] = &result__.IngestWatermark

			case "backfill_position":
				targets__[i__] = &result__.BackfillPosition

			case "created_at":
				targets__[i__] = &result__.CreatedAt

			case "updated_at":
				targets__[i__] = &result__.UpdatedAt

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

func (q *generatedScopeQueries) UpdateScope(ctx context.Context, scopeID int64, partitionID int64, updatedAt time.Time, params *store.ScopeUpdate) (*Scope, error) {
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

	sqlText__ += "UPDATE scopes SET updated_at = "
	sqlText__ += vars__.CreatePlaceholder("updated_at", updatedAt)
	sqlText__ += " "
	if params.Name.IsSet() {
		sqlText__ += ", name = "
		sqlText__ += vars__.CreatePlaceholder("name", converters.Valuer(params.Name, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	if params.Description.IsSet() {
		sqlText__ += ", description = "
		sqlText__ += vars__.CreatePlaceholder("description", converters.Valuer(params.Description, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	if params.ExtractionInstructions.IsSet() {
		sqlText__ += ", extraction_instructions = "
		sqlText__ += vars__.CreatePlaceholder("extraction_instructions", converters.Valuer(params.ExtractionInstructions, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	if params.ConsolidationInstructions.IsSet() {
		sqlText__ += ", consolidation_instructions = "
		sqlText__ += vars__.CreatePlaceholder("consolidation_instructions", converters.Valuer(params.ConsolidationInstructions, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	if params.Labels.IsSet() {
		sqlText__ += ", labels = "
		sqlText__ += vars__.CreatePlaceholder("labels", converters.JSONValuer(params.Labels))
		sqlText__ += " "
	}
	if params.ExtractionModel.IsSet() {
		sqlText__ += ", extraction_model = "
		sqlText__ += vars__.CreatePlaceholder("extraction_model", converters.Valuer(params.ExtractionModel, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	if params.ConsolidationModel.IsSet() {
		sqlText__ += ", consolidation_model = "
		sqlText__ += vars__.CreatePlaceholder("consolidation_model", converters.Valuer(params.ConsolidationModel, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	if params.Match.IsSet() {
		sqlText__ += ", match_prefix = "
		sqlText__ += vars__.CreatePlaceholder("match", converters.Valuer(params.Match, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	if params.ExtractionEnabled.IsSet() {
		sqlText__ += ", extraction_enabled = "
		sqlText__ += vars__.CreatePlaceholder("extraction_enabled", converters.Valuer(params.ExtractionEnabled, func(src__ bool) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	if params.ConsolidationEnabled.IsSet() {
		sqlText__ += ", consolidation_enabled = "
		sqlText__ += vars__.CreatePlaceholder("consolidation_enabled", converters.Valuer(params.ConsolidationEnabled, func(src__ bool) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	sqlText__ += "WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("scope_id", scopeID)
	sqlText__ += " "
	sqlText__ += "AND partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "RETURNING id, partition_id, kind, key, value, match_prefix, extraction_instructions, "
	sqlText__ += "consolidation_instructions, extraction_model, consolidation_model, "
	sqlText__ += "ingest_watermark, backfill_position, labels, name, description, "
	sqlText__ += "extraction_enabled, consolidation_enabled, created_at, updated_at; "

	var result__ Scope

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__12 := converters.JSONScanner(&result__.Labels)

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

				case "key":
					targets__[i__] = &result__.Key

				case "value":
					targets__[i__] = &result__.Value

				case "match_prefix":
					targets__[i__] = &result__.MatchPrefix

				case "name":
					targets__[i__] = &result__.Name

				case "description":
					targets__[i__] = &result__.Description

				case "extraction_instructions":
					targets__[i__] = &result__.ExtractionInstructions

				case "consolidation_instructions":
					targets__[i__] = &result__.ConsolidationInstructions

				case "extraction_model":
					targets__[i__] = &result__.ExtractionModel

				case "consolidation_model":
					targets__[i__] = &result__.ConsolidationModel

				case "labels":
					targets__[i__] = cvt__12

				case "extraction_enabled":
					targets__[i__] = &result__.ExtractionEnabled

				case "consolidation_enabled":
					targets__[i__] = &result__.ConsolidationEnabled

				case "ingest_watermark":
					targets__[i__] = &result__.IngestWatermark

				case "backfill_position":
					targets__[i__] = &result__.BackfillPosition

				case "created_at":
					targets__[i__] = &result__.CreatedAt

				case "updated_at":
					targets__[i__] = &result__.UpdatedAt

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
