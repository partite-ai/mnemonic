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
)

// sometimes required, sometimes not, avoid a compile error
var _ = strings.Contains
var _ = fmt.Errorf
var _ = errors.Join
var _ = sql.Drivers

type ChunkQueries struct {
	*generatedChunkQueries
}

func NewChunkQueries(db modelg.DB) ChunkQueries {
	return ChunkQueries{&generatedChunkQueries{db}}
}

type generatedChunkQueries struct {
	db modelg.DB
}

func (q *generatedChunkQueries) getDb() modelg.DB {
	return q.db
}

var _ chunkQueries = (*generatedChunkQueries)(nil)

func (q *generatedChunkQueries) InsertChunks(ctx context.Context, documentID int64, idxs IDs, texts Names, indexed Flags, tokens IDs, partitionID int64, conversation string) error {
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

	sqlText__ += "INSERT INTO chunks (document_id, idx, text, indexed, partition_id, conversation, tokens) "
	sqlText__ += "SELECT "
	sqlText__ += vars__.CreatePlaceholder("document_id", documentID)
	sqlText__ += " "
	sqlText__ += ", w.idx, w.text, w.indexed, "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("conversation", conversation)
	sqlText__ += " "
	sqlText__ += ", w.tokens "
	sqlText__ += "FROM unnest(( "
	sqlText__ += vars__.CreatePlaceholder("idxs", idxs)
	sqlText__ += " "
	sqlText__ += ") ::bigint[], "
	sqlText__ += "( "
	sqlText__ += vars__.CreatePlaceholder("texts", texts)
	sqlText__ += " "
	sqlText__ += ") ::text[], "
	sqlText__ += "( "
	sqlText__ += vars__.CreatePlaceholder("indexed", indexed)
	sqlText__ += " "
	sqlText__ += ") ::boolean[], "
	sqlText__ += "( "
	sqlText__ += vars__.CreatePlaceholder("tokens", tokens)
	sqlText__ += " "
	sqlText__ += ") ::bigint[]) AS w(idx, text, indexed, tokens); "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedChunkQueries) ListDocumentChunks(ctx context.Context, order Order, documentID int64, cursor optional.Optional[string], limit optional.Optional[int64]) (PagedRowSet[Chunk, string], error) {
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
	sqlText__ += "c.*, "
	sqlText__ += "lpad(c.idx::text, 20, '0' ) AS __cursor, "
	sqlText__ += "lead(c.id) OVER (ORDER BY c.idx "
	sqlText__ += collectErr__(order.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += ") IS NULL AS __last "
	sqlText__ += "FROM chunks c "
	sqlText__ += "WHERE c.document_id = "
	sqlText__ += vars__.CreatePlaceholder("document_id", documentID)
	sqlText__ += " "
	if cursor.HasValue() {
		sqlText__ += "AND lpad(c.idx::text, 20, '0' ) "
		sqlText__ += collectErr__(order.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: "compare"})) + " "
		sqlText__ += vars__.CreatePlaceholder("cursor", converters.Valuer(cursor, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	sqlText__ += "ORDER BY c.idx "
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

	var allRows__ []*PagedRow[Chunk, string]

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

		var result__ PagedRow[Chunk, string]

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = &result__.Row.ID

			case "document_id":
				targets__[i__] = &result__.Row.DocumentID

			case "idx":
				targets__[i__] = &result__.Row.Idx

			case "text":
				targets__[i__] = &result__.Row.Text

			case "indexed":
				targets__[i__] = &result__.Row.Indexed

			case "partition_id":
				targets__[i__] = &result__.Row.PartitionID

			case "conversation":
				targets__[i__] = &result__.Row.Conversation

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

func (q *generatedChunkQueries) SelectChunks(ctx context.Context, chunkIDs IDs) ([]*Chunk, error) {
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

	sqlText__ += "SELECT * FROM chunks "
	if chunkIDs.HasValues() {
		sqlText__ += "WHERE "
		sqlText__ += "id = ANY( "
		sqlText__ += vars__.CreatePlaceholder("chunk_ids", chunkIDs)
		sqlText__ += " "
		sqlText__ += ") "
	}

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*Chunk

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

		var result__ Chunk

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = &result__.ID

			case "document_id":
				targets__[i__] = &result__.DocumentID

			case "idx":
				targets__[i__] = &result__.Idx

			case "text":
				targets__[i__] = &result__.Text

			case "indexed":
				targets__[i__] = &result__.Indexed

			case "partition_id":
				targets__[i__] = &result__.PartitionID

			case "conversation":
				targets__[i__] = &result__.Conversation

			case "tokens":
				targets__[i__] = &result__.Tokens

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

func (q *generatedChunkQueries) SelectQueryTermStats(ctx context.Context, text string) ([]*TermCount, error) {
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

	sqlText__ += "WITH lex AS ( "
	sqlText__ += "SELECT t.lexeme AS term, t.positions[1] AS at "
	sqlText__ += "FROM unnest(to_tsvector( 'mnemonic' , "
	sqlText__ += vars__.CreatePlaceholder("text", text)
	sqlText__ += " "
	sqlText__ += ") ) AS t "
	sqlText__ += "), "
	sqlText__ += "common AS ( "
	sqlText__ += "SELECT e.term AS term, s.most_common_elem_freqs[e.n] AS share "
	sqlText__ += "FROM pg_stats s "
	sqlText__ += "CROSS JOIN LATERAL unnest(s.most_common_elems::text::text[]) "
	sqlText__ += "WITH ORDINALITY AS e(term, n) "
	sqlText__ += "WHERE s.schemaname = current_schema() "
	sqlText__ += "AND s.tablename = 'memory_search' "
	sqlText__ += "AND s.attname = 'search' "
	sqlText__ += ") "
	sqlText__ += "SELECT l.term AS term, "
	sqlText__ += "coalesce(max(c.share), 0)::double precision AS share, "
	sqlText__ += "(count(c.term) > 0 OR EXISTS ( "
	sqlText__ += "SELECT 1 FROM memory_search m "
	sqlText__ += "WHERE m.search @@ plainto_tsquery( 'mnemonic' , l.term))) AS held, "
	sqlText__ += "greatest((SELECT held.reltuples FROM pg_class held "
	sqlText__ += "WHERE held.oid = 'memory_search' ::regclass), 0)::bigint AS total "
	sqlText__ += "FROM lex l "
	sqlText__ += "LEFT JOIN common c ON c.term = l.term "
	sqlText__ += "GROUP BY l.at, l.term "
	sqlText__ += "ORDER BY l.at, l.term; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*TermCount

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

		var result__ TermCount

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "term":
				targets__[i__] = &result__.Term

			case "share":
				targets__[i__] = &result__.Share

			case "held":
				targets__[i__] = &result__.Held

			case "total":
				targets__[i__] = &result__.Total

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

func (q *generatedChunkQueries) SelectQueryTerms(ctx context.Context, config string, text string) ([]string, error) {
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

	sqlText__ += "SELECT t.lexeme AS term "
	sqlText__ += "FROM unnest(to_tsvector(( "
	sqlText__ += vars__.CreatePlaceholder("config", config)
	sqlText__ += " "
	sqlText__ += ") ::regconfig, "
	sqlText__ += vars__.CreatePlaceholder("text", text)
	sqlText__ += " "
	sqlText__ += ") ) AS t "
	sqlText__ += "ORDER BY t.positions[1], t.lexeme; "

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
