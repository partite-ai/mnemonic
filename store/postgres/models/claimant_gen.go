// Generated source. DO NOT EDIT
package models

import (
	"github.com/partite-ai/optional"
	"time"
)

type ClaimantCreateParams struct {
	ID       int64 `modelg:"pk"`
	OpenedAt time.Time
}

type ClaimantUpdateParams struct {
	ID       optional.Optional[int64] `modelg:"pk"`
	OpenedAt optional.Optional[time.Time]
}

func init() {
	registerModelTableInfo(
		"claimant",
		"Claimant",
		"",

		"id", "Id",

		"opened_at", "Opened At",
	)
}
