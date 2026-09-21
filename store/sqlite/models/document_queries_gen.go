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
)

// sometimes required, sometimes not, avoid a compile error
var _ = strings.Contains
var _ = fmt.Errorf
var _ = errors.Join
var _ = sql.Drivers

type DocumentQueries struct {
	*generatedDocumentQueries
}

func NewDocumentQueries(db modelg.DB) DocumentQueries {
	return DocumentQueries{&generatedDocumentQueries{db}}
}

type generatedDocumentQueries struct {
	db modelg.DB
}

func (q *generatedDocumentQueries) getDb() modelg.DB {
	return q.db
}

var _ documentQueries = (*generatedDocumentQueries)(nil)

func (q *generatedDocumentQueries) CountDocuments(ctx context.Context, partitionID int64, conversation optional.Optional[string], tagKey optional.Optional[string], tagValue optional.Optional[string], search optional.Optional[string]) (int64, error) {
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

	sqlText__ += "SELECT count(*) FROM documents d "
	sqlText__ += "WHERE d.partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	if conversation.HasValue() {
		sqlText__ += "AND d.conversation = "
		sqlText__ += vars__.CreatePlaceholder("conversation", converters.Valuer(conversation, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	if tagKey.HasValue() {
		sqlText__ += "AND EXISTS (SELECT 1 FROM document_tags t "
		sqlText__ += "WHERE t.document_id = d.id AND t.key = "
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
		sqlText__ += "AND d.id IN (SELECT c.document_id FROM chunks c "
		sqlText__ += "JOIN memory_search ms ON ms.chunk_id = c.id "
		sqlText__ += "WHERE ms.id IN (SELECT rowid FROM memory_fts WHERE memory_fts MATCH "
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

func (q *generatedDocumentQueries) CountDocumentsByTag(ctx context.Context, partitionID int64, key string, value string) (int64, error) {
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

	sqlText__ += "SELECT count(*) FROM documents d "
	sqlText__ += "WHERE d.partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "AND EXISTS (SELECT 1 FROM document_tags t "
	sqlText__ += "WHERE t.document_id = d.id AND t.key = "
	sqlText__ += vars__.CreatePlaceholder("key", key)
	sqlText__ += " "
	sqlText__ += "AND t.value = "
	sqlText__ += vars__.CreatePlaceholder("value", value)
	sqlText__ += " "
	sqlText__ += ") ; "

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

func (q *generatedDocumentQueries) DeleteConversationDocuments(ctx context.Context, partitionID int64, conversation string) error {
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

	sqlText__ += "DELETE FROM documents "
	sqlText__ += "WHERE partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "AND conversation = "
	sqlText__ += vars__.CreatePlaceholder("conversation", conversation)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedDocumentQueries) DeleteDocument(ctx context.Context, documentID int64, partitionID int64) error {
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

	sqlText__ += "DELETE FROM documents WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("document_id", documentID)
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

func (q *generatedDocumentQueries) DeleteDocumentsByTag(ctx context.Context, partitionID int64, key string, value string) error {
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

	sqlText__ += "DELETE FROM documents "
	sqlText__ += "WHERE partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "AND id IN (SELECT document_id FROM document_tags WHERE key = "
	sqlText__ += vars__.CreatePlaceholder("key", key)
	sqlText__ += " "
	sqlText__ += "AND value = "
	sqlText__ += vars__.CreatePlaceholder("value", value)
	sqlText__ += " "
	sqlText__ += ") ; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedDocumentQueries) InsertDocument(ctx context.Context, params *DocumentCreateParams) (*Document, error) {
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

	sqlText__ += "INSERT INTO documents ( "
	sqlText__ += "partition_id, external_id, format, indexing, media_type, said_at, "
	sqlText__ += "ingested_at, conversation, sequence, speaker_name, speaker_role "
	sqlText__ += ") VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("partition_id", params.PartitionID)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("external_id", converters.Valuer(params.ExternalID, func(src__ string) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("format", params.Format)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("indexing", params.Indexing)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("media_type", params.MediaType)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("said_at", params.SaidAt)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("ingested_at", params.IngestedAt)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("conversation", params.Conversation)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("sequence", params.Sequence)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("speaker_name", converters.Valuer(params.SpeakerName, func(src__ string) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("speaker_role", converters.Valuer(params.SpeakerRole, func(src__ string) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ") "
	sqlText__ += "RETURNING *; "

	var result__ Document

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__2 := converters.Scanner(&result__.ExternalID, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__10 := converters.Scanner(&result__.SpeakerName, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__11 := converters.Scanner(&result__.SpeakerRole, func(dst__ *string) sql.Scanner {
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

				case "external_id":
					targets__[i__] = cvt__2

				case "format":
					targets__[i__] = &result__.Format

				case "indexing":
					targets__[i__] = &result__.Indexing

				case "media_type":
					targets__[i__] = &result__.MediaType

				case "said_at":
					targets__[i__] = &result__.SaidAt

				case "ingested_at":
					targets__[i__] = &result__.IngestedAt

				case "conversation":
					targets__[i__] = &result__.Conversation

				case "sequence":
					targets__[i__] = &result__.Sequence

				case "speaker_name":
					targets__[i__] = cvt__10

				case "speaker_role":
					targets__[i__] = cvt__11

				case "extracted":
					targets__[i__] = &result__.Extracted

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

func (q *generatedDocumentQueries) InsertDocumentTags(ctx context.Context, documentID int64, tags string) error {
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

	sqlText__ += "INSERT INTO document_tags (document_id, key, value) "
	sqlText__ += "SELECT "
	sqlText__ += vars__.CreatePlaceholder("document_id", documentID)
	sqlText__ += " "
	sqlText__ += ", json_extract(j.value, '$[0]' ), json_extract(j.value, '$[1]' ) "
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

func (q *generatedDocumentQueries) ListDocuments(ctx context.Context, sort DocumentSort, order Order, partitionID int64, cursor optional.Optional[string], conversation optional.Optional[string], tagKey optional.Optional[string], tagValue optional.Optional[string], search optional.Optional[string], preview int64, limit optional.Optional[int64]) (PagedRowSet[PreviewedDocument, string], error) {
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
	sqlText__ += "d.*, "
	sqlText__ += "(SELECT json_group_array(json_object( 'key' , t.key, 'value' , t.value) ORDER BY t.key, t.value) "
	sqlText__ += "FROM document_tags t WHERE t.document_id = d.id) AS tags, "
	sqlText__ += "CASE WHEN "
	sqlText__ += vars__.CreatePlaceholder("preview", preview)
	sqlText__ += " "
	sqlText__ += "> 0 THEN "
	sqlText__ += "coalesce((SELECT substr(c.text, 1, "
	sqlText__ += vars__.CreatePlaceholder("preview", preview)
	sqlText__ += " "
	sqlText__ += ") FROM chunks c "
	sqlText__ += "WHERE c.document_id = d.id ORDER BY c.idx LIMIT 1), '' ) "
	sqlText__ += "ELSE '' END AS preview, "
	sqlText__ += "CASE WHEN "
	sqlText__ += vars__.CreatePlaceholder("preview", preview)
	sqlText__ += " "
	sqlText__ += "> 0 THEN "
	sqlText__ += "EXISTS (SELECT 1 FROM chunks c WHERE c.document_id = d.id "
	sqlText__ += "AND (c.idx > 0 OR length(c.text) > "
	sqlText__ += vars__.CreatePlaceholder("preview", preview)
	sqlText__ += " "
	sqlText__ += ") ) "
	sqlText__ += "ELSE false END AS preview_truncated, "
	sqlText__ += collectErr__(sort.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += "AS __cursor, "
	sqlText__ += "lead(d.id) OVER (ORDER BY "
	sqlText__ += collectErr__(sort.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += collectErr__(order.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += ") IS NULL AS __last "
	sqlText__ += "FROM documents d "
	sqlText__ += "WHERE d.partition_id = "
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
	if conversation.HasValue() {
		sqlText__ += "AND d.conversation = "
		sqlText__ += vars__.CreatePlaceholder("conversation", converters.Valuer(conversation, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	if tagKey.HasValue() {
		sqlText__ += "AND EXISTS (SELECT 1 FROM document_tags t "
		sqlText__ += "WHERE t.document_id = d.id AND t.key = "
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
		sqlText__ += "AND d.id IN (SELECT c.document_id FROM chunks c "
		sqlText__ += "JOIN memory_search ms ON ms.chunk_id = c.id "
		sqlText__ += "WHERE ms.id IN (SELECT rowid FROM memory_fts WHERE memory_fts MATCH "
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

	var allRows__ []*PagedRow[PreviewedDocument, string]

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

		var result__ PagedRow[PreviewedDocument, string]

		cvt__10 := converters.Scanner(&result__.Row.TaggedDocument.Document.ExternalID, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__18 := converters.Scanner(&result__.Row.TaggedDocument.Document.SpeakerName, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__19 := converters.Scanner(&result__.Row.TaggedDocument.Document.SpeakerRole, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__7 := converters.JSONScanner(&result__.Row.TaggedDocument.Tags)

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = &result__.Row.TaggedDocument.Document.ID

			case "partition_id":
				targets__[i__] = &result__.Row.TaggedDocument.Document.PartitionID

			case "external_id":
				targets__[i__] = cvt__10

			case "format":
				targets__[i__] = &result__.Row.TaggedDocument.Document.Format

			case "indexing":
				targets__[i__] = &result__.Row.TaggedDocument.Document.Indexing

			case "media_type":
				targets__[i__] = &result__.Row.TaggedDocument.Document.MediaType

			case "said_at":
				targets__[i__] = &result__.Row.TaggedDocument.Document.SaidAt

			case "ingested_at":
				targets__[i__] = &result__.Row.TaggedDocument.Document.IngestedAt

			case "conversation":
				targets__[i__] = &result__.Row.TaggedDocument.Document.Conversation

			case "sequence":
				targets__[i__] = &result__.Row.TaggedDocument.Document.Sequence

			case "speaker_name":
				targets__[i__] = cvt__18

			case "speaker_role":
				targets__[i__] = cvt__19

			case "extracted":
				targets__[i__] = &result__.Row.TaggedDocument.Document.Extracted

			case "document":
				targets__[i__] = &result__.Row.TaggedDocument.Document

			case "tags":
				targets__[i__] = cvt__7

			case "tagged_document":
				targets__[i__] = &result__.Row.TaggedDocument

			case "preview":
				targets__[i__] = &result__.Row.Preview

			case "preview_truncated":
				targets__[i__] = &result__.Row.PreviewTruncated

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

func (q *generatedDocumentQueries) SelectConversationSizeInDocuments(ctx context.Context, partitionID int64, conversation string) (int64, error) {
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

	sqlText__ += "SELECT count(*) FROM documents "
	sqlText__ += "WHERE partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "AND conversation = "
	sqlText__ += vars__.CreatePlaceholder("conversation", conversation)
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

func (q *generatedDocumentQueries) SelectDocument(ctx context.Context, documentID int64, partitionID int64) (*TaggedDocument, error) {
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

	sqlText__ += "SELECT d.*, "
	sqlText__ += "(SELECT json_group_array(json_object( 'key' , t.key, 'value' , t.value) ORDER BY t.key, t.value) "
	sqlText__ += "FROM document_tags t WHERE t.document_id = d.id) AS tags "
	sqlText__ += "FROM documents d "
	sqlText__ += "WHERE d.id = "
	sqlText__ += vars__.CreatePlaceholder("document_id", documentID)
	sqlText__ += " "
	sqlText__ += "AND d.partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "; "

	var result__ TaggedDocument

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__4 := converters.Scanner(&result__.Document.ExternalID, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__12 := converters.Scanner(&result__.Document.SpeakerName, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__13 := converters.Scanner(&result__.Document.SpeakerRole, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.JSONScanner(&result__.Tags)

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
					targets__[i__] = &result__.Document.ID

				case "partition_id":
					targets__[i__] = &result__.Document.PartitionID

				case "external_id":
					targets__[i__] = cvt__4

				case "format":
					targets__[i__] = &result__.Document.Format

				case "indexing":
					targets__[i__] = &result__.Document.Indexing

				case "media_type":
					targets__[i__] = &result__.Document.MediaType

				case "said_at":
					targets__[i__] = &result__.Document.SaidAt

				case "ingested_at":
					targets__[i__] = &result__.Document.IngestedAt

				case "conversation":
					targets__[i__] = &result__.Document.Conversation

				case "sequence":
					targets__[i__] = &result__.Document.Sequence

				case "speaker_name":
					targets__[i__] = cvt__12

				case "speaker_role":
					targets__[i__] = cvt__13

				case "extracted":
					targets__[i__] = &result__.Document.Extracted

				case "document":
					targets__[i__] = &result__.Document

				case "tags":
					targets__[i__] = cvt__1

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

func (q *generatedDocumentQueries) SelectDocumentByExternalID(ctx context.Context, partitionID int64, externalID string) (*TaggedDocument, error) {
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

	sqlText__ += "SELECT d.*, "
	sqlText__ += "(SELECT json_group_array(json_object( 'key' , t.key, 'value' , t.value) ORDER BY t.key, t.value) "
	sqlText__ += "FROM document_tags t WHERE t.document_id = d.id) AS tags "
	sqlText__ += "FROM documents d "
	sqlText__ += "WHERE d.partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "AND d.external_id = "
	sqlText__ += vars__.CreatePlaceholder("external_id", externalID)
	sqlText__ += " "
	sqlText__ += "; "

	var result__ TaggedDocument

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__4 := converters.Scanner(&result__.Document.ExternalID, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__12 := converters.Scanner(&result__.Document.SpeakerName, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__13 := converters.Scanner(&result__.Document.SpeakerRole, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.JSONScanner(&result__.Tags)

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
					targets__[i__] = &result__.Document.ID

				case "partition_id":
					targets__[i__] = &result__.Document.PartitionID

				case "external_id":
					targets__[i__] = cvt__4

				case "format":
					targets__[i__] = &result__.Document.Format

				case "indexing":
					targets__[i__] = &result__.Document.Indexing

				case "media_type":
					targets__[i__] = &result__.Document.MediaType

				case "said_at":
					targets__[i__] = &result__.Document.SaidAt

				case "ingested_at":
					targets__[i__] = &result__.Document.IngestedAt

				case "conversation":
					targets__[i__] = &result__.Document.Conversation

				case "sequence":
					targets__[i__] = &result__.Document.Sequence

				case "speaker_name":
					targets__[i__] = cvt__12

				case "speaker_role":
					targets__[i__] = cvt__13

				case "extracted":
					targets__[i__] = &result__.Document.Extracted

				case "document":
					targets__[i__] = &result__.Document

				case "tags":
					targets__[i__] = cvt__1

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

func (q *generatedDocumentQueries) SelectDocumentTags(ctx context.Context, documentIDs modelg.InValues) ([]*DocumentTag, error) {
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

	sqlText__ += "SELECT document_id, key, value FROM document_tags "
	sqlText__ += "WHERE document_id IN ( "
	sqlText__ += collectErr__(documentIDs.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += ") "
	sqlText__ += "ORDER BY document_id, key, value; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*DocumentTag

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

		var result__ DocumentTag

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "document_id":
				targets__[i__] = &result__.DocumentID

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

func (q *generatedDocumentQueries) SelectDocuments(ctx context.Context, documentIDs modelg.InValues) ([]*Document, error) {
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

	sqlText__ += "SELECT * FROM documents "
	if documentIDs.HasValues() {
		sqlText__ += "WHERE "
		sqlText__ += "id IN ( "
		sqlText__ += collectErr__(documentIDs.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
		sqlText__ += ") "
	}

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*Document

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

		var result__ Document

		cvt__2 := converters.Scanner(&result__.ExternalID, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__10 := converters.Scanner(&result__.SpeakerName, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__11 := converters.Scanner(&result__.SpeakerRole, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = &result__.ID

			case "partition_id":
				targets__[i__] = &result__.PartitionID

			case "external_id":
				targets__[i__] = cvt__2

			case "format":
				targets__[i__] = &result__.Format

			case "indexing":
				targets__[i__] = &result__.Indexing

			case "media_type":
				targets__[i__] = &result__.MediaType

			case "said_at":
				targets__[i__] = &result__.SaidAt

			case "ingested_at":
				targets__[i__] = &result__.IngestedAt

			case "conversation":
				targets__[i__] = &result__.Conversation

			case "sequence":
				targets__[i__] = &result__.Sequence

			case "speaker_name":
				targets__[i__] = cvt__10

			case "speaker_role":
				targets__[i__] = cvt__11

			case "extracted":
				targets__[i__] = &result__.Extracted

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
