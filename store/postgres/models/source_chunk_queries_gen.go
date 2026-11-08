// Generated source. DO NOT EDIT
package models

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/partite-ai/mnemonic/store/postgres/converters"
	"github.com/partite-ai/modelg"
	"strings"
)

// sometimes required, sometimes not, avoid a compile error
var _ = strings.Contains
var _ = fmt.Errorf
var _ = errors.Join
var _ = sql.Drivers

type SourceChunkQueries struct {
	*generatedSourceChunkQueries
}

func NewSourceChunkQueries(db modelg.DB) SourceChunkQueries {
	return SourceChunkQueries{&generatedSourceChunkQueries{db}}
}

type generatedSourceChunkQueries struct {
	db modelg.DB
}

func (q *generatedSourceChunkQueries) getDb() modelg.DB {
	return q.db
}

var _ sourceChunkQueries = (*generatedSourceChunkQueries)(nil)

func (q *generatedSourceChunkQueries) SelectRecentChunkCosts(ctx context.Context, partitionID int64, conversation string, turns int64, filter ChunkFilter) ([]*ChunkCost, error) {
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

	sqlText__ += "SELECT c.id AS id, c.document_id AS document_id, c.idx AS idx, "
	sqlText__ += "c.tokens AS tokens, d.sequence AS sequence "
	sqlText__ += "FROM chunks c "
	sqlText__ += "JOIN documents d ON d.id = c.document_id "
	sqlText__ += "WHERE d.partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "AND d.conversation = "
	sqlText__ += vars__.CreatePlaceholder("conversation", conversation)
	sqlText__ += " "
	sqlText__ += "AND "
	sqlText__ += collectErr__(filter.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: "where"})) + " "
	sqlText__ += "AND d.sequence >= ( "
	sqlText__ += "SELECT min(recent.sequence) FROM ( "
	sqlText__ += "SELECT sequence FROM documents "
	sqlText__ += "WHERE partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "AND conversation = "
	sqlText__ += vars__.CreatePlaceholder("conversation", conversation)
	sqlText__ += " "
	sqlText__ += "ORDER BY sequence DESC "
	sqlText__ += "LIMIT (CASE WHEN "
	sqlText__ += vars__.CreatePlaceholder("turns", turns)
	sqlText__ += " "
	sqlText__ += "< 0 THEN NULL ELSE "
	sqlText__ += vars__.CreatePlaceholder("turns", turns)
	sqlText__ += " "
	sqlText__ += "END)) AS recent) "
	sqlText__ += "ORDER BY d.sequence DESC, c.idx; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*ChunkCost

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

		var result__ ChunkCost

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = &result__.ID

			case "document_id":
				targets__[i__] = &result__.DocumentID

			case "idx":
				targets__[i__] = &result__.Idx

			case "sequence":
				targets__[i__] = &result__.Sequence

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

func (q *generatedSourceChunkQueries) SelectSourceChunks(ctx context.Context, partitionID int64, chunkIDs IDs) ([]*SourceChunk, error) {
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

	sqlText__ += "SELECT c.id AS id, c.document_id AS document_id, c.idx AS idx, c.text AS text, "
	sqlText__ += "c.tokens AS tokens, d.sequence AS sequence, d.said_at AS said_at, "
	sqlText__ += "d.speaker_name AS speaker_name, d.speaker_role AS speaker_role "
	sqlText__ += "FROM chunks c "
	sqlText__ += "JOIN documents d ON d.id = c.document_id "
	sqlText__ += "WHERE c.id = ANY( "
	sqlText__ += vars__.CreatePlaceholder("chunk_ids", chunkIDs)
	sqlText__ += " "
	sqlText__ += ") AND d.partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "ORDER BY d.sequence, d.id, c.idx; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*SourceChunk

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

		var result__ SourceChunk

		cvt__7 := converters.Scanner(&result__.SpeakerName, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__8 := converters.Scanner(&result__.SpeakerRole, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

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

			case "tokens":
				targets__[i__] = &result__.Tokens

			case "sequence":
				targets__[i__] = &result__.Sequence

			case "said_at":
				targets__[i__] = &result__.SaidAt

			case "speaker_name":
				targets__[i__] = cvt__7

			case "speaker_role":
				targets__[i__] = cvt__8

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

func (q *generatedSourceChunkQueries) SelectSourceChunksAfter(ctx context.Context, partitionID int64, chunkID int64, limit int64) ([]*SourceChunk, error) {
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

	sqlText__ += "WITH here AS ( "
	sqlText__ += "SELECT c.idx AS idx, c.document_id AS document_id, d.partition_id AS partition_id, "
	sqlText__ += "d.conversation AS conversation, d.sequence AS sequence "
	sqlText__ += "FROM chunks c JOIN documents d ON d.id = c.document_id "
	sqlText__ += "WHERE c.id = "
	sqlText__ += vars__.CreatePlaceholder("chunk_id", chunkID)
	sqlText__ += " "
	sqlText__ += "AND d.partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += ") "
	sqlText__ += "SELECT c.id AS id, c.document_id AS document_id, c.idx AS idx, c.text AS text, "
	sqlText__ += "c.tokens AS tokens, d.sequence AS sequence, d.said_at AS said_at, "
	sqlText__ += "d.speaker_name AS speaker_name, d.speaker_role AS speaker_role "
	sqlText__ += "FROM chunks c "
	sqlText__ += "JOIN documents d ON d.id = c.document_id "
	sqlText__ += "CROSS JOIN here h "
	sqlText__ += "WHERE d.partition_id = h.partition_id "
	sqlText__ += "AND ( "
	sqlText__ += "(c.document_id = h.document_id AND c.idx > h.idx) "
	sqlText__ += "OR (h.conversation <> '' AND d.conversation = h.conversation "
	sqlText__ += "AND d.sequence > h.sequence) "
	sqlText__ += ") "
	sqlText__ += "ORDER BY d.sequence, c.idx "
	sqlText__ += "LIMIT "
	sqlText__ += vars__.CreatePlaceholder("limit", limit)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*SourceChunk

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

		var result__ SourceChunk

		cvt__7 := converters.Scanner(&result__.SpeakerName, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__8 := converters.Scanner(&result__.SpeakerRole, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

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

			case "tokens":
				targets__[i__] = &result__.Tokens

			case "sequence":
				targets__[i__] = &result__.Sequence

			case "said_at":
				targets__[i__] = &result__.SaidAt

			case "speaker_name":
				targets__[i__] = cvt__7

			case "speaker_role":
				targets__[i__] = cvt__8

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

func (q *generatedSourceChunkQueries) SelectSourceChunksBefore(ctx context.Context, partitionID int64, chunkID int64, limit int64) ([]*SourceChunk, error) {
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

	sqlText__ += "WITH here AS ( "
	sqlText__ += "SELECT c.idx AS idx, c.document_id AS document_id, d.partition_id AS partition_id, "
	sqlText__ += "d.conversation AS conversation, d.sequence AS sequence "
	sqlText__ += "FROM chunks c JOIN documents d ON d.id = c.document_id "
	sqlText__ += "WHERE c.id = "
	sqlText__ += vars__.CreatePlaceholder("chunk_id", chunkID)
	sqlText__ += " "
	sqlText__ += "AND d.partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += ") "
	sqlText__ += "SELECT c.id AS id, c.document_id AS document_id, c.idx AS idx, c.text AS text, "
	sqlText__ += "c.tokens AS tokens, d.sequence AS sequence, d.said_at AS said_at, "
	sqlText__ += "d.speaker_name AS speaker_name, d.speaker_role AS speaker_role "
	sqlText__ += "FROM chunks c "
	sqlText__ += "JOIN documents d ON d.id = c.document_id "
	sqlText__ += "CROSS JOIN here h "
	sqlText__ += "WHERE d.partition_id = h.partition_id "
	sqlText__ += "AND ( "
	sqlText__ += "(c.document_id = h.document_id AND c.idx < h.idx) "
	sqlText__ += "OR (h.conversation <> '' AND d.conversation = h.conversation "
	sqlText__ += "AND d.sequence < h.sequence) "
	sqlText__ += ") "
	sqlText__ += "ORDER BY d.sequence DESC, c.idx DESC "
	sqlText__ += "LIMIT "
	sqlText__ += vars__.CreatePlaceholder("limit", limit)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*SourceChunk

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

		var result__ SourceChunk

		cvt__7 := converters.Scanner(&result__.SpeakerName, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__8 := converters.Scanner(&result__.SpeakerRole, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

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

			case "tokens":
				targets__[i__] = &result__.Tokens

			case "sequence":
				targets__[i__] = &result__.Sequence

			case "said_at":
				targets__[i__] = &result__.SaidAt

			case "speaker_name":
				targets__[i__] = cvt__7

			case "speaker_role":
				targets__[i__] = cvt__8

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
