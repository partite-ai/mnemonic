// Generated source. DO NOT EDIT
package models

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/partite-ai/mnemonic/store/sqlite/converters"
	"github.com/partite-ai/modelg"
	"github.com/partite-ai/optional"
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

func (q *generatedEmbeddingQueries) AddChunkEmbedding(ctx context.Context, model string, dimensions int64, embedding []byte, chunkID int64, partitionID int64, text string) (optional.Optional[int64], error) {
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
	sqlText__ += ", '' , d.conversation, '' , c.id, 1, 0, "
	sqlText__ += "(SELECT json_group_array(json_array(t.key, t.value)) "
	sqlText__ += "FROM document_tags t WHERE t.document_id = d.id), "
	sqlText__ += vars__.CreatePlaceholder("embedding", embedding)
	sqlText__ += " "
	sqlText__ += "FROM chunks c "
	sqlText__ += "JOIN documents d ON d.id = c.document_id "
	sqlText__ += "WHERE c.id = "
	sqlText__ += vars__.CreatePlaceholder("chunk_id", chunkID)
	sqlText__ += " "
	sqlText__ += "AND d.partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "AND c.text = "
	sqlText__ += vars__.CreatePlaceholder("text", text)
	sqlText__ += " "
	sqlText__ += "ON CONFLICT DO NOTHING "
	sqlText__ += "RETURNING subject_id; "

	var result__ optional.Optional[int64]

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__ := converters.Scanner(&result__, func(dst__ *int64) sql.Scanner {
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

func (q *generatedEmbeddingQueries) AddFactEmbedding(ctx context.Context, model string, dimensions int64, embedding []byte, factID int64, partitionID int64, text string) (optional.Optional[int64], error) {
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
	sqlText__ += "(SELECT json_group_array(json_array(t.key, t.value)) "
	sqlText__ += "FROM fact_tags t WHERE t.fact_id = f.id), "
	sqlText__ += vars__.CreatePlaceholder("embedding", embedding)
	sqlText__ += " "
	sqlText__ += "FROM facts f "
	sqlText__ += "WHERE f.id = "
	sqlText__ += vars__.CreatePlaceholder("fact_id", factID)
	sqlText__ += " "
	sqlText__ += "AND f.partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "AND f.text = "
	sqlText__ += vars__.CreatePlaceholder("text", text)
	sqlText__ += " "
	sqlText__ += "ON CONFLICT DO NOTHING "
	sqlText__ += "RETURNING subject_id; "

	var result__ optional.Optional[int64]

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__ := converters.Scanner(&result__, func(dst__ *int64) sql.Scanner {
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

func (q *generatedEmbeddingQueries) AddObservationEmbedding(ctx context.Context, model string, dimensions int64, embedding []byte, observationID int64, partitionID int64, text string) (optional.Optional[int64], error) {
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
	sqlText__ += "o.scope_tag_key, o.scope_tag_value, o.class, o.id, 1, "
	sqlText__ += "(SELECT count(*) FROM observation_facts held WHERE held.observation_id = o.id), "
	sqlText__ += "json_array(json_array(o.scope_tag_key, o.scope_tag_value)), "
	sqlText__ += vars__.CreatePlaceholder("embedding", embedding)
	sqlText__ += " "
	sqlText__ += "FROM observations o "
	sqlText__ += "WHERE o.id = "
	sqlText__ += vars__.CreatePlaceholder("observation_id", observationID)
	sqlText__ += " "
	sqlText__ += "AND o.partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "AND o.text = "
	sqlText__ += vars__.CreatePlaceholder("text", text)
	sqlText__ += " "
	sqlText__ += "ON CONFLICT DO NOTHING "
	sqlText__ += "RETURNING subject_id; "

	var result__ optional.Optional[int64]

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__ := converters.Scanner(&result__, func(dst__ *int64) sql.Scanner {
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

func (q *generatedEmbeddingQueries) DeleteEmbedding(ctx context.Context, subjectType string, subjectID int64, model string, dimensions int64) error {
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
	sqlText__ += "WHERE subject_type = "
	sqlText__ += vars__.CreatePlaceholder("subject_type", subjectType)
	sqlText__ += " "
	sqlText__ += "AND subject_id = "
	sqlText__ += vars__.CreatePlaceholder("subject_id", subjectID)
	sqlText__ += " "
	sqlText__ += "AND model = "
	sqlText__ += vars__.CreatePlaceholder("model", model)
	sqlText__ += " "
	sqlText__ += "AND dimensions = "
	sqlText__ += vars__.CreatePlaceholder("dimensions", dimensions)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedEmbeddingQueries) DeleteEmbeddingsNotIn(ctx context.Context, formats modelg.InValues) error {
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

	sqlText__ += "DELETE FROM embeddings WHERE model || ':' || dimensions NOT IN ( "
	sqlText__ += collectErr__(formats.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += ") ; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedEmbeddingQueries) DeleteEmbeddingsOfSubject(ctx context.Context, subjectType string, subjectID int64) error {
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
	sqlText__ += "WHERE subject_type = "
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

func (q *generatedEmbeddingQueries) InsertChunkEmbedding(ctx context.Context, model string, dimensions int64, embedding []byte, chunkID int64, partitionID int64) error {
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
	sqlText__ += ", '' , d.conversation, '' , c.id, 1, 0, "
	sqlText__ += "(SELECT json_group_array(json_array(t.key, t.value)) "
	sqlText__ += "FROM document_tags t WHERE t.document_id = d.id), "
	sqlText__ += vars__.CreatePlaceholder("embedding", embedding)
	sqlText__ += " "
	sqlText__ += "FROM chunks c "
	sqlText__ += "JOIN documents d ON d.id = c.document_id "
	sqlText__ += "WHERE c.id = "
	sqlText__ += vars__.CreatePlaceholder("chunk_id", chunkID)
	sqlText__ += " "
	sqlText__ += "AND d.partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedEmbeddingQueries) InsertFactEmbedding(ctx context.Context, model string, dimensions int64, embedding []byte, factID int64, partitionID int64) error {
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
	sqlText__ += "(SELECT json_group_array(json_array(t.key, t.value)) "
	sqlText__ += "FROM fact_tags t WHERE t.fact_id = f.id), "
	sqlText__ += vars__.CreatePlaceholder("embedding", embedding)
	sqlText__ += " "
	sqlText__ += "FROM facts f "
	sqlText__ += "WHERE f.id = "
	sqlText__ += vars__.CreatePlaceholder("fact_id", factID)
	sqlText__ += " "
	sqlText__ += "AND f.partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedEmbeddingQueries) InsertObservationEmbedding(ctx context.Context, model string, dimensions int64, embedding []byte, observationID int64, partitionID int64) error {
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
	sqlText__ += "o.scope_tag_key, o.scope_tag_value, o.class, o.id, 1, "
	sqlText__ += "(SELECT count(*) FROM observation_facts held WHERE held.observation_id = o.id), "
	sqlText__ += "json_array(json_array(o.scope_tag_key, o.scope_tag_value)), "
	sqlText__ += vars__.CreatePlaceholder("embedding", embedding)
	sqlText__ += " "
	sqlText__ += "FROM observations o "
	sqlText__ += "WHERE o.id = "
	sqlText__ += vars__.CreatePlaceholder("observation_id", observationID)
	sqlText__ += " "
	sqlText__ += "AND o.partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedEmbeddingQueries) SearchEmbeddings(ctx context.Context, vector []byte, partitionID int64, subjectType string, model string, dimensions int64, filter EmbeddingFilter, limit int64, seeds int64) ([]*Neighbour, error) {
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

	sqlText__ += "WITH near AS ( "
	sqlText__ += "SELECT e.subject_id AS subject_id, "
	sqlText__ += "vec_distance_cosine(e.embedding, "
	sqlText__ += vars__.CreatePlaceholder("vector", vector)
	sqlText__ += " "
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
	sqlText__ += vars__.CreatePlaceholder("dimensions", dimensions)
	sqlText__ += " "
	sqlText__ += "AND e.active = 1 "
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
	sqlText__ += "WHEN place > "
	sqlText__ += vars__.CreatePlaceholder("seeds", seeds)
	sqlText__ += " "
	sqlText__ += "THEN '' "
	sqlText__ += "WHEN "
	sqlText__ += vars__.CreatePlaceholder("subject_type", subjectType)
	sqlText__ += " "
	sqlText__ += "= 'fact' THEN coalesce( "
	sqlText__ += "(SELECT group_concat(fe.entity_id) FROM fact_entities fe "
	sqlText__ += "WHERE fe.fact_id = placed.subject_id), '' ) "
	sqlText__ += "WHEN "
	sqlText__ += vars__.CreatePlaceholder("subject_type", subjectType)
	sqlText__ += " "
	sqlText__ += "= 'observation' THEN coalesce( "
	sqlText__ += "(SELECT group_concat(DISTINCT fe.entity_id) "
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

func (q *generatedEmbeddingQueries) SelectChunksWithoutEmbedding(ctx context.Context, after int64, indexing modelg.InValues, model string, dimensions int64, limit int64) ([]*RecordText, error) {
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
	sqlText__ += "AND d.indexing IN ( "
	sqlText__ += collectErr__(indexing.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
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

func (q *generatedEmbeddingQueries) SelectEmbeddingsInFormat(ctx context.Context, subjectType string, subjectIDs modelg.InValues, model string, dimensions int64) ([]*SubjectVector, error) {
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

	sqlText__ += "SELECT subject_id, embedding FROM embeddings "
	sqlText__ += "WHERE subject_type = "
	sqlText__ += vars__.CreatePlaceholder("subject_type", subjectType)
	sqlText__ += " "
	sqlText__ += "AND subject_id IN ( "
	sqlText__ += collectErr__(subjectIDs.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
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
