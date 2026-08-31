// Generated source. DO NOT EDIT
package models

import (
	"github.com/partite-ai/optional"
	"time"
)

type ScheduleCreateParams struct {
	Name      string `modelg:"pk"`
	RunAfter  time.Time
	ClaimedBy optional.Optional[int64]
	ClaimedAt optional.Optional[time.Time]
	Attempts  int64
	LastRunAt optional.Optional[time.Time]
	LastError string
}

type ScheduleUpdateParams struct {
	Name      optional.Optional[string] `modelg:"pk"`
	RunAfter  optional.Optional[time.Time]
	ClaimedBy optional.Optional[int64]
	ClaimedAt optional.Optional[time.Time]
	Attempts  optional.Optional[int64]
	LastRunAt optional.Optional[time.Time]
	LastError optional.Optional[string]
}

func init() {
	registerModelTableInfo(
		"schedule",
		"Schedule",
		"",

		"attempts", "Attempts",

		"claimed_at", "Claimed At",

		"claimed_by", "Claimed By",

		"last_error", "Last Error",

		"last_run_at", "Last Run At",

		"name", "Name",

		"run_after", "Run After",
	)
}
