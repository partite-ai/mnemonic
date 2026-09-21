// Generated source. DO NOT EDIT
package models

import (
	"github.com/partite-ai/optional"
	"time"
)

type DocumentCreateParams struct {
	PartitionID  int64
	ExternalID   optional.Optional[string]
	Format       int64
	Indexing     int64
	MediaType    string
	SaidAt       time.Time
	IngestedAt   time.Time
	Conversation string
	Sequence     int64
	SpeakerName  optional.Optional[string]
	SpeakerRole  optional.Optional[string]
}

type DocumentUpdateParams struct {
	PartitionID  optional.Optional[int64]
	ExternalID   optional.Optional[string]
	Format       optional.Optional[int64]
	Indexing     optional.Optional[int64]
	MediaType    optional.Optional[string]
	SaidAt       optional.Optional[time.Time]
	IngestedAt   optional.Optional[time.Time]
	Conversation optional.Optional[string]
	Sequence     optional.Optional[int64]
	SpeakerName  optional.Optional[string]
	SpeakerRole  optional.Optional[string]
}

func init() {
	registerModelTableInfo(
		"document",
		"Document",
		"",

		"conversation", "Conversation",

		"external_id", "External Id",

		"extracted", "Extracted",

		"format", "Format",

		"id", "Id",

		"indexing", "Indexing",

		"ingested_at", "Ingested At",

		"media_type", "Media Type",

		"partition_id", "Partition Id",

		"said_at", "Said At",

		"sequence", "Sequence",

		"speaker_name", "Speaker Name",

		"speaker_role", "Speaker Role",
	)
}
