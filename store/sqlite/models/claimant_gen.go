// Generated source. DO NOT EDIT
package models

import (
	"github.com/partite-ai/optional"
	"time"
)

type ClaimantCreateParams struct {
	OpenedAt time.Time
}

type ClaimantUpdateParams struct {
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
