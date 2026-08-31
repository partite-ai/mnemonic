// Generated source. DO NOT EDIT
package models

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/partite-ai/modelg"
	"strings"
)

// sometimes required, sometimes not, avoid a compile error
var _ = strings.Contains
var _ = fmt.Errorf
var _ = errors.Join
var _ = sql.Drivers

type EmbeddingQueries struct {
	*generatedEmbeddingQueries
}

func NewEmbeddingQueries(db modelg.DB) EmbeddingQueries {
	return EmbeddingQueries{&generatedEmbeddingQueries{db}}
}

type generatedEmbeddingQueries struct {
	db modelg.DB
}

func (q *generatedEmbeddingQueries) getDb() modelg.DB {
	return q.db
}

var _ embeddingQueries = (*generatedEmbeddingQueries)(nil)

func (q *generatedEmbeddingQueries) AddChunkEmbeddings(ctx context.Context, model string, dimensions int64, chunkIDs IDs, texts Names, embeddings Names, partitionID int64) ([]int64, error) {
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

	sqlText__ += "INSERT INTO embeddings (partition_id, subject_type, model, dimensions, scope_key, "
	sqlText__ += "scope_value, class, subject_id, active, facts, tags, embedding) "
	sqlText__ += "SELECT d.partition_id, 'chunk' , "
	sqlText__ += vars__.CreatePlaceholder("model", model)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("dimensions", dimensions)
	sqlText__ += " "
	sqlText__ += ", '' , d.conversation, '' , c.id, true, 0, "
	sqlText__ += "coalesce((SELECT jsonb_agg(jsonb_build_array(t.key, t.value)) "
	sqlText__ += "FROM document_tags t WHERE t.document_id = d.id), '[]' ::jsonb), "
	sqlText__ += "(w.embedding)::vector "
	sqlText__ += "FROM unnest(( "
	sqlText__ += vars__.CreatePlaceholder("chunk_ids", chunkIDs)
	sqlText__ += " "
	sqlText__ += ") ::bigint[], "
	sqlText__ += "( "
	sqlText__ += vars__.CreatePlaceholder("texts", texts)
	sqlText__ += " "
	sqlText__ += ") ::text[], "
	sqlText__ += "( "
	sqlText__ += vars__.CreatePlaceholder("embeddings", embeddings)
	sqlText__ += " "
	sqlText__ += ") ::text[]) AS w(chunk_id, text, embedding) "
	sqlText__ += "JOIN chunks c ON c.id = w.chunk_id "
	sqlText__ += "JOIN documents d ON d.id = c.document_id "
	sqlText__ += "WHERE d.partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "AND c.text = w.text "
	sqlText__ += "ON CONFLICT DO NOTHING "
	sqlText__ += "RETURNING subject_id; "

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

func (q *generatedEmbeddingQueries) AddFactEmbeddings(ctx context.Context, model string, dimensions int64, factIDs IDs, texts Names, embeddings Names, partitionID int64) ([]int64, error) {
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

	sqlText__ += "INSERT INTO embeddings (partition_id, subject_type, model, dimensions, scope_key, "
	sqlText__ += "scope_value, class, subject_id, active, facts, tags, embedding) "
	sqlText__ += "SELECT f.partition_id, 'fact' , "
	sqlText__ += vars__.CreatePlaceholder("model", model)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("dimensions", dimensions)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "f.scope_tag_key, f.scope_tag_value, f.class, f.id, "
	sqlText__ += "f.state = 'active' , 0, "
	sqlText__ += "coalesce((SELECT jsonb_agg(jsonb_build_array(t.key, t.value)) "
	sqlText__ += "FROM fact_tags t WHERE t.fact_id = f.id), '[]' ::jsonb), "
	sqlText__ += "(w.embedding)::vector "
	sqlText__ += "FROM unnest(( "
	sqlText__ += vars__.CreatePlaceholder("fact_ids", factIDs)
	sqlText__ += " "
	sqlText__ += ") ::bigint[], "
	sqlText__ += "( "
	sqlText__ += vars__.CreatePlaceholder("texts", texts)
	sqlText__ += " "
	sqlText__ += ") ::text[], "
	sqlText__ += "( "
	sqlText__ += vars__.CreatePlaceholder("embeddings", embeddings)
	sqlText__ += " "
	sqlText__ += ") ::text[]) AS w(fact_id, text, embedding) "
	sqlText__ += "JOIN facts f ON f.id = w.fact_id "
	sqlText__ += "WHERE f.partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "AND f.text = w.text "
	sqlText__ += "ON CONFLICT DO NOTHING "
	sqlText__ += "RETURNING subject_id; "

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

func (q *generatedEmbeddingQueries) AddObservationEmbeddings(ctx context.Context, model string, dimensions int64, observationIDs IDs, texts Names, embeddings Names, partitionID int64) ([]int64, error) {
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

	sqlText__ += "INSERT INTO embeddings (partition_id, subject_type, model, dimensions, scope_key, "
	sqlText__ += "scope_value, class, subject_id, active, facts, tags, embedding) "
	sqlText__ += "SELECT o.partition_id, 'observation' , "
	sqlText__ += vars__.CreatePlaceholder("model", model)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("dimensions", dimensions)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "o.scope_tag_key, o.scope_tag_value, o.class, o.id, true, "
	sqlText__ += "(SELECT count(*) FROM observation_facts held WHERE held.observation_id = o.id), "
	sqlText__ += "jsonb_build_array(jsonb_build_array(o.scope_tag_key, o.scope_tag_value)), "
	sqlText__ += "(w.embedding)::vector "
	sqlText__ += "FROM unnest(( "
	sqlText__ += vars__.CreatePlaceholder("observation_ids", observationIDs)
	sqlText__ += " "
	sqlText__ += ") ::bigint[], "
	sqlText__ += "( "
	sqlText__ += vars__.CreatePlaceholder("texts", texts)
	sqlText__ += " "
	sqlText__ += ") ::text[], "
	sqlText__ += "( "
	sqlText__ += vars__.CreatePlaceholder("embeddings", embeddings)
	sqlText__ += " "
	sqlText__ += ") ::text[]) AS w(observation_id, text, embedding) "
	sqlText__ += "JOIN observations o ON o.id = w.observation_id "
	sqlText__ += "WHERE o.partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "AND o.text = w.text "
	sqlText__ += "ON CONFLICT DO NOTHING "
	sqlText__ += "RETURNING subject_id; "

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

func (q *generatedEmbeddingQueries) DeleteEmbeddingsNotIn(ctx context.Context, formats Names) error {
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

	sqlText__ += "DELETE FROM embeddings "
	sqlText__ += "WHERE NOT (model || ':' || dimensions::text = ANY( "
	sqlText__ += vars__.CreatePlaceholder("formats", formats)
	sqlText__ += " "
	sqlText__ += ") ); "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedEmbeddingQueries) DeleteEmbeddingsOfSubject(ctx context.Context, partitionID int64, subjectType string, subjectID int64) error {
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

	sqlText__ += "DELETE FROM embeddings "
	sqlText__ += "WHERE partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "AND subject_type = "
	sqlText__ += vars__.CreatePlaceholder("subject_type", subjectType)
	sqlText__ += " "
	sqlText__ += "AND subject_id = "
	sqlText__ += vars__.CreatePlaceholder("subject_id", subjectID)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedEmbeddingQueries) PutChunkEmbeddings(ctx context.Context, model string, dimensions int64, chunkIDs IDs, embeddings Names, partitionID int64) error {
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

	sqlText__ += "INSERT INTO embeddings (partition_id, subject_type, model, dimensions, scope_key, "
	sqlText__ += "scope_value, class, subject_id, active, facts, tags, embedding) "
	sqlText__ += "SELECT d.partition_id, 'chunk' , "
	sqlText__ += vars__.CreatePlaceholder("model", model)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("dimensions", dimensions)
	sqlText__ += " "
	sqlText__ += ", '' , d.conversation, '' , c.id, true, 0, "
	sqlText__ += "coalesce((SELECT jsonb_agg(jsonb_build_array(t.key, t.value)) "
	sqlText__ += "FROM document_tags t WHERE t.document_id = d.id), '[]' ::jsonb), "
	sqlText__ += "(w.embedding)::vector "
	sqlText__ += "FROM unnest(( "
	sqlText__ += vars__.CreatePlaceholder("chunk_ids", chunkIDs)
	sqlText__ += " "
	sqlText__ += ") ::bigint[], "
	sqlText__ += "( "
	sqlText__ += vars__.CreatePlaceholder("embeddings", embeddings)
	sqlText__ += " "
	sqlText__ += ") ::text[]) AS w(chunk_id, embedding) "
	sqlText__ += "JOIN chunks c ON c.id = w.chunk_id "
	sqlText__ += "JOIN documents d ON d.id = c.document_id "
	sqlText__ += "WHERE d.partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "ON CONFLICT (partition_id, subject_type, subject_id, model, dimensions) DO UPDATE "
	sqlText__ += "SET scope_key = excluded.scope_key, scope_value = excluded.scope_value, "
	sqlText__ += "class = excluded.class, active = excluded.active, facts = excluded.facts, "
	sqlText__ += "tags = excluded.tags, embedding = excluded.embedding; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedEmbeddingQueries) PutFactEmbeddings(ctx context.Context, model string, dimensions int64, factIDs IDs, embeddings Names, partitionID int64) error {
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

	sqlText__ += "INSERT INTO embeddings (partition_id, subject_type, model, dimensions, scope_key, "
	sqlText__ += "scope_value, class, subject_id, active, facts, tags, embedding) "
	sqlText__ += "SELECT f.partition_id, 'fact' , "
	sqlText__ += vars__.CreatePlaceholder("model", model)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("dimensions", dimensions)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "f.scope_tag_key, f.scope_tag_value, f.class, f.id, "
	sqlText__ += "f.state = 'active' , 0, "
	sqlText__ += "coalesce((SELECT jsonb_agg(jsonb_build_array(t.key, t.value)) "
	sqlText__ += "FROM fact_tags t WHERE t.fact_id = f.id), '[]' ::jsonb), "
	sqlText__ += "(w.embedding)::vector "
	sqlText__ += "FROM unnest(( "
	sqlText__ += vars__.CreatePlaceholder("fact_ids", factIDs)
	sqlText__ += " "
	sqlText__ += ") ::bigint[], "
	sqlText__ += "( "
	sqlText__ += vars__.CreatePlaceholder("embeddings", embeddings)
	sqlText__ += " "
	sqlText__ += ") ::text[]) AS w(fact_id, embedding) "
	sqlText__ += "JOIN facts f ON f.id = w.fact_id "
	sqlText__ += "WHERE f.partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "ON CONFLICT (partition_id, subject_type, subject_id, model, dimensions) DO UPDATE "
	sqlText__ += "SET scope_key = excluded.scope_key, scope_value = excluded.scope_value, "
	sqlText__ += "class = excluded.class, active = excluded.active, facts = excluded.facts, "
	sqlText__ += "tags = excluded.tags, embedding = excluded.embedding; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedEmbeddingQueries) PutObservationEmbeddings(ctx context.Context, model string, dimensions int64, observationIDs IDs, embeddings Names, partitionID int64) error {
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

	sqlText__ += "INSERT INTO embeddings (partition_id, subject_type, model, dimensions, scope_key, "
	sqlText__ += "scope_value, class, subject_id, active, facts, tags, embedding) "
	sqlText__ += "SELECT o.partition_id, 'observation' , "
	sqlText__ += vars__.CreatePlaceholder("model", model)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("dimensions", dimensions)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "o.scope_tag_key, o.scope_tag_value, o.class, o.id, true, "
	sqlText__ += "(SELECT count(*) FROM observation_facts held WHERE held.observation_id = o.id), "
	sqlText__ += "jsonb_build_array(jsonb_build_array(o.scope_tag_key, o.scope_tag_value)), "
	sqlText__ += "(w.embedding)::vector "
	sqlText__ += "FROM unnest(( "
	sqlText__ += vars__.CreatePlaceholder("observation_ids", observationIDs)
	sqlText__ += " "
	sqlText__ += ") ::bigint[], "
	sqlText__ += "( "
	sqlText__ += vars__.CreatePlaceholder("embeddings", embeddings)
	sqlText__ += " "
	sqlText__ += ") ::text[]) AS w(observation_id, embedding) "
	sqlText__ += "JOIN observations o ON o.id = w.observation_id "
	sqlText__ += "WHERE o.partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "ON CONFLICT (partition_id, subject_type, subject_id, model, dimensions) DO UPDATE "
	sqlText__ += "SET scope_key = excluded.scope_key, scope_value = excluded.scope_value, "
	sqlText__ += "class = excluded.class, active = excluded.active, facts = excluded.facts, "
	sqlText__ += "tags = excluded.tags, embedding = excluded.embedding; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedEmbeddingQueries) SearchEmbeddings(ctx context.Context, vector string, partitionID int64, subjectType string, model string, width VectorWidth, filter EmbeddingFilter, limit int64, seeds int64) ([]*Neighbour, error) {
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

	sqlText__ += "WITH near AS MATERIALIZED ( "
	sqlText__ += "SELECT e.subject_id AS subject_id, "
	sqlText__ += "e.embedding::vector( "
	sqlText__ += collectErr__(width.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += ") <=> ( "
	sqlText__ += vars__.CreatePlaceholder("vector", vector)
	sqlText__ += " "
	sqlText__ += ") ::vector( "
	sqlText__ += collectErr__(width.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += ") AS distance "
	sqlText__ += "FROM embeddings e "
	sqlText__ += "WHERE e.partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "AND e.subject_type = "
	sqlText__ += vars__.CreatePlaceholder("subject_type", subjectType)
	sqlText__ += " "
	sqlText__ += "AND e.model = "
	sqlText__ += vars__.CreatePlaceholder("model", model)
	sqlText__ += " "
	sqlText__ += "AND e.dimensions = "
	sqlText__ += collectErr__(width.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += "AND e.active "
	sqlText__ += "AND "
	sqlText__ += collectErr__(filter.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: "where"})) + " "
	sqlText__ += "ORDER BY distance "
	sqlText__ += "LIMIT "
	sqlText__ += vars__.CreatePlaceholder("limit", limit)
	sqlText__ += " "
	sqlText__ += "), placed AS ( "
	sqlText__ += "SELECT subject_id, distance, row_number() OVER (ORDER BY distance) AS place "
	sqlText__ += "FROM near "
	sqlText__ += ") "
	sqlText__ += "SELECT subject_id, distance, "
	sqlText__ += "CASE "
	sqlText__ += "WHEN place > ( "
	sqlText__ += vars__.CreatePlaceholder("seeds", seeds)
	sqlText__ += " "
	sqlText__ += ") ::bigint THEN '' "
	sqlText__ += "WHEN "
	sqlText__ += vars__.CreatePlaceholder("subject_type", subjectType)
	sqlText__ += " "
	sqlText__ += "= 'fact' ::text THEN coalesce( "
	sqlText__ += "(SELECT string_agg(fe.entity_id::text, ',' ORDER BY fe.entity_id) "
	sqlText__ += "FROM fact_entities fe "
	sqlText__ += "WHERE fe.fact_id = placed.subject_id), '' ) "
	sqlText__ += "WHEN "
	sqlText__ += vars__.CreatePlaceholder("subject_type", subjectType)
	sqlText__ += " "
	sqlText__ += "= 'observation' ::text THEN coalesce( "
	sqlText__ += "(SELECT string_agg(DISTINCT fe.entity_id::text, ',' ) "
	sqlText__ += "FROM observation_facts held "
	sqlText__ += "JOIN fact_entities fe ON fe.fact_id = held.fact_id "
	sqlText__ += "WHERE held.observation_id = placed.subject_id), '' ) "
	sqlText__ += "ELSE '' "
	sqlText__ += "END AS entities "
	sqlText__ += "FROM placed "
	sqlText__ += "ORDER BY distance; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*Neighbour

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

		var result__ Neighbour

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "subject_id":
				targets__[i__] = &result__.SubjectID

			case "distance":
				targets__[i__] = &result__.Distance

			case "entities":
				targets__[i__] = &result__.Entities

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

func (q *generatedEmbeddingQueries) SelectChunksWithoutEmbedding(ctx context.Context, after int64, indexing IDs, model string, dimensions int64, limit int64) ([]*RecordText, error) {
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

	sqlText__ += "SELECT c.id AS id, pt.key AS partition_key, c.text AS text "
	sqlText__ += "FROM chunks c "
	sqlText__ += "JOIN documents d ON d.id = c.document_id "
	sqlText__ += "JOIN partitions pt ON pt.id = d.partition_id "
	sqlText__ += "WHERE c.id > "
	sqlText__ += vars__.CreatePlaceholder("after", after)
	sqlText__ += " "
	sqlText__ += "AND d.indexing = ANY( "
	sqlText__ += vars__.CreatePlaceholder("indexing", indexing)
	sqlText__ += " "
	sqlText__ += ") "
	sqlText__ += "AND NOT EXISTS ( "
	sqlText__ += "SELECT 1 FROM embeddings e "
	sqlText__ += "WHERE e.subject_type = 'chunk' AND e.subject_id = c.id "
	sqlText__ += "AND e.model = "
	sqlText__ += vars__.CreatePlaceholder("model", model)
	sqlText__ += " "
	sqlText__ += "AND e.dimensions = "
	sqlText__ += vars__.CreatePlaceholder("dimensions", dimensions)
	sqlText__ += " "
	sqlText__ += ") "
	sqlText__ += "ORDER BY c.id "
	sqlText__ += "LIMIT "
	sqlText__ += vars__.CreatePlaceholder("limit", limit)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*RecordText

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

		var result__ RecordText

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = &result__.ID

			case "partition_key":
				targets__[i__] = &result__.PartitionKey

			case "text":
				targets__[i__] = &result__.Text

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

func (q *generatedEmbeddingQueries) SelectEmbeddingsInFormat(ctx context.Context, partitionID int64, subjectType string, subjectIDs IDs, model string, dimensions int64) ([]*SubjectVector, error) {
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

	sqlText__ += "SELECT subject_id, embedding::text AS embedding FROM embeddings "
	sqlText__ += "WHERE partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "AND subject_type = "
	sqlText__ += vars__.CreatePlaceholder("subject_type", subjectType)
	sqlText__ += " "
	sqlText__ += "AND subject_id = ANY( "
	sqlText__ += vars__.CreatePlaceholder("subject_ids", subjectIDs)
	sqlText__ += " "
	sqlText__ += ") "
	sqlText__ += "AND model = "
	sqlText__ += vars__.CreatePlaceholder("model", model)
	sqlText__ += " "
	sqlText__ += "AND dimensions = "
	sqlText__ += vars__.CreatePlaceholder("dimensions", dimensions)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*SubjectVector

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

		var result__ SubjectVector

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "subject_id":
				targets__[i__] = &result__.SubjectID

			case "embedding":
				targets__[i__] = &result__.Embedding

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

func (q *generatedEmbeddingQueries) SelectFactsWithoutEmbedding(ctx context.Context, after int64, model string, dimensions int64, limit int64) ([]*RecordText, error) {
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

	sqlText__ += "SELECT f.id AS id, pt.key AS partition_key, f.text AS text "
	sqlText__ += "FROM facts f "
	sqlText__ += "JOIN partitions pt ON pt.id = f.partition_id "
	sqlText__ += "WHERE f.id > "
	sqlText__ += vars__.CreatePlaceholder("after", after)
	sqlText__ += " "
	sqlText__ += "AND NOT EXISTS ( "
	sqlText__ += "SELECT 1 FROM embeddings e "
	sqlText__ += "WHERE e.subject_type = 'fact' AND e.subject_id = f.id "
	sqlText__ += "AND e.model = "
	sqlText__ += vars__.CreatePlaceholder("model", model)
	sqlText__ += " "
	sqlText__ += "AND e.dimensions = "
	sqlText__ += vars__.CreatePlaceholder("dimensions", dimensions)
	sqlText__ += " "
	sqlText__ += ") "
	sqlText__ += "ORDER BY f.id "
	sqlText__ += "LIMIT "
	sqlText__ += vars__.CreatePlaceholder("limit", limit)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*RecordText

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

		var result__ RecordText

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = &result__.ID

			case "partition_key":
				targets__[i__] = &result__.PartitionKey

			case "text":
				targets__[i__] = &result__.Text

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

func (q *generatedEmbeddingQueries) SelectObservationsWithoutEmbedding(ctx context.Context, after int64, model string, dimensions int64, limit int64) ([]*RecordText, error) {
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

	sqlText__ += "SELECT o.id AS id, pt.key AS partition_key, o.text AS text "
	sqlText__ += "FROM observations o "
	sqlText__ += "JOIN partitions pt ON pt.id = o.partition_id "
	sqlText__ += "WHERE o.id > "
	sqlText__ += vars__.CreatePlaceholder("after", after)
	sqlText__ += " "
	sqlText__ += "AND NOT EXISTS ( "
	sqlText__ += "SELECT 1 FROM embeddings e "
	sqlText__ += "WHERE e.subject_type = 'observation' AND e.subject_id = o.id "
	sqlText__ += "AND e.model = "
	sqlText__ += vars__.CreatePlaceholder("model", model)
	sqlText__ += " "
	sqlText__ += "AND e.dimensions = "
	sqlText__ += vars__.CreatePlaceholder("dimensions", dimensions)
	sqlText__ += " "
	sqlText__ += ") "
	sqlText__ += "ORDER BY o.id "
	sqlText__ += "LIMIT "
	sqlText__ += vars__.CreatePlaceholder("limit", limit)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*RecordText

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

		var result__ RecordText

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = &result__.ID

			case "partition_key":
				targets__[i__] = &result__.PartitionKey

			case "text":
				targets__[i__] = &result__.Text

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
