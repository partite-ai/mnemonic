// Generated source. DO NOT EDIT
package models

import (
	"github.com/partite-ai/optional"
	"time"
)

type ObservationCreateParams struct {
	PartitionID   int64
	ScopeID       optional.Optional[string]
	Text          string
	Class         string
	ScopeTagKey   string
	ScopeTagValue string
	PeriodStart   optional.Optional[time.Time]
	PeriodEnd     optional.Optional[time.Time]
	Tokens        int64
	Removals      int64
	UpdatedAt     time.Time
	Topic         string
}

type ObservationUpdateParams struct {
	PartitionID   optional.Optional[int64]
	ScopeID       optional.Optional[string]
	Text          optional.Optional[string]
	Class         optional.Optional[string]
	ScopeTagKey   optional.Optional[string]
	ScopeTagValue optional.Optional[string]
	PeriodStart   optional.Optional[time.Time]
	PeriodEnd     optional.Optional[time.Time]
	Tokens        optional.Optional[int64]
	Removals      optional.Optional[int64]
	UpdatedAt     optional.Optional[time.Time]
	Topic         optional.Optional[string]
}

func init() {
	registerModelTableInfo(
		"observation",
		"Observation",
		"",

		"class", "Class",

		"id", "Id",

		"partition_id", "Partition Id",

		"period_end", "Period End",

		"period_start", "Period Start",

		"removals", "Removals",

		"scope_id", "Scope Id",

		"scope_tag_key", "Scope Tag Key",

		"scope_tag_value", "Scope Tag Value",

		"text", "Text",

		"tokens", "Tokens",

		"topic", "Topic",

		"updated_at", "Updated At",
	)
}
