// Generated source. DO NOT EDIT
package models

import (
	"github.com/partite-ai/optional"
	"time"
)

type ConsolidationRunCreateParams struct {
	PartitionID   int64
	ScopeID       optional.Optional[string]
	ScopeTagKey   string
	ScopeTagValue string
	Class         string
	StartedAt     time.Time
	FinishedAt    time.Time
	Error         string
	Facts         int64
	Refused       int64
	Unassigned    int64
	Duplicates    int64
	Restored      int64
	Failed        int64
	Rebuilt       int64
	Archived      int64
	Stale         int64
	Created       int64
	Updated       int64
	Deleted       int64
	Merged        int64
	Split         int64
	Batches       int64
	Calls         int64
	Waves         int64
	OpenBatches   int64
	OpenFacts     int64
	Oversized     int64
	WaveNs        int64
	OpenNs        int64
	ContendNs     int64
	SplitNs       int64
	EmbedNs       int64
	InputTokens   int64
	CachedTokens  int64
	OutputTokens  int64
	Tokens        int64
}

type ConsolidationRunUpdateParams struct {
	PartitionID   optional.Optional[int64]
	ScopeID       optional.Optional[string]
	ScopeTagKey   optional.Optional[string]
	ScopeTagValue optional.Optional[string]
	Class         optional.Optional[string]
	StartedAt     optional.Optional[time.Time]
	FinishedAt    optional.Optional[time.Time]
	Error         optional.Optional[string]
	Facts         optional.Optional[int64]
	Refused       optional.Optional[int64]
	Unassigned    optional.Optional[int64]
	Duplicates    optional.Optional[int64]
	Restored      optional.Optional[int64]
	Failed        optional.Optional[int64]
	Rebuilt       optional.Optional[int64]
	Archived      optional.Optional[int64]
	Stale         optional.Optional[int64]
	Created       optional.Optional[int64]
	Updated       optional.Optional[int64]
	Deleted       optional.Optional[int64]
	Merged        optional.Optional[int64]
	Split         optional.Optional[int64]
	Batches       optional.Optional[int64]
	Calls         optional.Optional[int64]
	Waves         optional.Optional[int64]
	OpenBatches   optional.Optional[int64]
	OpenFacts     optional.Optional[int64]
	Oversized     optional.Optional[int64]
	WaveNs        optional.Optional[int64]
	OpenNs        optional.Optional[int64]
	ContendNs     optional.Optional[int64]
	SplitNs       optional.Optional[int64]
	EmbedNs       optional.Optional[int64]
	InputTokens   optional.Optional[int64]
	CachedTokens  optional.Optional[int64]
	OutputTokens  optional.Optional[int64]
	Tokens        optional.Optional[int64]
}

func init() {
	registerModelTableInfo(
		"consolidation_run",
		"Consolidation Run",
		"",

		"archived", "Archived",

		"batches", "Batches",

		"cached_tokens", "Cached Tokens",

		"calls", "Calls",

		"class", "Class",

		"contend_ns", "Contend Ns",

		"created", "Created",

		"deleted", "Deleted",

		"duplicates", "Duplicates",

		"embed_ns", "Embed Ns",

		"error", "Error",

		"facts", "Facts",

		"failed", "Failed",

		"finished_at", "Finished At",

		"id", "Id",

		"input_tokens", "Input Tokens",

		"merged", "Merged",

		"open_batches", "Open Batches",

		"open_facts", "Open Facts",

		"open_ns", "Open Ns",

		"output_tokens", "Output Tokens",

		"oversized", "Oversized",

		"partition_id", "Partition Id",

		"rebuilt", "Rebuilt",

		"refused", "Refused",

		"restored", "Restored",

		"scope_id", "Scope Id",

		"scope_tag_key", "Scope Tag Key",

		"scope_tag_value", "Scope Tag Value",

		"split", "Split",

		"split_ns", "Split Ns",

		"stale", "Stale",

		"started_at", "Started At",

		"tokens", "Tokens",

		"unassigned", "Unassigned",

		"updated", "Updated",

		"wave_ns", "Wave Ns",

		"waves", "Waves",
	)
}
