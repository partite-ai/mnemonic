// Generated source. DO NOT EDIT
package models

import (
	"github.com/partite-ai/optional"
	"time"
)

type ExtractionRunCreateParams struct {
	PartitionID  int64
	Kind         string
	StartedAt    time.Time
	FinishedAt   time.Time
	Error        string
	Scopes       int64
	Chunks       int64
	Background   int64
	Facts        int64
	Rows         int64
	Conflicts    int64
	Merged       int64
	Calls        int64
	InputTokens  int64
	CachedTokens int64
	OutputTokens int64
}

type ExtractionRunUpdateParams struct {
	PartitionID  optional.Optional[int64]
	Kind         optional.Optional[string]
	StartedAt    optional.Optional[time.Time]
	FinishedAt   optional.Optional[time.Time]
	Error        optional.Optional[string]
	Scopes       optional.Optional[int64]
	Chunks       optional.Optional[int64]
	Background   optional.Optional[int64]
	Facts        optional.Optional[int64]
	Rows         optional.Optional[int64]
	Conflicts    optional.Optional[int64]
	Merged       optional.Optional[int64]
	Calls        optional.Optional[int64]
	InputTokens  optional.Optional[int64]
	CachedTokens optional.Optional[int64]
	OutputTokens optional.Optional[int64]
}

func init() {
	registerModelTableInfo(
		"extraction_run",
		"Extraction Run",
		"",

		"background", "Background",

		"cached_tokens", "Cached Tokens",

		"calls", "Calls",

		"chunks", "Chunks",

		"conflicts", "Conflicts",

		"error", "Error",

		"facts", "Facts",

		"finished_at", "Finished At",

		"id", "Id",

		"input_tokens", "Input Tokens",

		"kind", "Kind",

		"merged", "Merged",

		"output_tokens", "Output Tokens",

		"partition_id", "Partition Id",

		"rows", "Rows",

		"scopes", "Scopes",

		"started_at", "Started At",
	)
}
