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

type ExtractionQueries struct {
	*generatedExtractionQueries
}

func NewExtractionQueries(db modelg.DB) ExtractionQueries {
	return ExtractionQueries{&generatedExtractionQueries{db}}
}

type generatedExtractionQueries struct {
	db modelg.DB
}

func (q *generatedExtractionQueries) getDb() modelg.DB {
	return q.db
}

var _ extractionQueries = (*generatedExtractionQueries)(nil)

func (q *generatedExtractionQueries) AssignExtractionBatches(ctx context.Context, scopes string, chunks int64, tokens int64) error {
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
	sqlText__ += "scopes AS ( "
	sqlText__ += "SELECT s.id, s.kind, s.key, "
	sqlText__ += "s.match AS match_key, "
	sqlText__ += "s.instructions AS extraction_instructions, "
	sqlText__ += "s.model AS extraction_model, "
	sqlText__ += "coalesce(s.labels::text, '' ) AS labels "
	sqlText__ += "FROM jsonb_to_recordset(( "
	sqlText__ += vars__.CreatePlaceholder("scopes", scopes)
	sqlText__ += " "
	sqlText__ += ") ::jsonb) "
	sqlText__ += "AS s(id text, kind bigint, key text, match text, "
	sqlText__ += "instructions text, model text, labels jsonb) "
	sqlText__ += "), "
	sqlText__ += "calls AS MATERIALIZED ( "
	sqlText__ += "SELECT id AS scope_id, "
	sqlText__ += "min(id) OVER ( "
	sqlText__ += "PARTITION BY extraction_instructions, extraction_model, "
	sqlText__ += "CASE WHEN labels::text IN ( '' , '[]' , 'null' ) THEN '' "
	sqlText__ += "ELSE labels::text END "
	sqlText__ += ") AS call_id "
	sqlText__ += "FROM scopes "
	sqlText__ += "), "
	sqlText__ += "waiting AS MATERIALIZED ( "
	sqlText__ += "SELECT p.chunk_id, p.scope_id, k.call_id, c.document_id, c.idx, c.tokens, "
	sqlText__ += "d.partition_id, d.conversation, d.sequence "
	sqlText__ += "FROM pending_extraction p "
	sqlText__ += "JOIN calls k ON k.scope_id = p.scope_id "
	sqlText__ += "JOIN chunks c ON c.id = p.chunk_id "
	sqlText__ += "JOIN documents d ON d.id = c.document_id "
	sqlText__ += "WHERE p.job_id IS NULL "
	sqlText__ += "), "
	sqlText__ += "groups AS MATERIALIZED ( "
	sqlText__ += "SELECT chunk_id, call_id, document_id, idx, tokens, partition_id, conversation, sequence, "
	sqlText__ += "CASE WHEN conversation = '' THEN document_id ELSE 0 END AS lone, "
	sqlText__ += "string_agg(scope_id::text, ',' ORDER BY scope_id) AS scopes, "
	sqlText__ += "row_number() OVER ( "
	sqlText__ += "ORDER BY partition_id, conversation, sequence, document_id, idx, call_id "
	sqlText__ += ") AS read_at "
	sqlText__ += "FROM waiting "
	sqlText__ += "GROUP BY chunk_id, call_id, document_id, idx, tokens, partition_id, conversation, sequence "
	sqlText__ += "), "
	sqlText__ += "runs AS MATERIALIZED ( "
	sqlText__ += "SELECT g.*, "
	sqlText__ += "min(read_at) OVER (PARTITION BY partition_id, lone, conversation, scopes) AS run_at, "
	sqlText__ += "lag(document_id) OVER run AS prev_document, "
	sqlText__ += "lag(idx) OVER run AS prev_idx, "
	sqlText__ += "lag(sequence) OVER run AS prev_sequence "
	sqlText__ += "FROM groups g "
	sqlText__ += "WINDOW run AS ( "
	sqlText__ += "PARTITION BY partition_id, lone, conversation, scopes "
	sqlText__ += "ORDER BY sequence, document_id, idx "
	sqlText__ += ") "
	sqlText__ += "), "
	sqlText__ += "steps AS MATERIALIZED ( "
	sqlText__ += "SELECT r.chunk_id, r.call_id, r.scopes, r.tokens, "
	sqlText__ += "row_number() OVER (ORDER BY r.run_at, r.sequence, r.document_id, r.idx) AS step, "
	sqlText__ += "CASE "
	sqlText__ += "WHEN r.prev_document IS NULL THEN false "
	sqlText__ += "WHEN r.prev_document = r.document_id THEN r.idx = r.prev_idx + 1 "
	sqlText__ += "ELSE r.idx = 0 "
	sqlText__ += "AND NOT EXISTS ( "
	sqlText__ += "SELECT 1 FROM chunks later "
	sqlText__ += "WHERE later.document_id = r.prev_document AND later.idx > r.prev_idx "
	sqlText__ += ") "
	sqlText__ += "AND NOT EXISTS ( "
	sqlText__ += "SELECT 1 FROM documents m "
	sqlText__ += "WHERE m.partition_id = r.partition_id "
	sqlText__ += "AND m.conversation = r.conversation "
	sqlText__ += "AND m.sequence BETWEEN r.prev_sequence AND r.sequence "
	sqlText__ += "AND (m.sequence, m.id) > (r.prev_sequence, r.prev_document) "
	sqlText__ += "AND (m.sequence, m.id) < (r.sequence, r.document_id) "
	sqlText__ += ") "
	sqlText__ += "END AS follows "
	sqlText__ += "FROM runs r "
	sqlText__ += "), "
	sqlText__ += "walk (step, head, chunks, tokens) AS ( "
	sqlText__ += "SELECT step, step, 1::bigint, tokens FROM steps WHERE step = 1 "
	sqlText__ += "UNION ALL "
	sqlText__ += "SELECT s.step, "
	sqlText__ += "CASE WHEN s.follows AND w.chunks < "
	sqlText__ += vars__.CreatePlaceholder("chunks", chunks)
	sqlText__ += " "
	sqlText__ += "AND w.tokens < "
	sqlText__ += vars__.CreatePlaceholder("tokens", tokens)
	sqlText__ += " "
	sqlText__ += "THEN w.head ELSE s.step END, "
	sqlText__ += "CASE WHEN s.follows AND w.chunks < "
	sqlText__ += vars__.CreatePlaceholder("chunks", chunks)
	sqlText__ += " "
	sqlText__ += "AND w.tokens < "
	sqlText__ += vars__.CreatePlaceholder("tokens", tokens)
	sqlText__ += " "
	sqlText__ += "THEN w.chunks + 1 ELSE 1::bigint END, "
	sqlText__ += "CASE WHEN s.follows AND w.chunks < "
	sqlText__ += vars__.CreatePlaceholder("chunks", chunks)
	sqlText__ += " "
	sqlText__ += "AND w.tokens < "
	sqlText__ += vars__.CreatePlaceholder("tokens", tokens)
	sqlText__ += " "
	sqlText__ += "THEN w.tokens + s.tokens ELSE s.tokens END "
	sqlText__ += "FROM walk w "
	sqlText__ += "JOIN steps s ON s.step = w.step + 1 "
	sqlText__ += "), "
	sqlText__ += "kept AS ( "
	sqlText__ += "SELECT w.step, h.chunk_id AS head_chunk, h.scopes AS head_scopes "
	sqlText__ += "FROM walk w "
	sqlText__ += "JOIN steps h ON h.step = w.head "
	sqlText__ += "), "
	sqlText__ += "assigned AS ( "
	sqlText__ += "SELECT wt.chunk_id, wt.scope_id, "
	sqlText__ += "'extract:' || k.head_chunk::text || ':' || k.head_scopes AS batch_key "
	sqlText__ += "FROM kept k "
	sqlText__ += "JOIN steps s ON s.step = k.step "
	sqlText__ += "JOIN waiting wt ON wt.chunk_id = s.chunk_id AND wt.call_id = s.call_id "
	sqlText__ += ") "
	sqlText__ += "UPDATE pending_extraction SET batch_key = assigned.batch_key "
	sqlText__ += "FROM assigned "
	sqlText__ += "WHERE pending_extraction.chunk_id = assigned.chunk_id "
	sqlText__ += "AND pending_extraction.scope_id = assigned.scope_id; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedExtractionQueries) AssignMergeBatches(ctx context.Context, scopes string) error {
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
	sqlText__ += "scopes AS ( "
	sqlText__ += "SELECT s.id, s.kind, s.key, "
	sqlText__ += "s.match AS match_key, "
	sqlText__ += "s.instructions AS extraction_instructions, "
	sqlText__ += "s.model AS extraction_model, "
	sqlText__ += "coalesce(s.labels::text, '' ) AS labels "
	sqlText__ += "FROM jsonb_to_recordset(( "
	sqlText__ += vars__.CreatePlaceholder("scopes", scopes)
	sqlText__ += " "
	sqlText__ += ") ::jsonb) "
	sqlText__ += "AS s(id text, kind bigint, key text, match text, "
	sqlText__ += "instructions text, model text, labels jsonb) "
	sqlText__ += "), "
	sqlText__ += "settled AS MATERIALIZED ( "
	sqlText__ += "SELECT x.fact_id, x.chunk_id, f.scope_id, d.partition_id, d.conversation, "
	sqlText__ += "row_number() OVER ( "
	sqlText__ += "ORDER BY d.partition_id, f.scope_id, d.conversation, d.sequence, d.id, c.idx, x.fact_id "
	sqlText__ += ") AS read_at "
	sqlText__ += "FROM extraction_conflict x "
	sqlText__ += "JOIN facts f ON f.id = x.fact_id "
	sqlText__ += "JOIN scopes s ON s.id = f.scope_id "
	sqlText__ += "JOIN chunks c ON c.id = x.chunk_id "
	sqlText__ += "JOIN documents d ON d.id = c.document_id "
	sqlText__ += "WHERE x.job_id IS NULL "
	sqlText__ += "AND f.scope_id IS NOT NULL "
	sqlText__ += "AND NOT EXISTS ( "
	sqlText__ += "SELECT 1 FROM pending_extraction p "
	sqlText__ += "WHERE p.chunk_id = x.chunk_id AND p.scope_id = f.scope_id "
	sqlText__ += ") "
	sqlText__ += "), "
	sqlText__ += "heads AS ( "
	sqlText__ += "SELECT partition_id, scope_id, conversation, min(read_at) AS head_at "
	sqlText__ += "FROM settled "
	sqlText__ += "GROUP BY partition_id, scope_id, conversation "
	sqlText__ += "), "
	sqlText__ += "assigned AS ( "
	sqlText__ += "SELECT s.fact_id, s.chunk_id, "
	sqlText__ += "'merge_facts:' || h.fact_id::text || ':' || h.chunk_id::text AS batch_key "
	sqlText__ += "FROM heads hd "
	sqlText__ += "JOIN settled h ON h.read_at = hd.head_at "
	sqlText__ += "JOIN settled s ON s.partition_id = hd.partition_id "
	sqlText__ += "AND s.scope_id = hd.scope_id "
	sqlText__ += "AND s.conversation = hd.conversation "
	sqlText__ += ") "
	sqlText__ += "UPDATE extraction_conflict SET batch_key = assigned.batch_key "
	sqlText__ += "FROM assigned "
	sqlText__ += "WHERE extraction_conflict.fact_id = assigned.fact_id "
	sqlText__ += "AND extraction_conflict.chunk_id = assigned.chunk_id; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedExtractionQueries) DeleteExtractionConflicts(ctx context.Context, factIDs IDs, chunkIDs IDs) error {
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

	sqlText__ += "DELETE FROM extraction_conflict "
	sqlText__ += "WHERE (fact_id, chunk_id) IN ( "
	sqlText__ += "SELECT x.fact_id, x.chunk_id "
	sqlText__ += "FROM unnest(( "
	sqlText__ += vars__.CreatePlaceholder("fact_ids", factIDs)
	sqlText__ += " "
	sqlText__ += ") ::bigint[], "
	sqlText__ += "( "
	sqlText__ += vars__.CreatePlaceholder("chunk_ids", chunkIDs)
	sqlText__ += " "
	sqlText__ += ") ::bigint[]) AS x(fact_id, chunk_id) "
	sqlText__ += "); "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedExtractionQueries) DeletePendingExtraction(ctx context.Context, chunkIDs IDs, scopeIDs Names) error {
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

	sqlText__ += "DELETE FROM pending_extraction "
	sqlText__ += "WHERE chunk_id = ANY( "
	sqlText__ += vars__.CreatePlaceholder("chunk_ids", chunkIDs)
	sqlText__ += " "
	sqlText__ += ") AND scope_id = ANY( "
	sqlText__ += vars__.CreatePlaceholder("scope_ids", scopeIDs)
	sqlText__ += " "
	sqlText__ += ") ; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedExtractionQueries) DeleteScopeExtractionJobs(ctx context.Context, scopeID string) error {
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

func (q *generatedExtractionQueries) DeleteScopeFacts(ctx context.Context, scopeID string) error {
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

func (q *generatedExtractionQueries) DeleteScopeMergeJobs(ctx context.Context, scopeID string) error {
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

func (q *generatedExtractionQueries) DeleteScopeObservations(ctx context.Context, scopeID string) error {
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

func (q *generatedExtractionQueries) DeleteScopePendingExtraction(ctx context.Context, scopeID string) error {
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

func (q *generatedExtractionQueries) HoldPlannedExtraction(ctx context.Context) error {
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

	sqlText__ += "UPDATE pending_extraction SET job_id = j.id, batch_key = NULL "
	sqlText__ += "FROM jobs j "
	sqlText__ += "WHERE pending_extraction.batch_key IS NOT NULL "
	sqlText__ += "AND j.unique_key = pending_extraction.batch_key; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedExtractionQueries) HoldPlannedMerges(ctx context.Context) error {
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

	sqlText__ += "UPDATE extraction_conflict SET job_id = j.id, batch_key = NULL "
	sqlText__ += "FROM jobs j "
	sqlText__ += "WHERE extraction_conflict.batch_key IS NOT NULL "
	sqlText__ += "AND j.unique_key = extraction_conflict.batch_key; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedExtractionQueries) InsertBackfillPendingExtraction(ctx context.Context, scopes string, partitionID int64, from optional.Optional[time.Time], createdAt time.Time) error {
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

	sqlText__ += "WITH scopes AS ( "
	sqlText__ += "SELECT s.id, s.kind, s.key, "
	sqlText__ += "s.match AS match_key, "
	sqlText__ += "s.instructions AS extraction_instructions, "
	sqlText__ += "s.model AS extraction_model, "
	sqlText__ += "coalesce(s.labels::text, '' ) AS labels "
	sqlText__ += "FROM jsonb_to_recordset(( "
	sqlText__ += vars__.CreatePlaceholder("scopes", scopes)
	sqlText__ += " "
	sqlText__ += ") ::jsonb) "
	sqlText__ += "AS s(id text, kind bigint, key text, match text, "
	sqlText__ += "instructions text, model text, labels jsonb) "
	sqlText__ += ") "
	sqlText__ += "INSERT INTO pending_extraction (chunk_id, scope_id, created_at) "
	sqlText__ += "SELECT c.id, s.id, "
	sqlText__ += vars__.CreatePlaceholder("created_at", createdAt)
	sqlText__ += " "
	sqlText__ += "FROM documents d "
	sqlText__ += "CROSS JOIN scopes s "
	sqlText__ += "JOIN chunks c ON c.document_id = d.id "
	sqlText__ += "WHERE d.partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "AND d.extracted "
	if from.HasValue() {
		sqlText__ += "AND d.said_at >= "
		sqlText__ += vars__.CreatePlaceholder("from", converters.Valuer(from, func(src__ time.Time) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	sqlText__ += "AND (s.match_key = '' "
	sqlText__ += "OR EXISTS (SELECT 1 FROM document_tags t "
	sqlText__ += "WHERE t.document_id = d.id AND t.key = s.match_key)) "
	sqlText__ += "ON CONFLICT DO NOTHING; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedExtractionQueries) InsertConsolidationJobs(ctx context.Context, jobType string, subjectType string, now time.Time, partitionIDs IDs, scopeIDs Names, tagKeys Names, tagValues Names, classes Names) ([]int64, error) {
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

	sqlText__ += "WITH work AS ( "
	sqlText__ += "SELECT g.partition_id, g.scope_id, g.tag_key, g.tag_value, g.class "
	sqlText__ += "FROM unnest(( "
	sqlText__ += vars__.CreatePlaceholder("partition_ids", partitionIDs)
	sqlText__ += " "
	sqlText__ += ") ::bigint[], "
	sqlText__ += "( "
	sqlText__ += vars__.CreatePlaceholder("scope_ids", scopeIDs)
	sqlText__ += " "
	sqlText__ += ") ::text[], "
	sqlText__ += "( "
	sqlText__ += vars__.CreatePlaceholder("tag_keys", tagKeys)
	sqlText__ += " "
	sqlText__ += ") ::text[], "
	sqlText__ += "( "
	sqlText__ += vars__.CreatePlaceholder("tag_values", tagValues)
	sqlText__ += " "
	sqlText__ += ") ::text[], "
	sqlText__ += "( "
	sqlText__ += vars__.CreatePlaceholder("classes", classes)
	sqlText__ += " "
	sqlText__ += ") ::text[]) "
	sqlText__ += "AS g(partition_id, scope_id, tag_key, tag_value, class) "
	sqlText__ += ") "
	sqlText__ += "INSERT INTO jobs ( "
	sqlText__ += "partition_id, type, subject_type, subject_id, payload, "
	sqlText__ += "attempts, run_after, created_at, unique_key "
	sqlText__ += ") "
	sqlText__ += "SELECT partition_id, "
	sqlText__ += vars__.CreatePlaceholder("job_type", jobType)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("subject_type", subjectType)
	sqlText__ += " "
	sqlText__ += ", scope_id, "
	sqlText__ += "convert_to(json_build_object( "
	sqlText__ += "'tag' , json_build_object( 'Key' , tag_key, 'Value' , tag_value), "
	sqlText__ += "'class' , class)::text, 'UTF8' ), "
	sqlText__ += "0, "
	sqlText__ += vars__.CreatePlaceholder("now", now)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("now", now)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "'consolidate:' || scope_id::text || ':' || class || ':' || tag_key || ':' || tag_value "
	sqlText__ += "FROM work "
	sqlText__ += "ON CONFLICT (unique_key) WHERE unique_key IS NOT NULL DO UPDATE "
	sqlText__ += "SET run_after = least(jobs.run_after, excluded.run_after) "
	sqlText__ += "WHERE jobs.claimed_by IS NULL "
	sqlText__ += "RETURNING id; "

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

func (q *generatedExtractionQueries) InsertExtractionConflicts(ctx context.Context, factIDs IDs, chunkIDs IDs) error {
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

	sqlText__ += "INSERT INTO extraction_conflict (fact_id, chunk_id) "
	sqlText__ += "SELECT x.fact_id, x.chunk_id "
	sqlText__ += "FROM unnest(( "
	sqlText__ += vars__.CreatePlaceholder("fact_ids", factIDs)
	sqlText__ += " "
	sqlText__ += ") ::bigint[], "
	sqlText__ += "( "
	sqlText__ += vars__.CreatePlaceholder("chunk_ids", chunkIDs)
	sqlText__ += " "
	sqlText__ += ") ::bigint[]) AS x(fact_id, chunk_id) "
	sqlText__ += "ON CONFLICT DO NOTHING; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedExtractionQueries) InsertPlannedExtractionJobs(ctx context.Context, jobType string, subjectType string, now time.Time) ([]int64, error) {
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
	sqlText__ += "planned AS MATERIALIZED ( "
	sqlText__ += "SELECT p.batch_key, p.chunk_id, p.scope_id, d.partition_id, d.sequence, c.document_id, c.idx "
	sqlText__ += "FROM pending_extraction p "
	sqlText__ += "JOIN chunks c ON c.id = p.chunk_id "
	sqlText__ += "JOIN documents d ON d.id = c.document_id "
	sqlText__ += "WHERE p.batch_key IS NOT NULL "
	sqlText__ += "), "
	sqlText__ += "batch_chunks AS ( "
	sqlText__ += "SELECT batch_key, partition_id, "
	sqlText__ += "json_agg(chunk_id ORDER BY sequence, document_id, idx) AS chunks "
	sqlText__ += "FROM (SELECT DISTINCT batch_key, partition_id, chunk_id, sequence, document_id, idx "
	sqlText__ += "FROM planned) AS held "
	sqlText__ += "GROUP BY batch_key, partition_id "
	sqlText__ += "), "
	sqlText__ += "batch_scopes AS ( "
	sqlText__ += "SELECT batch_key, json_agg(scope_id ORDER BY scope_id) AS scopes "
	sqlText__ += "FROM (SELECT DISTINCT batch_key, scope_id FROM planned) AS held "
	sqlText__ += "GROUP BY batch_key "
	sqlText__ += ") "
	sqlText__ += "INSERT INTO jobs ( "
	sqlText__ += "partition_id, type, subject_type, subject_id, payload, "
	sqlText__ += "attempts, run_after, created_at, unique_key "
	sqlText__ += ") "
	sqlText__ += "SELECT bc.partition_id, "
	sqlText__ += vars__.CreatePlaceholder("job_type", jobType)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("subject_type", subjectType)
	sqlText__ += " "
	sqlText__ += ", json_array_element_text(bc.chunks, 0), "
	sqlText__ += "convert_to(json_build_object( 'chunks' , bc.chunks, 'scopes' , bs.scopes)::text, 'UTF8' ), "
	sqlText__ += "0, "
	sqlText__ += vars__.CreatePlaceholder("now", now)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("now", now)
	sqlText__ += " "
	sqlText__ += ", bc.batch_key "
	sqlText__ += "FROM batch_chunks bc "
	sqlText__ += "JOIN batch_scopes bs ON bs.batch_key = bc.batch_key "
	sqlText__ += "ORDER BY bc.partition_id, json_array_element_text(bc.chunks, 0) "
	sqlText__ += "ON CONFLICT (unique_key) WHERE unique_key IS NOT NULL DO NOTHING "
	sqlText__ += "RETURNING id; "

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

func (q *generatedExtractionQueries) InsertPlannedMergeJobs(ctx context.Context, jobType string, subjectType string, now time.Time) ([]int64, error) {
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
	sqlText__ += "planned AS MATERIALIZED ( "
	sqlText__ += "SELECT x.batch_key, x.fact_id, x.chunk_id, f.scope_id, d.partition_id, "
	sqlText__ += "d.sequence, c.document_id, c.idx "
	sqlText__ += "FROM extraction_conflict x "
	sqlText__ += "JOIN facts f ON f.id = x.fact_id "
	sqlText__ += "JOIN chunks c ON c.id = x.chunk_id "
	sqlText__ += "JOIN documents d ON d.id = c.document_id "
	sqlText__ += "WHERE x.batch_key IS NOT NULL "
	sqlText__ += ") "
	sqlText__ += "INSERT INTO jobs ( "
	sqlText__ += "partition_id, type, subject_type, subject_id, payload, "
	sqlText__ += "attempts, run_after, created_at, unique_key "
	sqlText__ += ") "
	sqlText__ += "SELECT min(partition_id), "
	sqlText__ += vars__.CreatePlaceholder("job_type", jobType)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("subject_type", subjectType)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "json_array_element_text(json_agg(chunk_id ORDER BY sequence, document_id, idx, fact_id), 0), "
	sqlText__ += "convert_to(json_build_object( "
	sqlText__ += "'scope' , min(scope_id), "
	sqlText__ += "'conflicts' , json_agg( "
	sqlText__ += "json_build_object( 'fact' , fact_id, 'chunk' , chunk_id) "
	sqlText__ += "ORDER BY sequence, document_id, idx, fact_id) "
	sqlText__ += ")::text, 'UTF8' ), "
	sqlText__ += "0, "
	sqlText__ += vars__.CreatePlaceholder("now", now)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("now", now)
	sqlText__ += " "
	sqlText__ += ", batch_key "
	sqlText__ += "FROM planned "
	sqlText__ += "GROUP BY batch_key "
	sqlText__ += "ORDER BY min(partition_id), batch_key "
	sqlText__ += "ON CONFLICT (unique_key) WHERE unique_key IS NOT NULL DO NOTHING "
	sqlText__ += "RETURNING id; "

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

func (q *generatedExtractionQueries) InsertPlannedPendingExtraction(ctx context.Context, scopes string, partitionID int64, createdAt time.Time) error {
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

	sqlText__ += "WITH scopes AS ( "
	sqlText__ += "SELECT s.id, s.kind, s.key, "
	sqlText__ += "s.match AS match_key, "
	sqlText__ += "s.instructions AS extraction_instructions, "
	sqlText__ += "s.model AS extraction_model, "
	sqlText__ += "coalesce(s.labels::text, '' ) AS labels "
	sqlText__ += "FROM jsonb_to_recordset(( "
	sqlText__ += vars__.CreatePlaceholder("scopes", scopes)
	sqlText__ += " "
	sqlText__ += ") ::jsonb) "
	sqlText__ += "AS s(id text, kind bigint, key text, match text, "
	sqlText__ += "instructions text, model text, labels jsonb) "
	sqlText__ += ") "
	sqlText__ += "INSERT INTO pending_extraction (chunk_id, scope_id, created_at) "
	sqlText__ += "SELECT c.id, s.id, "
	sqlText__ += vars__.CreatePlaceholder("created_at", createdAt)
	sqlText__ += " "
	sqlText__ += "FROM documents d "
	sqlText__ += "CROSS JOIN scopes s "
	sqlText__ += "JOIN chunks c ON c.document_id = d.id "
	sqlText__ += "WHERE d.partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "AND NOT d.extracted "
	sqlText__ += "AND (s.match_key = '' "
	sqlText__ += "OR EXISTS (SELECT 1 FROM document_tags t "
	sqlText__ += "WHERE t.document_id = d.id AND t.key = s.match_key)) "
	sqlText__ += "ON CONFLICT DO NOTHING; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedExtractionQueries) MarkDocumentsExtracted(ctx context.Context, partitionID int64) error {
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

	sqlText__ += "UPDATE documents SET extracted = TRUE "
	sqlText__ += "WHERE partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "AND NOT extracted; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedExtractionQueries) SelectPartitionConsolidationWork(ctx context.Context, scopes string, partitionID int64) ([]*PendingGroup, error) {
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

	sqlText__ += "WITH scopes AS ( "
	sqlText__ += "SELECT s.id, s.kind, s.key, "
	sqlText__ += "s.match AS match_key, "
	sqlText__ += "s.instructions AS extraction_instructions, "
	sqlText__ += "s.model AS extraction_model, "
	sqlText__ += "coalesce(s.labels::text, '' ) AS labels "
	sqlText__ += "FROM jsonb_to_recordset(( "
	sqlText__ += vars__.CreatePlaceholder("scopes", scopes)
	sqlText__ += " "
	sqlText__ += ") ::jsonb) "
	sqlText__ += "AS s(id text, kind bigint, key text, match text, "
	sqlText__ += "instructions text, model text, labels jsonb) "
	sqlText__ += ") "
	sqlText__ += "SELECT partition_id, partition_key, scope_id, scope_tag_key, scope_tag_value, class FROM ( "
	sqlText__ += "SELECT f.partition_id AS partition_id, pt.key AS partition_key, "
	sqlText__ += "f.scope_id AS scope_id, f.scope_tag_key AS scope_tag_key, "
	sqlText__ += "f.scope_tag_value AS scope_tag_value, f.class AS class "
	sqlText__ += "FROM facts f "
	sqlText__ += "JOIN scopes s ON s.id = f.scope_id "
	sqlText__ += "JOIN partitions pt ON pt.id = f.partition_id "
	sqlText__ += "WHERE f.partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "AND f.consolidated_at IS NULL "
	sqlText__ += "AND f.refused_reason IS NULL "
	sqlText__ += "AND f.scope_tag_key <> '' "
	sqlText__ += "UNION "
	sqlText__ += "SELECT ob.partition_id, pt.key, ob.scope_id, ob.scope_tag_key, "
	sqlText__ += "ob.scope_tag_value, ob.class "
	sqlText__ += "FROM observations ob "
	sqlText__ += "JOIN scopes s ON s.id = ob.scope_id "
	sqlText__ += "JOIN partitions pt ON pt.id = ob.partition_id "
	sqlText__ += "WHERE ob.partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "AND ob.removals <> 0 "
	sqlText__ += ") AS held "
	sqlText__ += "ORDER BY partition_id, scope_id, class, scope_tag_key, scope_tag_value; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*PendingGroup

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

		var result__ PendingGroup

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "partition_id":
				targets__[i__] = &result__.PartitionID

			case "partition_key":
				targets__[i__] = &result__.PartitionKey

			case "scope_id":
				targets__[i__] = &result__.ScopeID

			case "scope_tag_key":
				targets__[i__] = &result__.ScopeTagKey

			case "scope_tag_value":
				targets__[i__] = &result__.ScopeTagValue

			case "class":
				targets__[i__] = &result__.Class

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
