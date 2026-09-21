// Generated source. DO NOT EDIT
package models

import (
	"github.com/partite-ai/optional"
	"time"
)

type FailedJobCreateParams struct {
	ID               int64 `modelg:"pk"`
	PartitionID      int64
	Type             string
	SubjectType      string
	SubjectID        string
	Payload          []byte
	Attempts         int64
	LastFailedAt     optional.Optional[time.Time]
	LastFailedReason optional.Optional[string]
	RunAfter         time.Time
	ClaimedBy        optional.Optional[int64]
	CreatedAt        time.Time
	UniqueKey        optional.Optional[string]
	Reason           string
	FailedAt         time.Time
}

type FailedJobUpdateParams struct {
	ID               optional.Optional[int64] `modelg:"pk"`
	PartitionID      optional.Optional[int64]
	Type             optional.Optional[string]
	SubjectType      optional.Optional[string]
	SubjectID        optional.Optional[string]
	Payload          optional.Optional[[]byte]
	Attempts         optional.Optional[int64]
	LastFailedAt     optional.Optional[time.Time]
	LastFailedReason optional.Optional[string]
	RunAfter         optional.Optional[time.Time]
	ClaimedBy        optional.Optional[int64]
	CreatedAt        optional.Optional[time.Time]
	UniqueKey        optional.Optional[string]
	Reason           optional.Optional[string]
	FailedAt         optional.Optional[time.Time]
}

func init() {
	registerModelTableInfo(
		"failed_job",
		"Failed Job",
		"",

		"attempts", "Attempts",

		"claimed_by", "Claimed By",

		"created_at", "Created At",

		"failed_at", "Failed At",

		"id", "Id",

		"last_failed_at", "Last Failed At",

		"last_failed_reason", "Last Failed Reason",

		"partition_id", "Partition Id",

		"payload", "Payload",

		"reason", "Reason",

		"run_after", "Run After",

		"subject_id", "Subject Id",

		"subject_type", "Subject Type",

		"type", "Type",

		"unique_key", "Unique Key",
	)
}
