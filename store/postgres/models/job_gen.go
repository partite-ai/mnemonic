// Generated source. DO NOT EDIT
package models

import (
	"github.com/partite-ai/optional"
	"time"
)

type JobCreateParams struct {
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
}

type JobUpdateParams struct {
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
}

func init() {
	registerModelTableInfo(
		"job",
		"Job",
		"",

		"attempts", "Attempts",

		"claimed_by", "Claimed By",

		"created_at", "Created At",

		"id", "Id",

		"last_failed_at", "Last Failed At",

		"last_failed_reason", "Last Failed Reason",

		"partition_id", "Partition Id",

		"payload", "Payload",

		"run_after", "Run After",

		"subject_id", "Subject Id",

		"subject_type", "Subject Type",

		"type", "Type",

		"unique_key", "Unique Key",
	)
}
