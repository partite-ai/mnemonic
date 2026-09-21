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

type FactQueries struct {
	*generatedFactQueries
}

func NewFactQueries(db modelg.DB) FactQueries {
	return FactQueries{&generatedFactQueries{db}}
}

type generatedFactQueries struct {
	db modelg.DB
}

func (q *generatedFactQueries) getDb() modelg.DB {
	return q.db
}

var _ factQueries = (*generatedFactQueries)(nil)

func (q *generatedFactQueries) CountFacts(ctx context.Context, partitionID int64, origin optional.Optional[string], state optional.Optional[string], documentID optional.Optional[int64], conversation optional.Optional[string], tagKey optional.Optional[string], tagValue optional.Optional[string], search optional.Optional[string]) (int64, error) {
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

	sqlText__ += "SELECT count(*) FROM facts f "
	sqlText__ += "WHERE f.partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	if origin.HasValue() {
		sqlText__ += "AND f.origin = "
		sqlText__ += vars__.CreatePlaceholder("origin", converters.Valuer(origin, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	if state.HasValue() {
		sqlText__ += "AND f.state = "
		sqlText__ += vars__.CreatePlaceholder("state", converters.Valuer(state, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	if documentID.HasValue() {
		sqlText__ += "AND f.chunk_id IN (SELECT c.id FROM chunks c WHERE c.document_id = "
		sqlText__ += vars__.CreatePlaceholder("document_id", converters.Valuer(documentID, func(src__ int64) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
		sqlText__ += ") "
	}
	if conversation.HasValue() {
		sqlText__ += "AND f.chunk_id IN (SELECT c.id FROM chunks c "
		sqlText__ += "JOIN documents d ON d.id = c.document_id "
		sqlText__ += "WHERE d.conversation = "
		sqlText__ += vars__.CreatePlaceholder("conversation", converters.Valuer(conversation, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
		sqlText__ += ") "
	}
	if tagKey.HasValue() {
		sqlText__ += "AND EXISTS (SELECT 1 FROM fact_tags t "
		sqlText__ += "WHERE t.fact_id = f.id AND t.key = "
		sqlText__ += vars__.CreatePlaceholder("tag_key", converters.Valuer(tagKey, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
		sqlText__ += "AND t.value = "
		sqlText__ += vars__.CreatePlaceholder("tag_value", converters.Valuer(tagValue, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
		sqlText__ += ") "
	}
	if search.HasValue() {
		sqlText__ += "AND f.id IN (SELECT ms.fact_id FROM memory_search ms "
		sqlText__ += "WHERE ms.fact_id IS NOT NULL "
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

func (q *generatedFactQueries) CountReadFacts(ctx context.Context, partitionID int64) (int64, error) {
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

	sqlText__ += "SELECT count(*) FROM facts "
	sqlText__ += "WHERE partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "AND (consolidated_at IS NOT NULL OR refused_reason IS NOT NULL); "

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

func (q *generatedFactQueries) CountRefusedFacts(ctx context.Context, partitionID int64) (int64, error) {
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

	sqlText__ += "SELECT count(*) FROM facts "
	sqlText__ += "WHERE partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "AND refused_reason IS NOT NULL; "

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

func (q *generatedFactQueries) CountSelectedFacts(ctx context.Context, going FactSelection) (int64, error) {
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

	sqlText__ += "SELECT count(*) FROM facts WHERE "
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

func (q *generatedFactQueries) DeleteFacts(ctx context.Context, going FactSelection) error {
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

	sqlText__ += "DELETE FROM facts WHERE "
	sqlText__ += collectErr__(going.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedFactQueries) InsertFact(ctx context.Context, params *FactCreateParams) (*Fact, error) {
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

	sqlText__ += "INSERT INTO facts (partition_id, scope_id, chunk_id, text, class, origin, "
	sqlText__ += "observed_at, period_start, period_end, tokens, state, "
	sqlText__ += "scope_tag_key, scope_tag_value) "
	sqlText__ += "VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("partition_id", params.PartitionID)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("scope_id", converters.Valuer(params.ScopeID, func(src__ string) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("chunk_id", converters.Valuer(params.ChunkID, func(src__ int64) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("text", params.Text)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("class", params.Class)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("origin", params.Origin)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("observed_at", params.ObservedAt)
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
	sqlText__ += vars__.CreatePlaceholder("state", params.State)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("scope_tag_key", params.ScopeTagKey)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("scope_tag_value", params.ScopeTagValue)
	sqlText__ += " "
	sqlText__ += ") "
	sqlText__ += "RETURNING *; "

	var result__ Fact

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__2 := converters.Scanner(&result__.ScopeID, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__3 := converters.Scanner(&result__.ChunkID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__8 := converters.Scanner(&result__.PeriodStart, func(dst__ *time.Time) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__9 := converters.Scanner(&result__.PeriodEnd, func(dst__ *time.Time) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__10 := converters.Scanner(&result__.ConsolidatedAt, func(dst__ *time.Time) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__11 := converters.Scanner(&result__.RefusedReason, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__14 := converters.Scanner(&result__.MergedInto, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__15 := converters.Scanner(&result__.MergedReason, func(dst__ *string) sql.Scanner {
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

				case "chunk_id":
					targets__[i__] = cvt__3

				case "text":
					targets__[i__] = &result__.Text

				case "class":
					targets__[i__] = &result__.Class

				case "origin":
					targets__[i__] = &result__.Origin

				case "observed_at":
					targets__[i__] = &result__.ObservedAt

				case "period_start":
					targets__[i__] = cvt__8

				case "period_end":
					targets__[i__] = cvt__9

				case "consolidated_at":
					targets__[i__] = cvt__10

				case "refused_reason":
					targets__[i__] = cvt__11

				case "tokens":
					targets__[i__] = &result__.Tokens

				case "state":
					targets__[i__] = &result__.State

				case "merged_into":
					targets__[i__] = cvt__14

				case "merged_reason":
					targets__[i__] = cvt__15

				case "scope_tag_key":
					targets__[i__] = &result__.ScopeTagKey

				case "scope_tag_value":
					targets__[i__] = &result__.ScopeTagValue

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

func (q *generatedFactQueries) InsertFactEntities(ctx context.Context, links string) error {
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

	sqlText__ += "INSERT INTO fact_entities (fact_id, entity_id) "
	sqlText__ += "SELECT json_extract(j.value, '$[0]' ), json_extract(j.value, '$[1]' ) "
	sqlText__ += "FROM json_each( "
	sqlText__ += vars__.CreatePlaceholder("links", links)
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

func (q *generatedFactQueries) InsertFactTags(ctx context.Context, tags string) error {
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

	sqlText__ += "INSERT INTO fact_tags (fact_id, key, value) "
	sqlText__ += "SELECT json_extract(j.value, '$[0]' ), json_extract(j.value, '$[1]' ), json_extract(j.value, '$[2]' ) "
	sqlText__ += "FROM json_each( "
	sqlText__ += vars__.CreatePlaceholder("tags", tags)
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

func (q *generatedFactQueries) ListFacts(ctx context.Context, sort FactSort, order Order, partitionID int64, cursor optional.Optional[string], origin optional.Optional[string], state optional.Optional[string], documentID optional.Optional[int64], conversation optional.Optional[string], tagKey optional.Optional[string], tagValue optional.Optional[string], search optional.Optional[string], limit optional.Optional[int64]) (PagedRowSet[Fact, string], error) {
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
	sqlText__ += "f.*, "
	sqlText__ += collectErr__(sort.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += "AS __cursor, "
	sqlText__ += "lead(f.id) OVER (ORDER BY "
	sqlText__ += collectErr__(sort.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += collectErr__(order.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += ") IS NULL AS __last "
	sqlText__ += "FROM facts f "
	sqlText__ += "WHERE f.partition_id = "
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
	if origin.HasValue() {
		sqlText__ += "AND f.origin = "
		sqlText__ += vars__.CreatePlaceholder("origin", converters.Valuer(origin, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	if state.HasValue() {
		sqlText__ += "AND f.state = "
		sqlText__ += vars__.CreatePlaceholder("state", converters.Valuer(state, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	if documentID.HasValue() {
		sqlText__ += "AND f.chunk_id IN (SELECT c.id FROM chunks c WHERE c.document_id = "
		sqlText__ += vars__.CreatePlaceholder("document_id", converters.Valuer(documentID, func(src__ int64) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
		sqlText__ += ") "
	}
	if conversation.HasValue() {
		sqlText__ += "AND f.chunk_id IN (SELECT c.id FROM chunks c "
		sqlText__ += "JOIN documents d ON d.id = c.document_id "
		sqlText__ += "WHERE d.conversation = "
		sqlText__ += vars__.CreatePlaceholder("conversation", converters.Valuer(conversation, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
		sqlText__ += ") "
	}
	if tagKey.HasValue() {
		sqlText__ += "AND EXISTS (SELECT 1 FROM fact_tags t "
		sqlText__ += "WHERE t.fact_id = f.id AND t.key = "
		sqlText__ += vars__.CreatePlaceholder("tag_key", converters.Valuer(tagKey, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
		sqlText__ += "AND t.value = "
		sqlText__ += vars__.CreatePlaceholder("tag_value", converters.Valuer(tagValue, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
		sqlText__ += ") "
	}
	if search.HasValue() {
		sqlText__ += "AND f.id IN (SELECT ms.fact_id FROM memory_search ms "
		sqlText__ += "WHERE ms.fact_id IS NOT NULL "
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

	var allRows__ []*PagedRow[Fact, string]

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

		var result__ PagedRow[Fact, string]

		cvt__5 := converters.Scanner(&result__.Row.ScopeID, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__6 := converters.Scanner(&result__.Row.ChunkID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__11 := converters.Scanner(&result__.Row.PeriodStart, func(dst__ *time.Time) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__12 := converters.Scanner(&result__.Row.PeriodEnd, func(dst__ *time.Time) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__13 := converters.Scanner(&result__.Row.ConsolidatedAt, func(dst__ *time.Time) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__14 := converters.Scanner(&result__.Row.RefusedReason, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__17 := converters.Scanner(&result__.Row.MergedInto, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__18 := converters.Scanner(&result__.Row.MergedReason, func(dst__ *string) sql.Scanner {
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

			case "chunk_id":
				targets__[i__] = cvt__6

			case "text":
				targets__[i__] = &result__.Row.Text

			case "class":
				targets__[i__] = &result__.Row.Class

			case "origin":
				targets__[i__] = &result__.Row.Origin

			case "observed_at":
				targets__[i__] = &result__.Row.ObservedAt

			case "period_start":
				targets__[i__] = cvt__11

			case "period_end":
				targets__[i__] = cvt__12

			case "consolidated_at":
				targets__[i__] = cvt__13

			case "refused_reason":
				targets__[i__] = cvt__14

			case "tokens":
				targets__[i__] = &result__.Row.Tokens

			case "state":
				targets__[i__] = &result__.Row.State

			case "merged_into":
				targets__[i__] = cvt__17

			case "merged_reason":
				targets__[i__] = cvt__18

			case "scope_tag_key":
				targets__[i__] = &result__.Row.ScopeTagKey

			case "scope_tag_value":
				targets__[i__] = &result__.Row.ScopeTagValue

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

func (q *generatedFactQueries) MarkFactsConsolidated(ctx context.Context, at time.Time, factIDs modelg.InValues) error {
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

	sqlText__ += "UPDATE facts SET consolidated_at = "
	sqlText__ += vars__.CreatePlaceholder("at", at)
	sqlText__ += " "
	sqlText__ += "WHERE id IN ( "
	sqlText__ += collectErr__(factIDs.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += ") AND consolidated_at IS NULL; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedFactQueries) MarkFactsMerged(ctx context.Context, state string, merges string) error {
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

	sqlText__ += "UPDATE facts "
	sqlText__ += "SET state = "
	sqlText__ += vars__.CreatePlaceholder("state", state)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "merged_into = json_extract(m.value, '$[1]' ), "
	sqlText__ += "merged_reason = json_extract(m.value, '$[2]' ) "
	sqlText__ += "FROM json_each( "
	sqlText__ += vars__.CreatePlaceholder("merges", merges)
	sqlText__ += " "
	sqlText__ += ") m "
	sqlText__ += "WHERE facts.id = json_extract(m.value, '$[0]' ) AND facts.state <> "
	sqlText__ += vars__.CreatePlaceholder("state", state)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedFactQueries) MarkFactsPending(ctx context.Context, partitionID int64, factIDs modelg.InValues) error {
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

	sqlText__ += "UPDATE facts SET consolidated_at = NULL "
	sqlText__ += "WHERE partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "AND id IN ( "
	sqlText__ += collectErr__(factIDs.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += ") "
	sqlText__ += "AND consolidated_at IS NOT NULL AND refused_reason IS NULL; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedFactQueries) RefuseFactConsolidation(ctx context.Context, reason string, factID int64) error {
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

	sqlText__ += "UPDATE facts SET refused_reason = "
	sqlText__ += vars__.CreatePlaceholder("reason", reason)
	sqlText__ += " "
	sqlText__ += "WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("fact_id", factID)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedFactQueries) RelinkMerges(ctx context.Context, going FactSelection, merged string, active string) error {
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

	sqlText__ += "WITH RECURSIVE "
	sqlText__ += "going AS MATERIALIZED ( "
	sqlText__ += "SELECT id, state, merged_into FROM facts WHERE "
	sqlText__ += collectErr__(going.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += "), "
	sqlText__ += "chain (fact, at) AS ( "
	sqlText__ += "SELECT held.id, held.merged_into FROM facts held "
	sqlText__ += "WHERE held.merged_into IN (SELECT id FROM going) "
	sqlText__ += "AND held.state = "
	sqlText__ += vars__.CreatePlaceholder("merged", merged)
	sqlText__ += " "
	sqlText__ += "AND held.id NOT IN (SELECT id FROM going) "
	sqlText__ += "UNION "
	sqlText__ += "SELECT chain.fact, going.merged_into FROM chain "
	sqlText__ += "JOIN going ON going.id = chain.at "
	sqlText__ += "WHERE going.state = "
	sqlText__ += vars__.CreatePlaceholder("merged", merged)
	sqlText__ += " "
	sqlText__ += "AND going.merged_into IS NOT NULL "
	sqlText__ += "), "
	sqlText__ += "target (fact, into_fact) AS ( "
	sqlText__ += "SELECT fact, max(at) FILTER (WHERE at NOT IN (SELECT id FROM going)) "
	sqlText__ += "FROM chain "
	sqlText__ += "GROUP BY fact "
	sqlText__ += ") "
	sqlText__ += "UPDATE facts "
	sqlText__ += "SET merged_into = target.into_fact, "
	sqlText__ += "merged_reason = CASE WHEN target.into_fact IS NULL THEN NULL ELSE facts.merged_reason END, "
	sqlText__ += "state = CASE WHEN target.into_fact IS NULL THEN "
	sqlText__ += vars__.CreatePlaceholder("active", active)
	sqlText__ += " "
	sqlText__ += "ELSE facts.state END "
	sqlText__ += "FROM target "
	sqlText__ += "WHERE facts.id = target.fact; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedFactQueries) ResetAllFacts(ctx context.Context, partitionID int64) error {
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

	sqlText__ += "UPDATE facts SET refused_reason = NULL, consolidated_at = NULL "
	sqlText__ += "WHERE partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "AND (consolidated_at IS NOT NULL OR refused_reason IS NOT NULL); "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedFactQueries) ResetRefusedFacts(ctx context.Context, partitionID int64) error {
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

	sqlText__ += "UPDATE facts SET refused_reason = NULL, consolidated_at = NULL "
	sqlText__ += "WHERE partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "AND refused_reason IS NOT NULL; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedFactQueries) SelectFactEntities(ctx context.Context, factIDs modelg.InValues) ([]*FactEntity, error) {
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

	sqlText__ += "SELECT fact_id, entity_id FROM fact_entities "
	sqlText__ += "WHERE fact_id IN ( "
	sqlText__ += collectErr__(factIDs.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += ") "
	sqlText__ += "ORDER BY fact_id, entity_id; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*FactEntity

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

		var result__ FactEntity

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "fact_id":
				targets__[i__] = &result__.FactID

			case "entity_id":
				targets__[i__] = &result__.EntityID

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

func (q *generatedFactQueries) SelectFactTags(ctx context.Context, factIDs modelg.InValues) ([]*FactTag, error) {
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

	sqlText__ += "SELECT fact_id, key, value FROM fact_tags WHERE fact_id IN ( "
	sqlText__ += collectErr__(factIDs.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += ") ; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*FactTag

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

		var result__ FactTag

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "fact_id":
				targets__[i__] = &result__.FactID

			case "key":
				targets__[i__] = &result__.Key

			case "value":
				targets__[i__] = &result__.Value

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

func (q *generatedFactQueries) SelectFacts(ctx context.Context, partitionID int64, factIDs modelg.InValues) ([]*Fact, error) {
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

	sqlText__ += "SELECT * FROM facts "
	sqlText__ += "WHERE partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "AND id IN ( "
	sqlText__ += collectErr__(factIDs.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += ") ; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*Fact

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

		var result__ Fact

		cvt__2 := converters.Scanner(&result__.ScopeID, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__3 := converters.Scanner(&result__.ChunkID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__8 := converters.Scanner(&result__.PeriodStart, func(dst__ *time.Time) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__9 := converters.Scanner(&result__.PeriodEnd, func(dst__ *time.Time) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__10 := converters.Scanner(&result__.ConsolidatedAt, func(dst__ *time.Time) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__11 := converters.Scanner(&result__.RefusedReason, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__14 := converters.Scanner(&result__.MergedInto, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__15 := converters.Scanner(&result__.MergedReason, func(dst__ *string) sql.Scanner {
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

			case "chunk_id":
				targets__[i__] = cvt__3

			case "text":
				targets__[i__] = &result__.Text

			case "class":
				targets__[i__] = &result__.Class

			case "origin":
				targets__[i__] = &result__.Origin

			case "observed_at":
				targets__[i__] = &result__.ObservedAt

			case "period_start":
				targets__[i__] = cvt__8

			case "period_end":
				targets__[i__] = cvt__9

			case "consolidated_at":
				targets__[i__] = cvt__10

			case "refused_reason":
				targets__[i__] = cvt__11

			case "tokens":
				targets__[i__] = &result__.Tokens

			case "state":
				targets__[i__] = &result__.State

			case "merged_into":
				targets__[i__] = cvt__14

			case "merged_reason":
				targets__[i__] = cvt__15

			case "scope_tag_key":
				targets__[i__] = &result__.ScopeTagKey

			case "scope_tag_value":
				targets__[i__] = &result__.ScopeTagValue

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

func (q *generatedFactQueries) SelectFactsOfChunks(ctx context.Context, chunkIDs modelg.InValues, state string) ([]*Fact, error) {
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

	sqlText__ += "SELECT * FROM facts "
	sqlText__ += "WHERE chunk_id IN ( "
	sqlText__ += collectErr__(chunkIDs.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += ") AND state = "
	sqlText__ += vars__.CreatePlaceholder("state", state)
	sqlText__ += " "
	sqlText__ += "ORDER BY id; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*Fact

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

		var result__ Fact

		cvt__2 := converters.Scanner(&result__.ScopeID, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__3 := converters.Scanner(&result__.ChunkID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__8 := converters.Scanner(&result__.PeriodStart, func(dst__ *time.Time) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__9 := converters.Scanner(&result__.PeriodEnd, func(dst__ *time.Time) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__10 := converters.Scanner(&result__.ConsolidatedAt, func(dst__ *time.Time) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__11 := converters.Scanner(&result__.RefusedReason, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__14 := converters.Scanner(&result__.MergedInto, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__15 := converters.Scanner(&result__.MergedReason, func(dst__ *string) sql.Scanner {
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

			case "chunk_id":
				targets__[i__] = cvt__3

			case "text":
				targets__[i__] = &result__.Text

			case "class":
				targets__[i__] = &result__.Class

			case "origin":
				targets__[i__] = &result__.Origin

			case "observed_at":
				targets__[i__] = &result__.ObservedAt

			case "period_start":
				targets__[i__] = cvt__8

			case "period_end":
				targets__[i__] = cvt__9

			case "consolidated_at":
				targets__[i__] = cvt__10

			case "refused_reason":
				targets__[i__] = cvt__11

			case "tokens":
				targets__[i__] = &result__.Tokens

			case "state":
				targets__[i__] = &result__.State

			case "merged_into":
				targets__[i__] = cvt__14

			case "merged_reason":
				targets__[i__] = cvt__15

			case "scope_tag_key":
				targets__[i__] = &result__.ScopeTagKey

			case "scope_tag_value":
				targets__[i__] = &result__.ScopeTagValue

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

func (q *generatedFactQueries) SelectHighestFact(ctx context.Context, scopeID string) (int64, error) {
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

	sqlText__ += "SELECT coalesce(max(id), 0) AS id FROM facts WHERE scope_id = "
	sqlText__ += vars__.CreatePlaceholder("scope_id", scopeID)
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

func (q *generatedFactQueries) SelectUnconsolidatedFacts(ctx context.Context, model string, dimensions int64, scopeID string, class string, key string, value string, after int64, watermark int64, limit int64) ([]*UnconsolidatedFact, error) {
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

	sqlText__ += "SELECT f.*, e.embedding AS embedding "
	sqlText__ += "FROM facts f "
	sqlText__ += "LEFT JOIN embeddings e ON e.subject_type = 'fact' AND e.subject_id = f.id "
	sqlText__ += "AND e.model = "
	sqlText__ += vars__.CreatePlaceholder("model", model)
	sqlText__ += " "
	sqlText__ += "AND e.dimensions = "
	sqlText__ += vars__.CreatePlaceholder("dimensions", dimensions)
	sqlText__ += " "
	sqlText__ += "WHERE f.scope_id = "
	sqlText__ += vars__.CreatePlaceholder("scope_id", scopeID)
	sqlText__ += " "
	sqlText__ += "AND f.class = "
	sqlText__ += vars__.CreatePlaceholder("class", class)
	sqlText__ += " "
	sqlText__ += "AND f.scope_tag_key = "
	sqlText__ += vars__.CreatePlaceholder("key", key)
	sqlText__ += " "
	sqlText__ += "AND f.scope_tag_value = "
	sqlText__ += vars__.CreatePlaceholder("value", value)
	sqlText__ += " "
	sqlText__ += "AND f.consolidated_at IS NULL AND f.refused_reason IS NULL "
	sqlText__ += "AND f.id > "
	sqlText__ += vars__.CreatePlaceholder("after", after)
	sqlText__ += " "
	sqlText__ += "AND f.id <= "
	sqlText__ += vars__.CreatePlaceholder("watermark", watermark)
	sqlText__ += " "
	sqlText__ += "ORDER BY f.id LIMIT "
	sqlText__ += vars__.CreatePlaceholder("limit", limit)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*UnconsolidatedFact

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

		var result__ UnconsolidatedFact

		cvt__4 := converters.Scanner(&result__.Fact.ScopeID, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__5 := converters.Scanner(&result__.Fact.ChunkID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__10 := converters.Scanner(&result__.Fact.PeriodStart, func(dst__ *time.Time) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__11 := converters.Scanner(&result__.Fact.PeriodEnd, func(dst__ *time.Time) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__12 := converters.Scanner(&result__.Fact.ConsolidatedAt, func(dst__ *time.Time) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__13 := converters.Scanner(&result__.Fact.RefusedReason, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__16 := converters.Scanner(&result__.Fact.MergedInto, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__17 := converters.Scanner(&result__.Fact.MergedReason, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__1 := converters.Scanner(&result__.Embedding, func(dst__ *[]byte) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = &result__.Fact.ID

			case "partition_id":
				targets__[i__] = &result__.Fact.PartitionID

			case "scope_id":
				targets__[i__] = cvt__4

			case "chunk_id":
				targets__[i__] = cvt__5

			case "text":
				targets__[i__] = &result__.Fact.Text

			case "class":
				targets__[i__] = &result__.Fact.Class

			case "origin":
				targets__[i__] = &result__.Fact.Origin

			case "observed_at":
				targets__[i__] = &result__.Fact.ObservedAt

			case "period_start":
				targets__[i__] = cvt__10

			case "period_end":
				targets__[i__] = cvt__11

			case "consolidated_at":
				targets__[i__] = cvt__12

			case "refused_reason":
				targets__[i__] = cvt__13

			case "tokens":
				targets__[i__] = &result__.Fact.Tokens

			case "state":
				targets__[i__] = &result__.Fact.State

			case "merged_into":
				targets__[i__] = cvt__16

			case "merged_reason":
				targets__[i__] = cvt__17

			case "scope_tag_key":
				targets__[i__] = &result__.Fact.ScopeTagKey

			case "scope_tag_value":
				targets__[i__] = &result__.Fact.ScopeTagValue

			case "fact":
				targets__[i__] = &result__.Fact

			case "embedding":
				targets__[i__] = cvt__1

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
