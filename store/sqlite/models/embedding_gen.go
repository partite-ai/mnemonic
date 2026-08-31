// Generated source. DO NOT EDIT
package models

import (
	"github.com/partite-ai/optional"
)

type EmbeddingCreateParams struct {
	PartitionID int64
	SubjectType string
	Model       string
	Dimensions  int64
	ScopeKey    string
	ScopeValue  string
	Class       string
	SubjectID   int64
	Active      int64
	Facts       int64
	Tags        string
	Embedding   []byte
}

type EmbeddingUpdateParams struct {
	PartitionID optional.Optional[int64]
	SubjectType optional.Optional[string]
	Model       optional.Optional[string]
	Dimensions  optional.Optional[int64]
	ScopeKey    optional.Optional[string]
	ScopeValue  optional.Optional[string]
	Class       optional.Optional[string]
	SubjectID   optional.Optional[int64]
	Active      optional.Optional[int64]
	Facts       optional.Optional[int64]
	Tags        optional.Optional[string]
	Embedding   optional.Optional[[]byte]
}

func init() {
	registerModelTableInfo(
		"embedding",
		"Embedding",
		"",

		"active", "Active",

		"class", "Class",

		"dimensions", "Dimensions",

		"embedding", "Embedding",

		"facts", "Facts",

		"model", "Model",

		"partition_id", "Partition Id",

		"scope_key", "Scope Key",

		"scope_value", "Scope Value",

		"subject_id", "Subject Id",

		"subject_type", "Subject Type",

		"tags", "Tags",
	)
}
