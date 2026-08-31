// Generated source. DO NOT EDIT
package models

import (
	"github.com/partite-ai/optional"
)

type MemorySearchCreateParams struct {
	FactID        optional.Optional[int64]
	ObservationID optional.Optional[int64]
	Kind          string
	Partition     int64
	Class         string
	Body          string
}

type MemorySearchUpdateParams struct {
	FactID        optional.Optional[int64]
	ObservationID optional.Optional[int64]
	Kind          optional.Optional[string]
	Partition     optional.Optional[int64]
	Class         optional.Optional[string]
	Body          optional.Optional[string]
}

func init() {
	registerModelTableInfo(
		"memory_search",
		"Memory Search",
		"",

		"body", "Body",

		"class", "Class",

		"fact_id", "Fact Id",

		"id", "Id",

		"kind", "Kind",

		"observation_id", "Observation Id",

		"partition", "Partition",
	)
}
