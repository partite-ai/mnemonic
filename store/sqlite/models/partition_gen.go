// Generated source. DO NOT EDIT
package models

import (
	"github.com/partite-ai/optional"
)

type PartitionCreateParams struct {
	Key string
}

type PartitionUpdateParams struct {
	Key optional.Optional[string]
}

func init() {
	registerModelTableInfo(
		"partition",
		"Partition",
		"",

		"id", "Id",

		"key", "Key",
	)
}
