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

type ScheduleQueries struct {
	*generatedScheduleQueries
}

func NewScheduleQueries(db modelg.DB) ScheduleQueries {
	return ScheduleQueries{&generatedScheduleQueries{db}}
}

type generatedScheduleQueries struct {
	db modelg.DB
}

func (q *generatedScheduleQueries) getDb() modelg.DB {
	return q.db
}

var _ scheduleQueries = (*generatedScheduleQueries)(nil)

func (q *generatedScheduleQueries) ClaimSchedule(ctx context.Context, claimantID int64, now time.Time, name string) (*Schedule, error) {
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

	sqlText__ += "UPDATE schedules SET claimed_by = "
	sqlText__ += vars__.CreatePlaceholder("claimant_id", claimantID)
	sqlText__ += " "
	sqlText__ += ", claimed_at = "
	sqlText__ += vars__.CreatePlaceholder("now", now)
	sqlText__ += " "
	sqlText__ += "WHERE name = "
	sqlText__ += vars__.CreatePlaceholder("name", name)
	sqlText__ += " "
	sqlText__ += "AND claimed_by IS NULL AND run_after <= "
	sqlText__ += vars__.CreatePlaceholder("now", now)
	sqlText__ += " "
	sqlText__ += "RETURNING *; "

	var result__ Schedule

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__2 := converters.Scanner(&result__.ClaimedBy, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__3 := converters.Scanner(&result__.ClaimedAt, func(dst__ *time.Time) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__5 := converters.Scanner(&result__.LastRunAt, func(dst__ *time.Time) sql.Scanner {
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

				case "name":
					targets__[i__] = &result__.Name

				case "run_after":
					targets__[i__] = &result__.RunAfter

				case "claimed_by":
					targets__[i__] = cvt__2

				case "claimed_at":
					targets__[i__] = cvt__3

				case "attempts":
					targets__[i__] = &result__.Attempts

				case "last_run_at":
					targets__[i__] = cvt__5

				case "last_error":
					targets__[i__] = &result__.LastError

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

func (q *generatedScheduleQueries) FinishSchedule(ctx context.Context, runAfter time.Time, attempts int64, now time.Time, lastError string, name string, claimantID int64) (*Schedule, error) {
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

	sqlText__ += "UPDATE schedules "
	sqlText__ += "SET claimed_by = NULL, claimed_at = NULL, run_after = "
	sqlText__ += vars__.CreatePlaceholder("run_after", runAfter)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "attempts = "
	sqlText__ += vars__.CreatePlaceholder("attempts", attempts)
	sqlText__ += " "
	sqlText__ += ", last_run_at = "
	sqlText__ += vars__.CreatePlaceholder("now", now)
	sqlText__ += " "
	sqlText__ += ", last_error = "
	sqlText__ += vars__.CreatePlaceholder("last_error", lastError)
	sqlText__ += " "
	sqlText__ += "WHERE name = "
	sqlText__ += vars__.CreatePlaceholder("name", name)
	sqlText__ += " "
	sqlText__ += "AND claimed_by = "
	sqlText__ += vars__.CreatePlaceholder("claimant_id", claimantID)
	sqlText__ += " "
	sqlText__ += "RETURNING *; "

	var result__ Schedule

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__2 := converters.Scanner(&result__.ClaimedBy, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__3 := converters.Scanner(&result__.ClaimedAt, func(dst__ *time.Time) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__5 := converters.Scanner(&result__.LastRunAt, func(dst__ *time.Time) sql.Scanner {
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

				case "name":
					targets__[i__] = &result__.Name

				case "run_after":
					targets__[i__] = &result__.RunAfter

				case "claimed_by":
					targets__[i__] = cvt__2

				case "claimed_at":
					targets__[i__] = cvt__3

				case "attempts":
					targets__[i__] = &result__.Attempts

				case "last_run_at":
					targets__[i__] = cvt__5

				case "last_error":
					targets__[i__] = &result__.LastError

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

func (q *generatedScheduleQueries) InsertSchedule(ctx context.Context, name string, runAfter time.Time) error {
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

	sqlText__ += "INSERT INTO schedules (name, run_after) VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("name", name)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("run_after", runAfter)
	sqlText__ += " "
	sqlText__ += ") "
	sqlText__ += "ON CONFLICT DO NOTHING; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedScheduleQueries) ReleaseSchedule(ctx context.Context, name string, claimantID int64) (*Schedule, error) {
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

	sqlText__ += "UPDATE schedules SET claimed_by = NULL, claimed_at = NULL "
	sqlText__ += "WHERE name = "
	sqlText__ += vars__.CreatePlaceholder("name", name)
	sqlText__ += " "
	sqlText__ += "AND claimed_by = "
	sqlText__ += vars__.CreatePlaceholder("claimant_id", claimantID)
	sqlText__ += " "
	sqlText__ += "RETURNING *; "

	var result__ Schedule

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__2 := converters.Scanner(&result__.ClaimedBy, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__3 := converters.Scanner(&result__.ClaimedAt, func(dst__ *time.Time) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__5 := converters.Scanner(&result__.LastRunAt, func(dst__ *time.Time) sql.Scanner {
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

				case "name":
					targets__[i__] = &result__.Name

				case "run_after":
					targets__[i__] = &result__.RunAfter

				case "claimed_by":
					targets__[i__] = cvt__2

				case "claimed_at":
					targets__[i__] = cvt__3

				case "attempts":
					targets__[i__] = &result__.Attempts

				case "last_run_at":
					targets__[i__] = cvt__5

				case "last_error":
					targets__[i__] = &result__.LastError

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

func (q *generatedScheduleQueries) ReleaseSchedulesNotOf(ctx context.Context, claimantID int64) error {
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

	sqlText__ += "UPDATE schedules SET claimed_by = NULL, claimed_at = NULL "
	sqlText__ += "WHERE claimed_by IS NOT NULL AND claimed_by <> "
	sqlText__ += vars__.CreatePlaceholder("claimant_id", claimantID)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedScheduleQueries) ReleaseSchedulesOf(ctx context.Context, claimantID int64) error {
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

	sqlText__ += "UPDATE schedules SET claimed_by = NULL, claimed_at = NULL "
	sqlText__ += "WHERE claimed_by = "
	sqlText__ += vars__.CreatePlaceholder("claimant_id", claimantID)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedScheduleQueries) SelectSchedules(ctx context.Context) ([]*Schedule, error) {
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

	sqlText__ += "SELECT * FROM schedules ORDER BY name; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*Schedule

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

		var result__ Schedule

		cvt__2 := converters.Scanner(&result__.ClaimedBy, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__3 := converters.Scanner(&result__.ClaimedAt, func(dst__ *time.Time) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__5 := converters.Scanner(&result__.LastRunAt, func(dst__ *time.Time) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "name":
				targets__[i__] = &result__.Name

			case "run_after":
				targets__[i__] = &result__.RunAfter

			case "claimed_by":
				targets__[i__] = cvt__2

			case "claimed_at":
				targets__[i__] = cvt__3

			case "attempts":
				targets__[i__] = &result__.Attempts

			case "last_run_at":
				targets__[i__] = cvt__5

			case "last_error":
				targets__[i__] = &result__.LastError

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
