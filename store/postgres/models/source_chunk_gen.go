// Generated source. DO NOT EDIT
package models

import (
	"github.com/partite-ai/optional"
	"time"
)

type SourceChunkCreateParams struct {
	ID          int64 `modelg:"pk"`
	DocumentID  int64
	Idx         int64
	Text        string
	Tokens      int64
	Sequence    int64
	SaidAt      time.Time
	SpeakerName optional.Optional[string]
	SpeakerRole optional.Optional[string]
}

type SourceChunkUpdateParams struct {
	ID          optional.Optional[int64] `modelg:"pk"`
	DocumentID  optional.Optional[int64]
	Idx         optional.Optional[int64]
	Text        optional.Optional[string]
	Tokens      optional.Optional[int64]
	Sequence    optional.Optional[int64]
	SaidAt      optional.Optional[time.Time]
	SpeakerName optional.Optional[string]
	SpeakerRole optional.Optional[string]
}

func init() {
	registerModelTableInfo(
		"source_chunk",
		"Source Chunk",
		"",

		"document_id", "Document Id",

		"id", "Id",

		"idx", "Idx",

		"said_at", "Said At",

		"sequence", "Sequence",

		"speaker_name", "Speaker Name",

		"speaker_role", "Speaker Role",

		"text", "Text",

		"tokens", "Tokens",
	)
}
