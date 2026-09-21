// Generated source. DO NOT EDIT
package models

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"github.com/partite-ai/mnemonic/store/sqlite/converters"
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

type ObservationQueries struct {
	*generatedObservationQueries
}

func NewObservationQueries(db modelg.DB) ObservationQueries {
	return ObservationQueries{&generatedObservationQueries{db}}
}

type generatedObservationQueries struct {
	db modelg.DB
}

func (q *generatedObservationQueries) getDb() modelg.DB {
	return q.db
}

var _ observationQueries = (*generatedObservationQueries)(nil)

func (q *generatedObservationQueries) ArchiveObservations(ctx context.Context, archivedAt time.Time, going ObservationSelection) error {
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

	sqlText__ += "INSERT INTO observation_archive (partition_id, observation_id, text, facts, "
	sqlText__ += "period_start, period_end, archived_at) "
	sqlText__ += "SELECT observations.partition_id, observations.id, observations.text, "
	sqlText__ += "coalesce((SELECT json_group_array(held.fact_id) FROM observation_facts held "
	sqlText__ += "WHERE held.observation_id = observations.id), '[]' ), "
	sqlText__ += "observations.period_start, observations.period_end, "
	sqlText__ += vars__.CreatePlaceholder("archived_at", archivedAt)
	sqlText__ += " "
	sqlText__ += "FROM observations "
	sqlText__ += "WHERE "
	sqlText__ += collectErr__(going.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedObservationQueries) CountObservations(ctx context.Context, partitionID int64, class optional.Optional[string], tagKey optional.Optional[string], tagValue optional.Optional[string], factID optional.Optional[int64], search optional.Optional[string]) (int64, error) {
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

	sqlText__ += "SELECT count(*) FROM observations o "
	sqlText__ += "WHERE o.partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	if class.HasValue() {
		sqlText__ += "AND o.class = "
		sqlText__ += vars__.CreatePlaceholder("class", converters.Valuer(class, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	if tagKey.HasValue() {
		sqlText__ += "AND o.scope_tag_key = "
		sqlText__ += vars__.CreatePlaceholder("tag_key", converters.Valuer(tagKey, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
		sqlText__ += "AND o.scope_tag_value = "
		sqlText__ += vars__.CreatePlaceholder("tag_value", converters.Valuer(tagValue, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	if factID.HasValue() {
		sqlText__ += "AND EXISTS (SELECT 1 FROM observation_facts link "
		sqlText__ += "WHERE link.observation_id = o.id AND link.fact_id = "
		sqlText__ += vars__.CreatePlaceholder("fact_id", converters.Valuer(factID, func(src__ int64) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
		sqlText__ += ") "
	}
	if search.HasValue() {
		sqlText__ += "AND o.id IN (SELECT ms.observation_id FROM memory_search ms "
		sqlText__ += "WHERE ms.observation_id IS NOT NULL "
		sqlText__ += "AND ms.id IN (SELECT rowid FROM memory_fts WHERE memory_fts MATCH "
		sqlText__ += vars__.CreatePlaceholder("search", converters.Valuer(search, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
		sqlText__ += ") ) "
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

func (q *generatedObservationQueries) CountPartitionObservations(ctx context.Context, partitionID int64) (int64, error) {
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

	sqlText__ += "SELECT count(*) FROM observations WHERE partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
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

func (q *generatedObservationQueries) CountSelectedObservations(ctx context.Context, going ObservationSelection) (int64, error) {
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

	sqlText__ += "SELECT count(*) FROM observations WHERE "
	sqlText__ += collectErr__(going.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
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

func (q *generatedObservationQueries) DeleteObservationFacts(ctx context.Context, observationID int64, factIDs modelg.InValues) error {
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

	sqlText__ += "DELETE FROM observation_facts "
	sqlText__ += "WHERE observation_id = "
	sqlText__ += vars__.CreatePlaceholder("observation_id", observationID)
	sqlText__ += " "
	sqlText__ += "AND fact_id IN ( "
	sqlText__ += collectErr__(factIDs.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += ") ; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedObservationQueries) DeleteObservations(ctx context.Context, going ObservationSelection) error {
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

	sqlText__ += "DELETE FROM observations WHERE "
	sqlText__ += collectErr__(going.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedObservationQueries) DeletePartitionObservations(ctx context.Context, partitionID int64) error {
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

	sqlText__ += "DELETE FROM observations WHERE partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedObservationQueries) InsertObservation(ctx context.Context, params *ObservationCreateParams) (*Observation, error) {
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

	sqlText__ += "INSERT INTO observations (partition_id, scope_id, topic, text, class, scope_tag_key, "
	sqlText__ += "scope_tag_value, period_start, period_end, tokens, updated_at) "
	sqlText__ += "VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("partition_id", params.PartitionID)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("scope_id", converters.Valuer(params.ScopeID, func(src__ string) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("topic", params.Topic)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("text", params.Text)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("class", params.Class)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("scope_tag_key", params.ScopeTagKey)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("scope_tag_value", params.ScopeTagValue)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("period_start", converters.Valuer(params.PeriodStart, func(src__ time.Time) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("period_end", converters.Valuer(params.PeriodEnd, func(src__ time.Time) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("tokens", params.Tokens)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("updated_at", params.UpdatedAt)
	sqlText__ += " "
	sqlText__ += ") "
	sqlText__ += "RETURNING *; "

	var result__ Observation

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__2 := converters.Scanner(&result__.ScopeID, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__7 := converters.Scanner(&result__.PeriodStart, func(dst__ *time.Time) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__8 := converters.Scanner(&result__.PeriodEnd, func(dst__ *time.Time) sql.Scanner {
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

				case "text":
					targets__[i__] = &result__.Text

				case "class":
					targets__[i__] = &result__.Class

				case "scope_tag_key":
					targets__[i__] = &result__.ScopeTagKey

				case "scope_tag_value":
					targets__[i__] = &result__.ScopeTagValue

				case "period_start":
					targets__[i__] = cvt__7

				case "period_end":
					targets__[i__] = cvt__8

				case "tokens":
					targets__[i__] = &result__.Tokens

				case "removals":
					targets__[i__] = &result__.Removals

				case "updated_at":
					targets__[i__] = &result__.UpdatedAt

				case "topic":
					targets__[i__] = &result__.Topic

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

func (q *generatedObservationQueries) InsertObservationFacts(ctx context.Context, observationID int64, facts string) error {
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

	sqlText__ += "INSERT INTO observation_facts (observation_id, fact_id) "
	sqlText__ += "SELECT "
	sqlText__ += vars__.CreatePlaceholder("observation_id", observationID)
	sqlText__ += " "
	sqlText__ += ", j.value "
	sqlText__ += "FROM json_each( "
	sqlText__ += vars__.CreatePlaceholder("facts", facts)
	sqlText__ += " "
	sqlText__ += ") j "
	sqlText__ += "WHERE true "
	sqlText__ += "ON CONFLICT DO NOTHING; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedObservationQueries) ListObservations(ctx context.Context, sort ObservationSort, order Order, partitionID int64, cursor optional.Optional[string], class optional.Optional[string], tagKey optional.Optional[string], tagValue optional.Optional[string], factID optional.Optional[int64], search optional.Optional[string], limit optional.Optional[int64]) (PagedRowSet[Observation, string], error) {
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
	sqlText__ += "o.*, "
	sqlText__ += collectErr__(sort.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += "AS __cursor, "
	sqlText__ += "lead(o.id) OVER (ORDER BY "
	sqlText__ += collectErr__(sort.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += collectErr__(order.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += ") IS NULL AS __last "
	sqlText__ += "FROM observations o "
	sqlText__ += "WHERE o.partition_id = "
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
	if class.HasValue() {
		sqlText__ += "AND o.class = "
		sqlText__ += vars__.CreatePlaceholder("class", converters.Valuer(class, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	if tagKey.HasValue() {
		sqlText__ += "AND o.scope_tag_key = "
		sqlText__ += vars__.CreatePlaceholder("tag_key", converters.Valuer(tagKey, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
		sqlText__ += "AND o.scope_tag_value = "
		sqlText__ += vars__.CreatePlaceholder("tag_value", converters.Valuer(tagValue, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	if factID.HasValue() {
		sqlText__ += "AND EXISTS (SELECT 1 FROM observation_facts link "
		sqlText__ += "WHERE link.observation_id = o.id AND link.fact_id = "
		sqlText__ += vars__.CreatePlaceholder("fact_id", converters.Valuer(factID, func(src__ int64) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
		sqlText__ += ") "
	}
	if search.HasValue() {
		sqlText__ += "AND o.id IN (SELECT ms.observation_id FROM memory_search ms "
		sqlText__ += "WHERE ms.observation_id IS NOT NULL "
		sqlText__ += "AND ms.id IN (SELECT rowid FROM memory_fts WHERE memory_fts MATCH "
		sqlText__ += vars__.CreatePlaceholder("search", converters.Valuer(search, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
		sqlText__ += ") ) "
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

	var allRows__ []*PagedRow[Observation, string]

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

		var result__ PagedRow[Observation, string]

		cvt__5 := converters.Scanner(&result__.Row.ScopeID, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__10 := converters.Scanner(&result__.Row.PeriodStart, func(dst__ *time.Time) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__11 := converters.Scanner(&result__.Row.PeriodEnd, func(dst__ *time.Time) sql.Scanner {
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

			case "text":
				targets__[i__] = &result__.Row.Text

			case "class":
				targets__[i__] = &result__.Row.Class

			case "scope_tag_key":
				targets__[i__] = &result__.Row.ScopeTagKey

			case "scope_tag_value":
				targets__[i__] = &result__.Row.ScopeTagValue

			case "period_start":
				targets__[i__] = cvt__10

			case "period_end":
				targets__[i__] = cvt__11

			case "tokens":
				targets__[i__] = &result__.Row.Tokens

			case "removals":
				targets__[i__] = &result__.Row.Removals

			case "updated_at":
				targets__[i__] = &result__.Row.UpdatedAt

			case "topic":
				targets__[i__] = &result__.Row.Topic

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

func (q *generatedObservationQueries) MarkObservationRebuilt(ctx context.Context, partitionID int64, observationID int64, removals int64) (*Observation, error) {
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

	sqlText__ += "UPDATE observations SET removals = 0 "
	sqlText__ += "WHERE partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "AND id = "
	sqlText__ += vars__.CreatePlaceholder("observation_id", observationID)
	sqlText__ += " "
	sqlText__ += "AND removals = "
	sqlText__ += vars__.CreatePlaceholder("removals", removals)
	sqlText__ += " "
	sqlText__ += "RETURNING *; "

	var result__ Observation

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__2 := converters.Scanner(&result__.ScopeID, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__7 := converters.Scanner(&result__.PeriodStart, func(dst__ *time.Time) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__8 := converters.Scanner(&result__.PeriodEnd, func(dst__ *time.Time) sql.Scanner {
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

				case "text":
					targets__[i__] = &result__.Text

				case "class":
					targets__[i__] = &result__.Class

				case "scope_tag_key":
					targets__[i__] = &result__.ScopeTagKey

				case "scope_tag_value":
					targets__[i__] = &result__.ScopeTagValue

				case "period_start":
					targets__[i__] = cvt__7

				case "period_end":
					targets__[i__] = cvt__8

				case "tokens":
					targets__[i__] = &result__.Tokens

				case "removals":
					targets__[i__] = &result__.Removals

				case "updated_at":
					targets__[i__] = &result__.UpdatedAt

				case "topic":
					targets__[i__] = &result__.Topic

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

func (q *generatedObservationQueries) MarkObservationsDirty(ctx context.Context, going FactSelection) error {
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

	sqlText__ += "UPDATE observations SET removals = removals + 1 "
	sqlText__ += "WHERE id IN (SELECT link.observation_id FROM facts "
	sqlText__ += "JOIN observation_facts link ON link.fact_id = facts.id "
	sqlText__ += "WHERE "
	sqlText__ += collectErr__(going.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += ") ; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedObservationQueries) SelectDirtyObservations(ctx context.Context, scopeID string, class string, key string, value string, limit int64) ([]*Observation, error) {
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

	sqlText__ += "SELECT * FROM observations "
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
	sqlText__ += "AND removals <> 0 "
	sqlText__ += "ORDER BY id LIMIT "
	sqlText__ += vars__.CreatePlaceholder("limit", limit)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*Observation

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

		var result__ Observation

		cvt__2 := converters.Scanner(&result__.ScopeID, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__7 := converters.Scanner(&result__.PeriodStart, func(dst__ *time.Time) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__8 := converters.Scanner(&result__.PeriodEnd, func(dst__ *time.Time) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = &result__.ID

			case "partition_id":
				targets__[i__] = &result__.PartitionID

			case "scope_id":
				targets__[i__] = cvt__2

			case "text":
				targets__[i__] = &result__.Text

			case "class":
				targets__[i__] = &result__.Class

			case "scope_tag_key":
				targets__[i__] = &result__.ScopeTagKey

			case "scope_tag_value":
				targets__[i__] = &result__.ScopeTagValue

			case "period_start":
				targets__[i__] = cvt__7

			case "period_end":
				targets__[i__] = cvt__8

			case "tokens":
				targets__[i__] = &result__.Tokens

			case "removals":
				targets__[i__] = &result__.Removals

			case "updated_at":
				targets__[i__] = &result__.UpdatedAt

			case "topic":
				targets__[i__] = &result__.Topic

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

func (q *generatedObservationQueries) SelectObservationArchive(ctx context.Context, partitionID int64, observationID int64, limit int64) ([]*ArchivedObservation, error) {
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

	sqlText__ += "SELECT observation_id, text, facts, period_start, period_end, archived_at "
	sqlText__ += "FROM observation_archive "
	sqlText__ += "WHERE partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "AND observation_id = "
	sqlText__ += vars__.CreatePlaceholder("observation_id", observationID)
	sqlText__ += " "
	sqlText__ += "ORDER BY id DESC LIMIT "
	sqlText__ += vars__.CreatePlaceholder("limit", limit)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*ArchivedObservation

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

		var result__ ArchivedObservation

		cvt__3 := converters.Scanner(&result__.PeriodStart, func(dst__ *time.Time) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__4 := converters.Scanner(&result__.PeriodEnd, func(dst__ *time.Time) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "observation_id":
				targets__[i__] = &result__.ObservationID

			case "text":
				targets__[i__] = &result__.Text

			case "facts":
				targets__[i__] = &result__.Facts

			case "period_start":
				targets__[i__] = cvt__3

			case "period_end":
				targets__[i__] = cvt__4

			case "archived_at":
				targets__[i__] = &result__.ArchivedAt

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

func (q *generatedObservationQueries) SelectObservationFacts(ctx context.Context, observationIDs modelg.InValues) ([]*ObservationFact, error) {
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

	sqlText__ += "SELECT observation_id, fact_id FROM observation_facts "
	sqlText__ += "WHERE observation_id IN ( "
	sqlText__ += collectErr__(observationIDs.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += ") "
	sqlText__ += "ORDER BY observation_id, fact_id; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*ObservationFact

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

		var result__ ObservationFact

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "observation_id":
				targets__[i__] = &result__.ObservationID

			case "fact_id":
				targets__[i__] = &result__.FactID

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

func (q *generatedObservationQueries) SelectObservationSaidAt(ctx context.Context, observationIDs modelg.InValues) ([]*ObservationSaidAt, error) {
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

	sqlText__ += "SELECT link.observation_id, max(f.observed_at) AS said_at "
	sqlText__ += "FROM observation_facts link "
	sqlText__ += "JOIN facts f ON f.id = link.fact_id "
	sqlText__ += "WHERE link.observation_id IN ( "
	sqlText__ += collectErr__(observationIDs.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += ") AND f.observed_at IS NOT NULL "
	sqlText__ += "GROUP BY link.observation_id; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*ObservationSaidAt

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

		var result__ ObservationSaidAt

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "observation_id":
				targets__[i__] = &result__.ObservationID

			case "said_at":
				targets__[i__] = &result__.SaidAt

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

func (q *generatedObservationQueries) SelectObservationTimelines(ctx context.Context, observationIDs modelg.InValues, state string) ([]*ObservationTimeline, error) {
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

	sqlText__ += "SELECT link.observation_id, f.id AS fact_id, f.text, f.tokens, f.observed_at "
	sqlText__ += "FROM observation_facts link "
	sqlText__ += "JOIN facts f ON f.id = link.fact_id "
	sqlText__ += "WHERE link.observation_id IN ( "
	sqlText__ += collectErr__(observationIDs.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += ") AND f.state = "
	sqlText__ += vars__.CreatePlaceholder("state", state)
	sqlText__ += " "
	sqlText__ += "AND f.period_start IS NOT NULL "
	sqlText__ += "ORDER BY f.period_start, f.id; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*ObservationTimeline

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

		var result__ ObservationTimeline

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "observation_id":
				targets__[i__] = &result__.ObservationID

			case "fact_id":
				targets__[i__] = &result__.FactID

			case "text":
				targets__[i__] = &result__.Text

			case "tokens":
				targets__[i__] = &result__.Tokens

			case "observed_at":
				targets__[i__] = &result__.ObservedAt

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

func (q *generatedObservationQueries) SelectObservations(ctx context.Context, partitionID int64, observationIDs modelg.InValues) ([]*Observation, error) {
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

	sqlText__ += "SELECT * FROM observations "
	sqlText__ += "WHERE partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "AND id IN ( "
	sqlText__ += collectErr__(observationIDs.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += ") ; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*Observation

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

		var result__ Observation

		cvt__2 := converters.Scanner(&result__.ScopeID, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__7 := converters.Scanner(&result__.PeriodStart, func(dst__ *time.Time) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__8 := converters.Scanner(&result__.PeriodEnd, func(dst__ *time.Time) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = &result__.ID

			case "partition_id":
				targets__[i__] = &result__.PartitionID

			case "scope_id":
				targets__[i__] = cvt__2

			case "text":
				targets__[i__] = &result__.Text

			case "class":
				targets__[i__] = &result__.Class

			case "scope_tag_key":
				targets__[i__] = &result__.ScopeTagKey

			case "scope_tag_value":
				targets__[i__] = &result__.ScopeTagValue

			case "period_start":
				targets__[i__] = cvt__7

			case "period_end":
				targets__[i__] = cvt__8

			case "tokens":
				targets__[i__] = &result__.Tokens

			case "removals":
				targets__[i__] = &result__.Removals

			case "updated_at":
				targets__[i__] = &result__.UpdatedAt

			case "topic":
				targets__[i__] = &result__.Topic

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

func (q *generatedObservationQueries) SelectObservationsOfFacts(ctx context.Context, partitionID int64, factIDs modelg.InValues) ([]*ObservationFact, error) {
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

	sqlText__ += "SELECT link.observation_id, link.fact_id FROM observation_facts link "
	sqlText__ += "JOIN observations ob ON ob.id = link.observation_id "
	sqlText__ += "WHERE ob.partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "AND link.fact_id IN ( "
	sqlText__ += collectErr__(factIDs.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += ") "
	sqlText__ += "ORDER BY link.fact_id, link.observation_id; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*ObservationFact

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

		var result__ ObservationFact

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "observation_id":
				targets__[i__] = &result__.ObservationID

			case "fact_id":
				targets__[i__] = &result__.FactID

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

func (q *generatedObservationQueries) TrimObservationArchive(ctx context.Context, going ObservationSelection, cap int64) error {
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

	sqlText__ += "DELETE FROM observation_archive "
	sqlText__ += "WHERE id IN ( "
	sqlText__ += "SELECT id FROM ( "
	sqlText__ += "SELECT a.id, row_number() OVER (PARTITION BY a.observation_id ORDER BY a.id DESC) AS place "
	sqlText__ += "FROM observation_archive a "
	sqlText__ += "WHERE a.observation_id IN (SELECT observations.id FROM observations WHERE "
	sqlText__ += collectErr__(going.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += ") "
	sqlText__ += ") "
	sqlText__ += "WHERE place > "
	sqlText__ += vars__.CreatePlaceholder("cap", cap)
	sqlText__ += " "
	sqlText__ += "); "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedObservationQueries) WriteObservationText(ctx context.Context, text string, periodStart optional.Optional[time.Time], periodEnd optional.Optional[time.Time], tokens int64, updatedAt time.Time, observationID int64) error {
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

	sqlText__ += "UPDATE observations "
	sqlText__ += "SET text = "
	sqlText__ += vars__.CreatePlaceholder("text", text)
	sqlText__ += " "
	sqlText__ += ", period_start = "
	sqlText__ += vars__.CreatePlaceholder("period_start", converters.Valuer(periodStart, func(src__ time.Time) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", period_end = "
	sqlText__ += vars__.CreatePlaceholder("period_end", converters.Valuer(periodEnd, func(src__ time.Time) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "tokens = "
	sqlText__ += vars__.CreatePlaceholder("tokens", tokens)
	sqlText__ += " "
	sqlText__ += ", updated_at = "
	sqlText__ += vars__.CreatePlaceholder("updated_at", updatedAt)
	sqlText__ += " "
	sqlText__ += "WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("observation_id", observationID)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}
