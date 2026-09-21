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

type MemorySearchQueries struct {
	*generatedMemorySearchQueries
}

func NewMemorySearchQueries(db modelg.DB) MemorySearchQueries {
	return MemorySearchQueries{&generatedMemorySearchQueries{db}}
}

type generatedMemorySearchQueries struct {
	db modelg.DB
}

func (q *generatedMemorySearchQueries) getDb() modelg.DB {
	return q.db
}

var _ memorySearchQueries = (*generatedMemorySearchQueries)(nil)

func (q *generatedMemorySearchQueries) CreateBM25Index(ctx context.Context, name SQLName, over SQLName, config SQLName) error {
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

	sqlText__ += "CREATE INDEX IF NOT EXISTS "
	sqlText__ += collectErr__(name.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: "raw"})) + " "
	sqlText__ += "ON memory_search "
	sqlText__ += "USING bm25 (( "
	sqlText__ += collectErr__(over.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: "raw"})) + " "
	sqlText__ += ") ) WITH (text_config = "
	sqlText__ += collectErr__(config.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: "raw"})) + " "
	sqlText__ += ") ; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedMemorySearchQueries) CreateLexemeIndex(ctx context.Context, name SQLName, column SQLName) error {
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

	sqlText__ += "CREATE INDEX IF NOT EXISTS "
	sqlText__ += collectErr__(name.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: "raw"})) + " "
	sqlText__ += "ON memory_search USING gin ( "
	sqlText__ += collectErr__(column.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: "raw"})) + " "
	sqlText__ += ") ; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedMemorySearchQueries) CreateLexemes(ctx context.Context, column SQLName, computed SQLName) error {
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

	sqlText__ += "ALTER TABLE memory_search ADD COLUMN IF NOT EXISTS "
	sqlText__ += collectErr__(column.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: "raw"})) + " "
	sqlText__ += "tsvector NOT NULL "
	sqlText__ += "GENERATED ALWAYS AS ( "
	sqlText__ += collectErr__(computed.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: "raw"})) + " "
	sqlText__ += ") STORED; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedMemorySearchQueries) DropBM25Index(ctx context.Context, name SQLName) error {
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

	sqlText__ += "DROP INDEX IF EXISTS "
	sqlText__ += collectErr__(name.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: "raw"})) + " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedMemorySearchQueries) DropLexemes(ctx context.Context, column SQLName) error {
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

	sqlText__ += "ALTER TABLE memory_search DROP COLUMN IF EXISTS "
	sqlText__ += collectErr__(column.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: "raw"})) + " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedMemorySearchQueries) IndexMemoryFacts(ctx context.Context, factIDs IDs) error {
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

	sqlText__ += "INSERT INTO memory_search (fact_id, kind, partition, class) "
	sqlText__ += "SELECT f.id, 'fact' , f.partition_id, f.class "
	sqlText__ += "FROM facts f "
	sqlText__ += "WHERE f.id = ANY( "
	sqlText__ += vars__.CreatePlaceholder("fact_ids", factIDs)
	sqlText__ += " "
	sqlText__ += ") "
	sqlText__ += "ON CONFLICT (fact_id) WHERE fact_id IS NOT NULL "
	sqlText__ += "DO UPDATE SET class = excluded.class; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedMemorySearchQueries) IndexMemoryObservation(ctx context.Context, observationID int64, partition int64, class string) (int64, error) {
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

	sqlText__ += "INSERT INTO memory_search (observation_id, kind, partition, class) "
	sqlText__ += "VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("observation_id", observationID)
	sqlText__ += " "
	sqlText__ += ", 'observation' , "
	sqlText__ += vars__.CreatePlaceholder("partition", partition)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("class", class)
	sqlText__ += " "
	sqlText__ += ") "
	sqlText__ += "ON CONFLICT (observation_id) WHERE observation_id IS NOT NULL "
	sqlText__ += "DO UPDATE SET class = excluded.class "
	sqlText__ += "RETURNING id; "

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

func (q *generatedMemorySearchQueries) SearchMemoryBM25(ctx context.Context, words string, bodyIndex string, partitionID int64, kinds Names, conversation optional.Optional[string], filter MemoryFilter, limit int64, seeds string, linksIndex string, linkWeight float64) ([]*MemoryHit, error) {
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

	sqlText__ += "WITH words AS MATERIALIZED ( "
	sqlText__ += "SELECT s.id AS id, "
	sqlText__ += "s.body <@> to_bm25query( "
	sqlText__ += vars__.CreatePlaceholder("words", words)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("body_index", bodyIndex)
	sqlText__ += " "
	sqlText__ += ") AS score "
	sqlText__ += "FROM memory_search s "
	sqlText__ += "WHERE s.partition = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "AND s.kind = ANY( "
	sqlText__ += vars__.CreatePlaceholder("kinds", kinds)
	sqlText__ += " "
	sqlText__ += ") "
	if conversation.HasValue() {
		sqlText__ += "AND (s.chunk_id IS NULL OR s.conversation = "
		sqlText__ += vars__.CreatePlaceholder("conversation", converters.Valuer(conversation, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
		sqlText__ += ") "
	}
	sqlText__ += "AND "
	sqlText__ += collectErr__(filter.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: "where"})) + " "
	sqlText__ += "ORDER BY s.body <@> to_bm25query( "
	sqlText__ += vars__.CreatePlaceholder("words", words)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("body_index", bodyIndex)
	sqlText__ += " "
	sqlText__ += ") "
	sqlText__ += "LIMIT "
	sqlText__ += vars__.CreatePlaceholder("limit", limit)
	sqlText__ += " "
	sqlText__ += "), "
	sqlText__ += "linked AS MATERIALIZED ( "
	sqlText__ += "SELECT s.id AS id, "
	sqlText__ += "(s.links || ' eall' ) <@> to_bm25query( "
	sqlText__ += vars__.CreatePlaceholder("seeds", seeds)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("links_index", linksIndex)
	sqlText__ += " "
	sqlText__ += ") AS score "
	sqlText__ += "FROM memory_search s "
	sqlText__ += "WHERE s.partition = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "AND s.kind = ANY( "
	sqlText__ += vars__.CreatePlaceholder("kinds", kinds)
	sqlText__ += " "
	sqlText__ += ") "
	if conversation.HasValue() {
		sqlText__ += "AND (s.chunk_id IS NULL OR s.conversation = "
		sqlText__ += vars__.CreatePlaceholder("conversation", converters.Valuer(conversation, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
		sqlText__ += ") "
	}
	sqlText__ += "AND "
	sqlText__ += collectErr__(filter.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: "where"})) + " "
	sqlText__ += "ORDER BY (s.links || ' eall' ) <@> to_bm25query( "
	sqlText__ += vars__.CreatePlaceholder("seeds", seeds)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("links_index", linksIndex)
	sqlText__ += " "
	sqlText__ += ") "
	sqlText__ += "LIMIT "
	sqlText__ += vars__.CreatePlaceholder("limit", limit)
	sqlText__ += " "
	sqlText__ += ") "
	sqlText__ += "SELECT s.kind AS kind, coalesce(s.fact_id, s.observation_id, s.chunk_id) AS record_id, "
	sqlText__ += "coalesce(w.score, 0) + "
	sqlText__ += vars__.CreatePlaceholder("link_weight", linkWeight)
	sqlText__ += " "
	sqlText__ += "* coalesce(l.score, 0) AS score "
	sqlText__ += "FROM (SELECT id, score FROM words WHERE score < 0) w "
	sqlText__ += "FULL OUTER JOIN (SELECT id, score FROM linked WHERE score < 0) l ON l.id = w.id "
	sqlText__ += "JOIN memory_search s ON s.id = coalesce(w.id, l.id) "
	sqlText__ += "ORDER BY coalesce(w.score, 0) + "
	sqlText__ += vars__.CreatePlaceholder("link_weight", linkWeight)
	sqlText__ += " "
	sqlText__ += "* coalesce(l.score, 0), s.id "
	sqlText__ += "LIMIT "
	sqlText__ += vars__.CreatePlaceholder("limit", limit)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*MemoryHit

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

		var result__ MemoryHit

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "kind":
				targets__[i__] = &result__.Kind

			case "record_id":
				targets__[i__] = &result__.RecordID

			case "score":
				targets__[i__] = &result__.Score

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

func (q *generatedMemorySearchQueries) SearchMemoryText(ctx context.Context, match string, partitionID int64, kinds Names, conversation optional.Optional[string], filter MemoryFilter, limit int64) ([]*MemoryHit, error) {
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

	sqlText__ += "SELECT s.kind AS kind, coalesce(s.fact_id, s.observation_id, s.chunk_id) AS record_id, "
	sqlText__ += "ts_rank_cd( '{0, 0, 0.1, 1.0}' , s.search, ( "
	sqlText__ += vars__.CreatePlaceholder("match", match)
	sqlText__ += " "
	sqlText__ += ") ::tsquery, 1) AS score "
	sqlText__ += "FROM memory_search s "
	sqlText__ += "WHERE s.search @@ ( "
	sqlText__ += vars__.CreatePlaceholder("match", match)
	sqlText__ += " "
	sqlText__ += ") ::tsquery "
	sqlText__ += "AND s.partition = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "AND s.kind = ANY( "
	sqlText__ += vars__.CreatePlaceholder("kinds", kinds)
	sqlText__ += " "
	sqlText__ += ") "
	if conversation.HasValue() {
		sqlText__ += "AND (s.chunk_id IS NULL OR s.conversation = "
		sqlText__ += vars__.CreatePlaceholder("conversation", converters.Valuer(conversation, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
		sqlText__ += ") "
	}
	sqlText__ += "AND "
	sqlText__ += collectErr__(filter.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: "where"})) + " "
	sqlText__ += "ORDER BY ts_rank_cd( '{0, 0, 0.1, 1.0}' , s.search, ( "
	sqlText__ += vars__.CreatePlaceholder("match", match)
	sqlText__ += " "
	sqlText__ += ") ::tsquery, 1) DESC, s.id "
	sqlText__ += "LIMIT "
	sqlText__ += vars__.CreatePlaceholder("limit", limit)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*MemoryHit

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

		var result__ MemoryHit

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "kind":
				targets__[i__] = &result__.Kind

			case "record_id":
				targets__[i__] = &result__.RecordID

			case "score":
				targets__[i__] = &result__.Score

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

func (q *generatedMemorySearchQueries) SelectMissingExtensions(ctx context.Context, names Names) (Names, error) {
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

	sqlText__ += "SELECT w.name AS name "
	sqlText__ += "FROM unnest(( "
	sqlText__ += vars__.CreatePlaceholder("names", names)
	sqlText__ += " "
	sqlText__ += ") ::text[]) WITH ORDINALITY AS w(name, at) "
	sqlText__ += "WHERE NOT EXISTS (SELECT 1 FROM pg_extension e WHERE e.extname = w.name) "
	sqlText__ += "ORDER BY w.at; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []string

	rowItr__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	var targets__ []any
	for row__, err__ := range rowItr__ {
		if err__ != nil {
			return nil, err__
		}

		var result__ string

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

func (q *generatedMemorySearchQueries) SelectRankAttributes(ctx context.Context, kinds Names, recordIDs IDs, model string, dimensions int64, partitionID int64) ([]*RankAttributes, error) {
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

	sqlText__ += "WITH refs AS MATERIALIZED ( "
	sqlText__ += "SELECT r.kind, r.id "
	sqlText__ += "FROM unnest(( "
	sqlText__ += vars__.CreatePlaceholder("kinds", kinds)
	sqlText__ += " "
	sqlText__ += ") ::text[], "
	sqlText__ += "( "
	sqlText__ += vars__.CreatePlaceholder("record_ids", recordIDs)
	sqlText__ += " "
	sqlText__ += ") ::bigint[]) AS r(kind, id) "
	sqlText__ += ") "
	sqlText__ += "SELECT 'chunk' AS subject_type, c.id AS subject_id, c.tokens AS tokens, "
	sqlText__ += "d.said_at AS said, '' AS origin, "
	sqlText__ += "EXISTS (SELECT 1 FROM embeddings e "
	sqlText__ += "WHERE e.subject_type = 'chunk' AND e.subject_id = c.id "
	sqlText__ += "AND e.model = "
	sqlText__ += vars__.CreatePlaceholder("model", model)
	sqlText__ += " "
	sqlText__ += "AND e.dimensions = "
	sqlText__ += vars__.CreatePlaceholder("dimensions", dimensions)
	sqlText__ += " "
	sqlText__ += ") AS embedded "
	sqlText__ += "FROM refs r "
	sqlText__ += "JOIN chunks c ON c.id = r.id "
	sqlText__ += "JOIN documents d ON d.id = c.document_id AND d.partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "WHERE r.kind = 'chunk' "
	sqlText__ += "UNION ALL "
	sqlText__ += "SELECT 'fact' , f.id, f.tokens, f.observed_at, f.origin, false "
	sqlText__ += "FROM refs r "
	sqlText__ += "JOIN facts f ON f.id = r.id AND f.partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "WHERE r.kind = 'fact' "
	sqlText__ += "UNION ALL "
	sqlText__ += "SELECT 'observation' , o.id, o.tokens, "
	sqlText__ += "coalesce((SELECT max(held.observed_at) FROM observation_facts link "
	sqlText__ += "JOIN facts held ON held.id = link.fact_id "
	sqlText__ += "WHERE link.observation_id = o.id AND held.observed_at IS NOT NULL), "
	sqlText__ += "o.updated_at), "
	sqlText__ += "'' , false "
	sqlText__ += "FROM refs r "
	sqlText__ += "JOIN observations o ON o.id = r.id AND o.partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "WHERE r.kind = 'observation' ; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*RankAttributes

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

		var result__ RankAttributes

		cvt__3 := converters.Scanner(&result__.Said, func(dst__ *time.Time) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "subject_type":
				targets__[i__] = &result__.SubjectType

			case "subject_id":
				targets__[i__] = &result__.SubjectID

			case "tokens":
				targets__[i__] = &result__.Tokens

			case "said":
				targets__[i__] = cvt__3

			case "origin":
				targets__[i__] = &result__.Origin

			case "embedded":
				targets__[i__] = &result__.Embedded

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

func (q *generatedMemorySearchQueries) SelectTextIndexesBuilt(ctx context.Context, names Names) (bool, error) {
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

	sqlText__ += "SELECT count(*) = coalesce(array_length(( "
	sqlText__ += vars__.CreatePlaceholder("names", names)
	sqlText__ += " "
	sqlText__ += ") ::text[], 1), 0) AS built "
	sqlText__ += "FROM pg_class c "
	sqlText__ += "JOIN pg_index i ON i.indexrelid = c.oid "
	sqlText__ += "WHERE c.relname = ANY(( "
	sqlText__ += vars__.CreatePlaceholder("names", names)
	sqlText__ += " "
	sqlText__ += ") ::text[]) AND c.relkind = 'i' AND i.indisvalid; "

	var result__ bool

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

func (q *generatedMemorySearchQueries) SelectTextSearchConfig(ctx context.Context, config string) (optional.Optional[string], error) {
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

	sqlText__ += "SELECT quote_literal(quote_ident(n.nspname) || '.' || quote_ident(c.cfgname)) AS name "
	sqlText__ += "FROM pg_ts_config c "
	sqlText__ += "JOIN pg_namespace n ON n.oid = c.cfgnamespace "
	sqlText__ += "WHERE c.cfgname = "
	sqlText__ += vars__.CreatePlaceholder("config", config)
	sqlText__ += " "
	sqlText__ += "ORDER BY pg_catalog.pg_ts_config_is_visible(c.oid) DESC "
	sqlText__ += "LIMIT 1; "

	var result__ optional.Optional[string]

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__ := converters.Scanner(&result__, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	var targets__ []any

	for row__, err__ := range rowIter__ {
		if err__ != nil {
			return result__, err__
		}

		if targets__ == nil {

			targets__ = []any{

				cvt__,
			}

		}

		if err := row__.Scan(targets__...); err != nil {
			return result__, err
		}
		return result__, nil
	}

	return result__, sql.ErrNoRows

}

func (q *generatedMemorySearchQueries) WriteMemoryText(ctx context.Context, id int64, body string, entities string) error {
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

	sqlText__ += "UPDATE memory_search "
	sqlText__ += "SET body = "
	sqlText__ += vars__.CreatePlaceholder("body", body)
	sqlText__ += " "
	sqlText__ += ", links = "
	sqlText__ += vars__.CreatePlaceholder("entities", entities)
	sqlText__ += " "
	sqlText__ += "WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("id", id)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedMemorySearchQueries) WriteMemoryTextOfFacts(ctx context.Context, factIDs IDs) error {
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

	sqlText__ += "WITH "
	sqlText__ += "written AS MATERIALIZED ( "
	sqlText__ += "SELECT id, text FROM facts WHERE id = ANY( "
	sqlText__ += vars__.CreatePlaceholder("fact_ids", factIDs)
	sqlText__ += " "
	sqlText__ += ") "
	sqlText__ += "), "
	sqlText__ += "named AS ( "
	sqlText__ += "SELECT fe.fact_id, "
	sqlText__ += "string_agg(e.name, ' ' ORDER BY fe.entity_id) AS names, "
	sqlText__ += "string_agg( 'e' || fe.entity_id::text, ' ' ORDER BY fe.entity_id) AS tokens "
	sqlText__ += "FROM fact_entities fe "
	sqlText__ += "JOIN entities e ON e.id = fe.entity_id "
	sqlText__ += "WHERE fe.fact_id IN (SELECT id FROM written) "
	sqlText__ += "GROUP BY fe.fact_id "
	sqlText__ += ") "
	sqlText__ += "UPDATE memory_search s "
	sqlText__ += "SET body = w.text || coalesce( ' ' || n.names, '' ), "
	sqlText__ += "links = coalesce(n.tokens, '' ) "
	sqlText__ += "FROM written w "
	sqlText__ += "LEFT JOIN named n ON n.fact_id = w.id "
	sqlText__ += "WHERE s.fact_id = w.id; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}
