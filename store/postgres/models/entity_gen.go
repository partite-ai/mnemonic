// Generated source. DO NOT EDIT
package models

import (
	"github.com/partite-ai/optional"
	"time"
)

type EntityCreateParams struct {
	PartitionID    int64
	Name           string
	NormalizedName string
	Mentions       int64
	FirstSeen      time.Time
	LastSeen       time.Time
}

type EntityUpdateParams struct {
	PartitionID    optional.Optional[int64]
	Name           optional.Optional[string]
	NormalizedName optional.Optional[string]
	Mentions       optional.Optional[int64]
	FirstSeen      optional.Optional[time.Time]
	LastSeen       optional.Optional[time.Time]
}

func init() {
	registerModelTableInfo(
		"entity",
		"Entity",
		"",

		"first_seen", "First Seen",

		"id", "Id",

		"last_seen", "Last Seen",

		"mentions", "Mentions",

		"name", "Name",

		"normalized_name", "Normalized Name",

		"partition_id", "Partition Id",
	)
}
