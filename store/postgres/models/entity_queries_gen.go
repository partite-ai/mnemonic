// Generated source. DO NOT EDIT
package models

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/partite-ai/modelg"
	"strings"
	"time"
)

// sometimes required, sometimes not, avoid a compile error
var _ = strings.Contains
var _ = fmt.Errorf
var _ = errors.Join
var _ = sql.Drivers

type EntityQueries struct {
	*generatedEntityQueries
}

func NewEntityQueries(db modelg.DB) EntityQueries {
	return EntityQueries{&generatedEntityQueries{db}}
}

type generatedEntityQueries struct {
	db modelg.DB
}

func (q *generatedEntityQueries) getDb() modelg.DB {
	return q.db
}

var _ entityQueries = (*generatedEntityQueries)(nil)

func (q *generatedEntityQueries) InsertEntities(ctx context.Context, partitionID int64, names Names, normalizedNames Names, mentions int64, firstSeen time.Time, lastSeen time.Time) ([]*NamedEntity, error) {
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

	sqlText__ += "INSERT INTO entities (partition_id, name, normalized_name, mentions, first_seen, last_seen) "
	sqlText__ += "SELECT "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += ", w.name, w.normalized_name, "
	sqlText__ += vars__.CreatePlaceholder("mentions", mentions)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("first_seen", firstSeen)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("last_seen", lastSeen)
	sqlText__ += " "
	sqlText__ += "FROM (SELECT DISTINCT ON (u.normalized_name) u.name, u.normalized_name "
	sqlText__ += "FROM unnest(( "
	sqlText__ += vars__.CreatePlaceholder("names", names)
	sqlText__ += " "
	sqlText__ += ") ::text[], "
	sqlText__ += "( "
	sqlText__ += vars__.CreatePlaceholder("normalized_names", normalizedNames)
	sqlText__ += " "
	sqlText__ += ") ::text[]) AS u(name, normalized_name)) w "
	sqlText__ += "ON CONFLICT (partition_id, normalized_name) DO UPDATE SET name = entities.name "
	sqlText__ += "RETURNING id, normalized_name; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*NamedEntity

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

		var result__ NamedEntity

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = &result__.ID

			case "normalized_name":
				targets__[i__] = &result__.NormalizedName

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

func (q *generatedEntityQueries) SearchEntityText(ctx context.Context, name string, partitionID int64, limit int64) ([]*Entity, error) {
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

	sqlText__ += "SELECT e.* FROM entities e "
	sqlText__ += "WHERE e.partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "AND e.normalized_name % "
	sqlText__ += vars__.CreatePlaceholder("name", name)
	sqlText__ += " "
	sqlText__ += "ORDER BY similarity(e.normalized_name, "
	sqlText__ += vars__.CreatePlaceholder("name", name)
	sqlText__ += " "
	sqlText__ += ") DESC, e.id "
	sqlText__ += "LIMIT "
	sqlText__ += vars__.CreatePlaceholder("limit", limit)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*Entity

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

		var result__ Entity

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = &result__.ID

			case "partition_id":
				targets__[i__] = &result__.PartitionID

			case "name":
				targets__[i__] = &result__.Name

			case "normalized_name":
				targets__[i__] = &result__.NormalizedName

			case "mentions":
				targets__[i__] = &result__.Mentions

			case "first_seen":
				targets__[i__] = &result__.FirstSeen

			case "last_seen":
				targets__[i__] = &result__.LastSeen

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

func (q *generatedEntityQueries) SelectCoOccurrences(ctx context.Context, partitionID int64, of int64, with IDs) ([]*CoOccurrence, error) {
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

	sqlText__ += "SELECT lower, higher, count FROM entity_cooccurrences "
	sqlText__ += "WHERE EXISTS (SELECT 1 FROM entities WHERE partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "AND id = "
	sqlText__ += vars__.CreatePlaceholder("of", of)
	sqlText__ += " "
	sqlText__ += ") "
	sqlText__ += "AND ((lower = "
	sqlText__ += vars__.CreatePlaceholder("of", of)
	sqlText__ += " "
	sqlText__ += "AND higher = ANY( "
	sqlText__ += vars__.CreatePlaceholder("with", with)
	sqlText__ += " "
	sqlText__ += ") ) OR (higher = "
	sqlText__ += vars__.CreatePlaceholder("of", of)
	sqlText__ += " "
	sqlText__ += "AND lower = ANY( "
	sqlText__ += vars__.CreatePlaceholder("with", with)
	sqlText__ += " "
	sqlText__ += ") )); "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*CoOccurrence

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

		var result__ CoOccurrence

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "lower":
				targets__[i__] = &result__.Lower

			case "higher":
				targets__[i__] = &result__.Higher

			case "count":
				targets__[i__] = &result__.Count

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

func (q *generatedEntityQueries) SelectDegrees(ctx context.Context, partitionID int64, entityIDs IDs) ([]*Degree, error) {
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

	sqlText__ += "SELECT id, ( "
	sqlText__ += "SELECT count(*) FROM entity_cooccurrences "
	sqlText__ += "WHERE lower = entities.id OR higher = entities.id "
	sqlText__ += ") AS degree "
	sqlText__ += "FROM entities WHERE partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "AND id = ANY( "
	sqlText__ += vars__.CreatePlaceholder("entity_ids", entityIDs)
	sqlText__ += " "
	sqlText__ += ") ; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*Degree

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

		var result__ Degree

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = &result__.ID

			case "degree":
				targets__[i__] = &result__.Degree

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

func (q *generatedEntityQueries) SelectEntities(ctx context.Context, partitionID int64, entityIDs IDs) ([]*Entity, error) {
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

	sqlText__ += "SELECT * FROM entities "
	sqlText__ += "WHERE partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "AND id = ANY( "
	sqlText__ += vars__.CreatePlaceholder("entity_ids", entityIDs)
	sqlText__ += " "
	sqlText__ += ") ; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*Entity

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

		var result__ Entity

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = &result__.ID

			case "partition_id":
				targets__[i__] = &result__.PartitionID

			case "name":
				targets__[i__] = &result__.Name

			case "normalized_name":
				targets__[i__] = &result__.NormalizedName

			case "mentions":
				targets__[i__] = &result__.Mentions

			case "first_seen":
				targets__[i__] = &result__.FirstSeen

			case "last_seen":
				targets__[i__] = &result__.LastSeen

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

func (q *generatedEntityQueries) SelectEntitiesByName(ctx context.Context, partitionID int64, names Names) ([]*Entity, error) {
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

	sqlText__ += "SELECT * FROM entities "
	sqlText__ += "WHERE partition_id = "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += "AND normalized_name = ANY( "
	sqlText__ += vars__.CreatePlaceholder("names", names)
	sqlText__ += " "
	sqlText__ += ") ; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*Entity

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

		var result__ Entity

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = &result__.ID

			case "partition_id":
				targets__[i__] = &result__.PartitionID

			case "name":
				targets__[i__] = &result__.Name

			case "normalized_name":
				targets__[i__] = &result__.NormalizedName

			case "mentions":
				targets__[i__] = &result__.Mentions

			case "first_seen":
				targets__[i__] = &result__.FirstSeen

			case "last_seen":
				targets__[i__] = &result__.LastSeen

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
