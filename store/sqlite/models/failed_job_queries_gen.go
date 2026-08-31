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
	"time"
)

// sometimes required, sometimes not, avoid a compile error
var _ = strings.Contains
var _ = fmt.Errorf
var _ = errors.Join
var _ = sql.Drivers

type FailedJobQueries struct {
	*generatedFailedJobQueries
}

func NewFailedJobQueries(db modelg.DB) FailedJobQueries {
	return FailedJobQueries{&generatedFailedJobQueries{db}}
}

type generatedFailedJobQueries struct {
	db modelg.DB
}

func (q *generatedFailedJobQueries) getDb() modelg.DB {
	return q.db
}

var _ failedJobQueries = (*generatedFailedJobQueries)(nil)

func (q *generatedFailedJobQueries) AbandonJob(ctx context.Context, jobID int64, claimantID int64, reason string, failedAt time.Time) (*FailedJob, error) {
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

	sqlText__ += "INSERT INTO failed_jobs ( "
	sqlText__ += "id, partition_id, type, subject_type, subject_id, payload, "
	sqlText__ += "attempts, last_failed_at, last_failed_reason, run_after, claimed_by, created_at, "
	sqlText__ += "unique_key, reason, failed_at "
	sqlText__ += ") "
	sqlText__ += "SELECT id, partition_id, type, subject_type, subject_id, payload, "
	sqlText__ += "attempts, last_failed_at, last_failed_reason, run_after, claimed_by, created_at, "
	sqlText__ += "unique_key, "
	sqlText__ += vars__.CreatePlaceholder("reason", reason)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("failed_at", failedAt)
	sqlText__ += " "
	sqlText__ += "FROM jobs "
	sqlText__ += "WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("job_id", jobID)
	sqlText__ += " "
	sqlText__ += "AND claimed_by = "
	sqlText__ += vars__.CreatePlaceholder("claimant_id", claimantID)
	sqlText__ += " "
	sqlText__ += "RETURNING *; "

	var result__ FailedJob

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

				case "reason":
					targets__[i__] = &result__.Reason

				case "failed_at":
					targets__[i__] = &result__.FailedAt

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

func (q *generatedFailedJobQueries) CountFailedJobs(ctx context.Context, jobType optional.Optional[string], partition optional.Optional[string]) (int64, error) {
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

	sqlText__ += "SELECT count(*) FROM failed_jobs f "
	sqlText__ += "JOIN partitions pt ON pt.id = f.partition_id "
	sqlText__ += "WHERE 1 = 1 "
	if jobType.HasValue() {
		sqlText__ += "AND f.type = "
		sqlText__ += vars__.CreatePlaceholder("job_type", converters.Valuer(jobType, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	if partition.HasValue() {
		sqlText__ += "AND pt.key = "
		sqlText__ += vars__.CreatePlaceholder("partition", converters.Valuer(partition, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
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

func (q *generatedFailedJobQueries) DeleteFailedJobs(ctx context.Context, jobIDs modelg.InValues) error {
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

	sqlText__ += "DELETE FROM failed_jobs "
	if jobIDs.HasValues() {
		sqlText__ += "WHERE "
		sqlText__ += "id IN ( "
		sqlText__ += collectErr__(jobIDs.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
		sqlText__ += ") "
	}

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedFailedJobQueries) ListFailedJobs(ctx context.Context, sort FailedJobSort, order Order, cursor optional.Optional[string], jobType optional.Optional[string], partition optional.Optional[string], limit optional.Optional[int64]) (PagedRowSet[ListedFailedJob, string], error) {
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
	sqlText__ += "f.*, "
	sqlText__ += "pt.key AS partition_key, "
	sqlText__ += collectErr__(sort.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += "AS __cursor, "
	sqlText__ += "lead(f.id) OVER (ORDER BY "
	sqlText__ += collectErr__(sort.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += collectErr__(order.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += ") IS NULL AS __last "
	sqlText__ += "FROM failed_jobs f "
	sqlText__ += "JOIN partitions pt ON pt.id = f.partition_id "
	sqlText__ += "WHERE 1 = 1 "
	if cursor.HasValue() {
		sqlText__ += "AND "
		sqlText__ += collectErr__(sort.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
		sqlText__ += collectErr__(order.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: "compare"})) + " "
		sqlText__ += vars__.CreatePlaceholder("cursor", converters.Valuer(cursor, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	if jobType.HasValue() {
		sqlText__ += "AND f.type = "
		sqlText__ += vars__.CreatePlaceholder("job_type", converters.Valuer(jobType, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	if partition.HasValue() {
		sqlText__ += "AND pt.key = "
		sqlText__ += vars__.CreatePlaceholder("partition", converters.Valuer(partition, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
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

	var allRows__ []*PagedRow[ListedFailedJob, string]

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

		var result__ PagedRow[ListedFailedJob, string]

		cvt__12 := converters.Scanner(&result__.Row.FailedJob.LastFailedAt, func(dst__ *time.Time) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__13 := converters.Scanner(&result__.Row.FailedJob.LastFailedReason, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__15 := converters.Scanner(&result__.Row.FailedJob.ClaimedBy, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__17 := converters.Scanner(&result__.Row.FailedJob.UniqueKey, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = &result__.Row.FailedJob.ID

			case "partition_id":
				targets__[i__] = &result__.Row.FailedJob.PartitionID

			case "type":
				targets__[i__] = &result__.Row.FailedJob.Type

			case "subject_type":
				targets__[i__] = &result__.Row.FailedJob.SubjectType

			case "subject_id":
				targets__[i__] = &result__.Row.FailedJob.SubjectID

			case "payload":
				targets__[i__] = &result__.Row.FailedJob.Payload

			case "attempts":
				targets__[i__] = &result__.Row.FailedJob.Attempts

			case "last_failed_at":
				targets__[i__] = cvt__12

			case "last_failed_reason":
				targets__[i__] = cvt__13

			case "run_after":
				targets__[i__] = &result__.Row.FailedJob.RunAfter

			case "claimed_by":
				targets__[i__] = cvt__15

			case "created_at":
				targets__[i__] = &result__.Row.FailedJob.CreatedAt

			case "unique_key":
				targets__[i__] = cvt__17

			case "reason":
				targets__[i__] = &result__.Row.FailedJob.Reason

			case "failed_at":
				targets__[i__] = &result__.Row.FailedJob.FailedAt

			case "failed_job":
				targets__[i__] = &result__.Row.FailedJob

			case "partition_key":
				targets__[i__] = &result__.Row.PartitionKey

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

func (q *generatedFailedJobQueries) RequeueFailedJobs(ctx context.Context, jobIDs modelg.InValues, runAfter time.Time) error {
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
	sqlText__ += "id, partition_id, type, subject_type, subject_id, payload, "
	sqlText__ += "attempts, last_failed_at, last_failed_reason, run_after, claimed_by, created_at, "
	sqlText__ += "unique_key "
	sqlText__ += ") "
	sqlText__ += "SELECT id, partition_id, type, subject_type, subject_id, payload, "
	sqlText__ += "0, NULL, NULL, "
	sqlText__ += vars__.CreatePlaceholder("run_after", runAfter)
	sqlText__ += " "
	sqlText__ += ", NULL, created_at, "
	sqlText__ += "unique_key "
	sqlText__ += "FROM failed_jobs "
	if jobIDs.HasValues() {
		sqlText__ += "WHERE "
		sqlText__ += "id IN ( "
		sqlText__ += collectErr__(jobIDs.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
		sqlText__ += ") "
	}

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedFailedJobQueries) SelectFailedJob(ctx context.Context, jobID int64) (*FailedJob, error) {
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

	sqlText__ += "SELECT * FROM failed_jobs WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("job_id", jobID)
	sqlText__ += " "
	sqlText__ += "; "

	var result__ FailedJob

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

				case "reason":
					targets__[i__] = &result__.Reason

				case "failed_at":
					targets__[i__] = &result__.FailedAt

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
