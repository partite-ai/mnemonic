// Generated source. DO NOT EDIT
package models

import (
	"github.com/partite-ai/mnemonic/store"
	"github.com/partite-ai/optional"
	"time"
)

type ScopeCreateParams struct {
	PartitionID               int64  `modelg:"immutable"`
	Kind                      int64  `modelg:"immutable"`
	Key                       string `modelg:"immutable"`
	Value                     string `modelg:"immutable"`
	MatchPrefix               string
	Name                      string
	Description               string
	ExtractionInstructions    string
	ConsolidationInstructions string
	ExtractionModel           string
	ConsolidationModel        string
	Labels                    []store.Label `modelg:"converter:json"`
	ExtractionEnabled         bool
	ConsolidationEnabled      bool
	IngestWatermark           int64     `modelg:"immutable"`
	BackfillPosition          int64     `modelg:"immutable"`
	CreatedAt                 time.Time `modelg:"immutable"`
	UpdatedAt                 time.Time `modelg:"immutable"`
}

type ScopeUpdateParams struct {
	MatchPrefix               optional.Optional[string]
	Name                      optional.Optional[string]
	Description               optional.Optional[string]
	ExtractionInstructions    optional.Optional[string]
	ConsolidationInstructions optional.Optional[string]
	ExtractionModel           optional.Optional[string]
	ConsolidationModel        optional.Optional[string]
	Labels                    optional.Optional[[]store.Label] `modelg:"converter:json"`
	ExtractionEnabled         optional.Optional[bool]
	ConsolidationEnabled      optional.Optional[bool]
}

func init() {
	registerModelTableInfo(
		"scope",
		"Scope",
		"",

		"backfill_position", "Backfill Position",

		"consolidation_enabled", "Consolidation Enabled",

		"consolidation_instructions", "Consolidation Instructions",

		"consolidation_model", "Consolidation Model",

		"created_at", "Created At",

		"description", "Description",

		"extraction_enabled", "Extraction Enabled",

		"extraction_instructions", "Extraction Instructions",

		"extraction_model", "Extraction Model",

		"id", "Id",

		"ingest_watermark", "Ingest Watermark",

		"key", "Key",

		"kind", "Kind",

		"labels", "Labels",

		"match_prefix", "Match Prefix",

		"name", "Name",

		"partition_id", "Partition Id",

		"updated_at", "Updated At",

		"value", "Value",
	)
}
