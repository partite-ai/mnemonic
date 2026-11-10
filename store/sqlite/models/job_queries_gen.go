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
	"strings"
	"time"
)

// sometimes required, sometimes not, avoid a compile error
var _ = strings.Contains
var _ = fmt.Errorf
var _ = errors.Join
var _ = sql.Drivers

type JobQueries struct {
	*generatedJobQueries
}

func NewJobQueries(db modelg.DB) JobQueries {
	return JobQueries{&generatedJobQueries{db}}
}

type generatedJobQueries struct {
	db modelg.DB
}

func (q *generatedJobQueries) getDb() modelg.DB {
	return q.db
}

var _ jobQueries = (*generatedJobQueries)(nil)

func (q *generatedJobQueries) ClaimJobs(ctx context.Context, claimantID int64, now time.Time, types modelg.InValues, partitions modelg.InValues, limit int) ([]*Job, error) {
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

	sqlText__ += "UPDATE jobs SET claimed_by = "
	sqlText__ += vars__.CreatePlaceholder("claimant_id", claimantID)
	sqlText__ += " "
	sqlText__ += "WHERE id IN ( "
	sqlText__ += "SELECT id FROM jobs "
	sqlText__ += "WHERE claimed_by IS NULL "
	sqlText__ += "AND run_after <= "
	sqlText__ += vars__.CreatePlaceholder("now", now)
	sqlText__ += " "
	if types.HasValues() {
		sqlText__ += "AND type IN ( "
		sqlText__ += collectErr__(types.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
		sqlText__ += ") "
	}
	if partitions.HasValues() {
		sqlText__ += "AND partition_id IN (SELECT id FROM partitions WHERE key IN ( "
		sqlText__ += collectErr__(partitions.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
		sqlText__ += ") ) "
	}
	sqlText__ += "ORDER BY id "
	sqlText__ += "LIMIT "
	sqlText__ += vars__.CreatePlaceholder("limit", limit)
	sqlText__ += " "
	sqlText__ += ") "
	sqlText__ += "RETURNING *; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*Job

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

		var result__ Job

		cvt__7 := converters.Scanner(&result__.LastFailedAt, func(dst__ *time.Time) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__8 := converters.Scanner(&result__.LastFailedReason, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__10 := converters.Scanner(&result__.ClaimedBy, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__12 := converters.Scanner(&result__.UniqueKey, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = &result__.ID

			case "partition_id":
				targets__[i__] = &result__.PartitionID

			case "type":
				targets__[i__] = &result__.Type

			case "subject_type":
				targets__[i__] = &result__.SubjectType

			case "subject_id":
				targets__[i__] = &result__.SubjectID

			case "payload":
				targets__[i__] = &result__.Payload

			case "attempts":
				targets__[i__] = &result__.Attempts

			case "last_failed_at":
				targets__[i__] = cvt__7

			case "last_failed_reason":
				targets__[i__] = cvt__8

			case "run_after":
				targets__[i__] = &result__.RunAfter

			case "claimed_by":
				targets__[i__] = cvt__10

			case "created_at":
				targets__[i__] = &result__.CreatedAt

			case "unique_key":
				targets__[i__] = cvt__12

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

func (q *generatedJobQueries) CountJobsOfSubjects(ctx context.Context, type_ string, subjectType string, subjectIDs modelg.InValues) (int64, error) {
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

	sqlText__ += "SELECT count(*) FROM jobs "
	sqlText__ += "WHERE type = "
	sqlText__ += vars__.CreatePlaceholder("type", type_)
	sqlText__ += " "
	sqlText__ += "AND subject_type = "
	sqlText__ += vars__.CreatePlaceholder("subject_type", subjectType)
	sqlText__ += " "
	sqlText__ += "AND subject_id IN ( "
	sqlText__ += collectErr__(subjectIDs.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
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

func (q *generatedJobQueries) DeleteClaimedJob(ctx context.Context, jobID int64, claimantID int64) (*Job, error) {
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

	sqlText__ += "DELETE FROM jobs WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("job_id", jobID)
	sqlText__ += " "
	sqlText__ += "AND claimed_by = "
	sqlText__ += vars__.CreatePlaceholder("claimant_id", claimantID)
	sqlText__ += " "
	sqlText__ += "RETURNING *; "

	var result__ Job

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__7 := converters.Scanner(&result__.LastFailedAt, func(dst__ *time.Time) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__8 := converters.Scanner(&result__.LastFailedReason, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__10 := converters.Scanner(&result__.ClaimedBy, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__12 := converters.Scanner(&result__.UniqueKey, func(dst__ *string) sql.Scanner {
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

				case "type":
					targets__[i__] = &result__.Type

				case "subject_type":
					targets__[i__] = &result__.SubjectType

				case "subject_id":
					targets__[i__] = &result__.SubjectID

				case "payload":
					targets__[i__] = &result__.Payload

				case "attempts":
					targets__[i__] = &result__.Attempts

				case "last_failed_at":
					targets__[i__] = cvt__7

				case "last_failed_reason":
					targets__[i__] = cvt__8

				case "run_after":
					targets__[i__] = &result__.RunAfter

				case "claimed_by":
					targets__[i__] = cvt__10

				case "created_at":
					targets__[i__] = &result__.CreatedAt

				case "unique_key":
					targets__[i__] = cvt__12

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

func (q *generatedJobQueries) InsertDocumentChunkJobs(ctx context.Context, partitionID int64, type_ string, subjectType string, payload []byte, createdAt time.Time, documentID int64) error {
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

	sqlText__ += "INSERT INTO jobs ( "
	sqlText__ += "partition_id, type, subject_type, subject_id, payload, "
	sqlText__ += "attempts, run_after, created_at "
	sqlText__ += ") "
	sqlText__ += "SELECT "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("type", type_)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("subject_type", subjectType)
	sqlText__ += " "
	sqlText__ += ", c.id, "
	sqlText__ += vars__.CreatePlaceholder("payload", payload)
	sqlText__ += " "
	sqlText__ += ", 0, "
	sqlText__ += vars__.CreatePlaceholder("created_at", createdAt)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("created_at", createdAt)
	sqlText__ += " "
	sqlText__ += "FROM chunks c "
	sqlText__ += "WHERE c.document_id = "
	sqlText__ += vars__.CreatePlaceholder("document_id", documentID)
	sqlText__ += " "
	sqlText__ += "ORDER BY c.idx; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedJobQueries) InsertJob(ctx context.Context, params *JobCreateParams) (*Job, error) {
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

	sqlText__ += "INSERT INTO jobs ( "
	sqlText__ += "partition_id, type, subject_type, subject_id, payload, "
	sqlText__ += "attempts, last_failed_at, last_failed_reason, run_after, claimed_by, created_at, "
	sqlText__ += "unique_key "
	sqlText__ += ") VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("partition_id", params.PartitionID)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("type", params.Type)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("subject_type", params.SubjectType)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("subject_id", params.SubjectID)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("payload", params.Payload)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("attempts", params.Attempts)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("last_failed_at", converters.Valuer(params.LastFailedAt, func(src__ time.Time) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("last_failed_reason", converters.Valuer(params.LastFailedReason, func(src__ string) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("run_after", params.RunAfter)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("claimed_by", converters.Valuer(params.ClaimedBy, func(src__ int64) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("created_at", params.CreatedAt)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("unique_key", converters.Valuer(params.UniqueKey, func(src__ string) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ") "
	sqlText__ += "RETURNING *; "

	var result__ Job

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__7 := converters.Scanner(&result__.LastFailedAt, func(dst__ *time.Time) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__8 := converters.Scanner(&result__.LastFailedReason, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__10 := converters.Scanner(&result__.ClaimedBy, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__12 := converters.Scanner(&result__.UniqueKey, func(dst__ *string) sql.Scanner {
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

				case "type":
					targets__[i__] = &result__.Type

				case "subject_type":
					targets__[i__] = &result__.SubjectType

				case "subject_id":
					targets__[i__] = &result__.SubjectID

				case "payload":
					targets__[i__] = &result__.Payload

				case "attempts":
					targets__[i__] = &result__.Attempts

				case "last_failed_at":
					targets__[i__] = cvt__7

				case "last_failed_reason":
					targets__[i__] = cvt__8

				case "run_after":
					targets__[i__] = &result__.RunAfter

				case "claimed_by":
					targets__[i__] = cvt__10

				case "created_at":
					targets__[i__] = &result__.CreatedAt

				case "unique_key":
					targets__[i__] = cvt__12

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

func (q *generatedJobQueries) InsertUniqueJob(ctx context.Context, partitionID int64, type_ string, subjectType string, subjectID string, payload []byte, runAfter time.Time, createdAt time.Time, uniqueKey string) (*Job, error) {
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

	sqlText__ += "INSERT INTO jobs ( "
	sqlText__ += "partition_id, type, subject_type, subject_id, payload, "
	sqlText__ += "attempts, last_failed_at, last_failed_reason, run_after, claimed_by, created_at, "
	sqlText__ += "unique_key "
	sqlText__ += ") VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("partition_id", partitionID)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("type", type_)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("subject_type", subjectType)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("subject_id", subjectID)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("payload", payload)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "0, NULL, NULL, "
	sqlText__ += vars__.CreatePlaceholder("run_after", runAfter)
	sqlText__ += " "
	sqlText__ += ", NULL, "
	sqlText__ += vars__.CreatePlaceholder("created_at", createdAt)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("unique_key", uniqueKey)
	sqlText__ += " "
	sqlText__ += ") "
	sqlText__ += "ON CONFLICT (unique_key) WHERE unique_key IS NOT NULL DO UPDATE "
	sqlText__ += "SET run_after = min(jobs.run_after, excluded.run_after) "
	sqlText__ += "WHERE jobs.claimed_by IS NULL "
	sqlText__ += "RETURNING *; "

	var result__ Job

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__7 := converters.Scanner(&result__.LastFailedAt, func(dst__ *time.Time) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__8 := converters.Scanner(&result__.LastFailedReason, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__10 := converters.Scanner(&result__.ClaimedBy, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__12 := converters.Scanner(&result__.UniqueKey, func(dst__ *string) sql.Scanner {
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

				case "type":
					targets__[i__] = &result__.Type

				case "subject_type":
					targets__[i__] = &result__.SubjectType

				case "subject_id":
					targets__[i__] = &result__.SubjectID

				case "payload":
					targets__[i__] = &result__.Payload

				case "attempts":
					targets__[i__] = &result__.Attempts

				case "last_failed_at":
					targets__[i__] = cvt__7

				case "last_failed_reason":
					targets__[i__] = cvt__8

				case "run_after":
					targets__[i__] = &result__.RunAfter

				case "claimed_by":
					targets__[i__] = cvt__10

				case "created_at":
					targets__[i__] = &result__.CreatedAt

				case "unique_key":
					targets__[i__] = cvt__12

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

func (q *generatedJobQueries) ReleaseAllClaims(ctx context.Context) ([]*Job, error) {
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

	sqlText__ += "UPDATE jobs SET claimed_by = NULL WHERE claimed_by IS NOT NULL "
	sqlText__ += "RETURNING *; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*Job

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

		var result__ Job

		cvt__7 := converters.Scanner(&result__.LastFailedAt, func(dst__ *time.Time) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__8 := converters.Scanner(&result__.LastFailedReason, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__10 := converters.Scanner(&result__.ClaimedBy, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__12 := converters.Scanner(&result__.UniqueKey, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = &result__.ID

			case "partition_id":
				targets__[i__] = &result__.PartitionID

			case "type":
				targets__[i__] = &result__.Type

			case "subject_type":
				targets__[i__] = &result__.SubjectType

			case "subject_id":
				targets__[i__] = &result__.SubjectID

			case "payload":
				targets__[i__] = &result__.Payload

			case "attempts":
				targets__[i__] = &result__.Attempts

			case "last_failed_at":
				targets__[i__] = cvt__7

			case "last_failed_reason":
				targets__[i__] = cvt__8

			case "run_after":
				targets__[i__] = &result__.RunAfter

			case "claimed_by":
				targets__[i__] = cvt__10

			case "created_at":
				targets__[i__] = &result__.CreatedAt

			case "unique_key":
				targets__[i__] = cvt__12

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

func (q *generatedJobQueries) ReleaseClaimedJob(ctx context.Context, jobID int64, claimantID int64) (*Job, error) {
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

	sqlText__ += "UPDATE jobs SET claimed_by = NULL "
	sqlText__ += "WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("job_id", jobID)
	sqlText__ += " "
	sqlText__ += "AND claimed_by = "
	sqlText__ += vars__.CreatePlaceholder("claimant_id", claimantID)
	sqlText__ += " "
	sqlText__ += "RETURNING *; "

	var result__ Job

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__7 := converters.Scanner(&result__.LastFailedAt, func(dst__ *time.Time) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__8 := converters.Scanner(&result__.LastFailedReason, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__10 := converters.Scanner(&result__.ClaimedBy, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__12 := converters.Scanner(&result__.UniqueKey, func(dst__ *string) sql.Scanner {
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

				case "type":
					targets__[i__] = &result__.Type

				case "subject_type":
					targets__[i__] = &result__.SubjectType

				case "subject_id":
					targets__[i__] = &result__.SubjectID

				case "payload":
					targets__[i__] = &result__.Payload

				case "attempts":
					targets__[i__] = &result__.Attempts

				case "last_failed_at":
					targets__[i__] = cvt__7

				case "last_failed_reason":
					targets__[i__] = cvt__8

				case "run_after":
					targets__[i__] = &result__.RunAfter

				case "claimed_by":
					targets__[i__] = cvt__10

				case "created_at":
					targets__[i__] = &result__.CreatedAt

				case "unique_key":
					targets__[i__] = cvt__12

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

func (q *generatedJobQueries) ReleaseClaimsOf(ctx context.Context, claimantID int64) error {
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

	sqlText__ += "UPDATE jobs SET claimed_by = NULL WHERE claimed_by = "
	sqlText__ += vars__.CreatePlaceholder("claimant_id", claimantID)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedJobQueries) RetryClaimedJob(ctx context.Context, jobID int64, claimantID int64, lastFailedAt time.Time, runAfter time.Time, reason string) (*Job, error) {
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

	sqlText__ += "UPDATE jobs "
	sqlText__ += "SET claimed_by = NULL, "
	sqlText__ += "attempts = attempts + 1, "
	sqlText__ += "last_failed_at = "
	sqlText__ += vars__.CreatePlaceholder("last_failed_at", lastFailedAt)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "last_failed_reason = "
	sqlText__ += vars__.CreatePlaceholder("reason", reason)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "run_after = "
	sqlText__ += vars__.CreatePlaceholder("run_after", runAfter)
	sqlText__ += " "
	sqlText__ += "WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("job_id", jobID)
	sqlText__ += " "
	sqlText__ += "AND claimed_by = "
	sqlText__ += vars__.CreatePlaceholder("claimant_id", claimantID)
	sqlText__ += " "
	sqlText__ += "RETURNING *; "

	var result__ Job

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__7 := converters.Scanner(&result__.LastFailedAt, func(dst__ *time.Time) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__8 := converters.Scanner(&result__.LastFailedReason, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__10 := converters.Scanner(&result__.ClaimedBy, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__12 := converters.Scanner(&result__.UniqueKey, func(dst__ *string) sql.Scanner {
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

				case "type":
					targets__[i__] = &result__.Type

				case "subject_type":
					targets__[i__] = &result__.SubjectType

				case "subject_id":
					targets__[i__] = &result__.SubjectID

				case "payload":
					targets__[i__] = &result__.Payload

				case "attempts":
					targets__[i__] = &result__.Attempts

				case "last_failed_at":
					targets__[i__] = cvt__7

				case "last_failed_reason":
					targets__[i__] = cvt__8

				case "run_after":
					targets__[i__] = &result__.RunAfter

				case "claimed_by":
					targets__[i__] = cvt__10

				case "created_at":
					targets__[i__] = &result__.CreatedAt

				case "unique_key":
					targets__[i__] = cvt__12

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

func (q *generatedJobQueries) SelectClaimedJobs(ctx context.Context) ([]*Job, error) {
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

	sqlText__ += "SELECT * FROM jobs WHERE claimed_by IS NOT NULL ORDER BY id; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*Job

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

		var result__ Job

		cvt__7 := converters.Scanner(&result__.LastFailedAt, func(dst__ *time.Time) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__8 := converters.Scanner(&result__.LastFailedReason, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__10 := converters.Scanner(&result__.ClaimedBy, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__12 := converters.Scanner(&result__.UniqueKey, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = &result__.ID

			case "partition_id":
				targets__[i__] = &result__.PartitionID

			case "type":
				targets__[i__] = &result__.Type

			case "subject_type":
				targets__[i__] = &result__.SubjectType

			case "subject_id":
				targets__[i__] = &result__.SubjectID

			case "payload":
				targets__[i__] = &result__.Payload

			case "attempts":
				targets__[i__] = &result__.Attempts

			case "last_failed_at":
				targets__[i__] = cvt__7

			case "last_failed_reason":
				targets__[i__] = cvt__8

			case "run_after":
				targets__[i__] = &result__.RunAfter

			case "claimed_by":
				targets__[i__] = cvt__10

			case "created_at":
				targets__[i__] = &result__.CreatedAt

			case "unique_key":
				targets__[i__] = cvt__12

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

func (q *generatedJobQueries) SelectJob(ctx context.Context, jobID int64) (*Job, error) {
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

	sqlText__ += "SELECT * FROM jobs WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("job_id", jobID)
	sqlText__ += " "
	sqlText__ += "; "

	var result__ Job

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__7 := converters.Scanner(&result__.LastFailedAt, func(dst__ *time.Time) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__8 := converters.Scanner(&result__.LastFailedReason, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__10 := converters.Scanner(&result__.ClaimedBy, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__12 := converters.Scanner(&result__.UniqueKey, func(dst__ *string) sql.Scanner {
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

				case "type":
					targets__[i__] = &result__.Type

				case "subject_type":
					targets__[i__] = &result__.SubjectType

				case "subject_id":
					targets__[i__] = &result__.SubjectID

				case "payload":
					targets__[i__] = &result__.Payload

				case "attempts":
					targets__[i__] = &result__.Attempts

				case "last_failed_at":
					targets__[i__] = cvt__7

				case "last_failed_reason":
					targets__[i__] = cvt__8

				case "run_after":
					targets__[i__] = &result__.RunAfter

				case "claimed_by":
					targets__[i__] = cvt__10

				case "created_at":
					targets__[i__] = &result__.CreatedAt

				case "unique_key":
					targets__[i__] = cvt__12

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

func (q *generatedJobQueries) SelectWaitingPartitions(ctx context.Context, after int64, now time.Time, types modelg.InValues, limit int) ([]*Partition, error) {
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

	sqlText__ += "SELECT p.* FROM partitions p "
	sqlText__ += "WHERE p.id > "
	sqlText__ += vars__.CreatePlaceholder("after", after)
	sqlText__ += " "
	sqlText__ += "AND EXISTS ( "
	sqlText__ += "SELECT 1 FROM jobs j "
	sqlText__ += "WHERE j.partition_id = p.id "
	sqlText__ += "AND j.claimed_by IS NULL "
	sqlText__ += "AND j.run_after <= "
	sqlText__ += vars__.CreatePlaceholder("now", now)
	sqlText__ += " "
	if types.HasValues() {
		sqlText__ += "AND j.type IN ( "
		sqlText__ += collectErr__(types.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
		sqlText__ += ") "
	}
	sqlText__ += ") "
	sqlText__ += "ORDER BY p.id "
	sqlText__ += "LIMIT "
	sqlText__ += vars__.CreatePlaceholder("limit", limit)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*Partition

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

		var result__ Partition

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = &result__.ID

			case "key":
				targets__[i__] = &result__.Key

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
