// Generated source. DO NOT EDIT
package models

import (
	"github.com/partite-ai/optional"
	"time"
)

type ExtractionCreateParams struct {
	ChunkID   int64 `modelg:"pk"`
	ScopeID   string
	CreatedAt time.Time
	JobID     optional.Optional[int64]
	BatchKey  optional.Optional[string]
}

type ExtractionUpdateParams struct {
	ChunkID   optional.Optional[int64] `modelg:"pk"`
	ScopeID   optional.Optional[string]
	CreatedAt optional.Optional[time.Time]
	JobID     optional.Optional[int64]
	BatchKey  optional.Optional[string]
}

func init() {
	registerModelTableInfo(
		"extraction",
		"Extraction",
		"",

		"batch_key", "Batch Key",

		"chunk_id", "Chunk Id",

		"created_at", "Created At",

		"job_id", "Job Id",

		"scope_id", "Scope Id",
	)
}
