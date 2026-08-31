// Generated source. DO NOT EDIT
package models

import (
	"github.com/partite-ai/mnemonic/store"
	"github.com/partite-ai/optional"
	"time"
)

type ScopeCreateParams struct {
	PartitionID               int64  `modelg:"immutable"`
	Key                       string `modelg:"immutable"`
	Name                      string
	Description               string
	ExtractionInstructions    string
	ConsolidationInstructions string
	Labels                    []store.Label `modelg:"converter:json"`
	Enabled                   bool
	IngestWatermark           int64     `modelg:"immutable"`
	BackfillPosition          int64     `modelg:"immutable"`
	CreatedAt                 time.Time `modelg:"immutable"`
	UpdatedAt                 time.Time `modelg:"immutable"`
}

type ScopeUpdateParams struct {
	Name                      optional.Optional[string]
	Description               optional.Optional[string]
	ExtractionInstructions    optional.Optional[string]
	ConsolidationInstructions optional.Optional[string]
	Labels                    optional.Optional[[]store.Label] `modelg:"converter:json"`
	Enabled                   optional.Optional[bool]
}

func init() {
	registerModelTableInfo(
		"scope",
		"Scope",
		"",

		"backfill_position", "Backfill Position",

		"consolidation_instructions", "Consolidation Instructions",

		"created_at", "Created At",

		"description", "Description",

		"enabled", "Enabled",

		"extraction_instructions", "Extraction Instructions",

		"id", "Id",

		"ingest_watermark", "Ingest Watermark",

		"key", "Key",

		"labels", "Labels",

		"name", "Name",

		"partition_id", "Partition Id",

		"updated_at", "Updated At",
	)
}
