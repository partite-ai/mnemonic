// Generated source. DO NOT EDIT
package models

import (
	"github.com/partite-ai/optional"
)

type MemorySearchCreateParams struct {
	FactID        optional.Optional[int64]
	ObservationID optional.Optional[int64]
	ChunkID       optional.Optional[int64]
	Kind          string
	Partition     int64
	Class         string
	Conversation  string
	Search        string
}

type MemorySearchUpdateParams struct {
	FactID        optional.Optional[int64]
	ObservationID optional.Optional[int64]
	ChunkID       optional.Optional[int64]
	Kind          optional.Optional[string]
	Partition     optional.Optional[int64]
	Class         optional.Optional[string]
	Conversation  optional.Optional[string]
	Search        optional.Optional[string]
}

func init() {
	registerModelTableInfo(
		"memory_search",
		"Memory Search",
		"",

		"chunk_id", "Chunk Id",

		"class", "Class",

		"conversation", "Conversation",

		"fact_id", "Fact Id",

		"id", "Id",

		"kind", "Kind",

		"observation_id", "Observation Id",

		"partition", "Partition",

		"search", "Search",
	)
}
