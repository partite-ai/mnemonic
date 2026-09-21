// Generated source. DO NOT EDIT
package models

import (
	"github.com/partite-ai/optional"
	"time"
)

type FactCreateParams struct {
	PartitionID    int64
	ScopeID        optional.Optional[string]
	ChunkID        optional.Optional[int64]
	Text           string
	Class          string
	Origin         string
	ObservedAt     time.Time
	PeriodStart    optional.Optional[time.Time]
	PeriodEnd      optional.Optional[time.Time]
	ConsolidatedAt optional.Optional[time.Time]
	RefusedReason  optional.Optional[string]
	Tokens         int64
	State          string
	MergedInto     optional.Optional[int64]
	MergedReason   optional.Optional[string]
	ScopeTagKey    string
	ScopeTagValue  string
}

type FactUpdateParams struct {
	PartitionID    optional.Optional[int64]
	ScopeID        optional.Optional[string]
	ChunkID        optional.Optional[int64]
	Text           optional.Optional[string]
	Class          optional.Optional[string]
	Origin         optional.Optional[string]
	ObservedAt     optional.Optional[time.Time]
	PeriodStart    optional.Optional[time.Time]
	PeriodEnd      optional.Optional[time.Time]
	ConsolidatedAt optional.Optional[time.Time]
	RefusedReason  optional.Optional[string]
	Tokens         optional.Optional[int64]
	State          optional.Optional[string]
	MergedInto     optional.Optional[int64]
	MergedReason   optional.Optional[string]
	ScopeTagKey    optional.Optional[string]
	ScopeTagValue  optional.Optional[string]
}

func init() {
	registerModelTableInfo(
		"fact",
		"Fact",
		"",

		"chunk_id", "Chunk Id",

		"class", "Class",

		"consolidated_at", "Consolidated At",

		"id", "Id",

		"merged_into", "Merged Into",

		"merged_reason", "Merged Reason",

		"observed_at", "Observed At",

		"origin", "Origin",

		"partition_id", "Partition Id",

		"period_end", "Period End",

		"period_start", "Period Start",

		"refused_reason", "Refused Reason",

		"scope_id", "Scope Id",

		"scope_tag_key", "Scope Tag Key",

		"scope_tag_value", "Scope Tag Value",

		"state", "State",

		"text", "Text",

		"tokens", "Tokens",
	)
}
