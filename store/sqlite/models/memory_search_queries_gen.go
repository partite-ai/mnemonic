// Generated source. DO NOT EDIT
package models

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/partite-ai/mnemonic/store/sqlite/converters"
	"github.com/partite-ai/modelg"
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

func (q *generatedMemorySearchQueries) IndexMemoryFacts(ctx context.Context, factIDs modelg.InValues) error {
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
	sqlText__ += "WHERE f.id IN ( "
	sqlText__ += collectErr__(factIDs.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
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

func (q *generatedMemorySearchQueries) SearchMemoryText(ctx context.Context, match string, partitionID int64, filter MemoryFilter, limit int64) ([]*MemoryHit, error) {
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
	sqlText__ += "bm25(memory_fts, 1.0, 0.1, 0.0, 0.0, 0.0) AS score "
	sqlText__ += "FROM memory_fts f "
	sqlText__ += "JOIN memory_search s ON s.id = f.rowid "
	sqlText__ += "WHERE memory_fts MATCH "
	sqlText__ += vars__.CreatePlaceholder("match", match)
	sqlText__ += " "
	sqlText__ += "AND s.partition = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "AND "
	sqlText__ += collectErr__(filter.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: "where"})) + " "
	sqlText__ += "ORDER BY bm25(memory_fts, 1.0, 0.1, 0.0, 0.0, 0.0) LIMIT "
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

func (q *generatedMemorySearchQueries) SelectRankAttributes(ctx context.Context, refs string, model string, dimensions int64, partitionID int64) ([]*RankAttributes, error) {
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
	sqlText__ += "SELECT json_extract(j.value, '$[0]' ) AS kind, json_extract(j.value, '$[1]' ) AS id "
	sqlText__ += "FROM json_each( "
	sqlText__ += vars__.CreatePlaceholder("refs", refs)
	sqlText__ += " "
	sqlText__ += ") j "
	sqlText__ += ") "
	sqlText__ += "SELECT 'chunk' AS subject_type, c.id AS subject_id, c.tokens AS tokens, d.said_at AS said, "
	sqlText__ += "'' AS origin, "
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
	sqlText__ += "SELECT 'fact' , f.id, f.tokens, f.observed_at, f.origin, 0 "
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
	sqlText__ += "'' , 0 "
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

func (q *generatedMemorySearchQueries) WriteMemoryText(ctx context.Context, id int64, body string, entities string, kind string, partition string) error {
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

	sqlText__ += "INSERT OR REPLACE INTO memory_fts (rowid, body, entities, kind, partition, conversation) "
	sqlText__ += "VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("id", id)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("body", body)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("entities", entities)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("kind", kind)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("partition", partition)
	sqlText__ += " "
	sqlText__ += ", '' ); "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedMemorySearchQueries) WriteMemoryTextOfFacts(ctx context.Context, factIDs modelg.InValues, kind string, partition string) error {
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
	sqlText__ += "SELECT id, text FROM facts WHERE id IN ( "
	sqlText__ += collectErr__(factIDs.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += ") "
	sqlText__ += "), "
	sqlText__ += "named AS ( "
	sqlText__ += "SELECT fe.fact_id, "
	sqlText__ += "group_concat(e.name, ' ' ORDER BY fe.entity_id) AS names, "
	sqlText__ += "group_concat( 'e' || fe.entity_id, ' ' ORDER BY fe.entity_id) AS tokens "
	sqlText__ += "FROM fact_entities fe "
	sqlText__ += "JOIN entities e ON e.id = fe.entity_id "
	sqlText__ += "WHERE fe.fact_id IN (SELECT id FROM written) "
	sqlText__ += "GROUP BY fe.fact_id "
	sqlText__ += ") "
	sqlText__ += "INSERT OR REPLACE INTO memory_fts (rowid, body, entities, kind, partition, conversation) "
	sqlText__ += "SELECT s.id, w.text || coalesce( ' ' || n.names, '' ), coalesce(n.tokens, '' ), "
	sqlText__ += vars__.CreatePlaceholder("kind", kind)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("partition", partition)
	sqlText__ += " "
	sqlText__ += ", '' "
	sqlText__ += "FROM written w "
	sqlText__ += "JOIN memory_search s ON s.fact_id = w.id "
	sqlText__ += "LEFT JOIN named n ON n.fact_id = w.id; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}
