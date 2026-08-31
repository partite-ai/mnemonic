// Generated source. DO NOT EDIT
package models

import (
	"github.com/partite-ai/optional"
)

type ChunkCreateParams struct {
	DocumentID   int64
	Idx          int64
	Text         string
	Indexed      int64
	Partition    string
	Conversation string
	Tokens       int64
}

type ChunkUpdateParams struct {
	DocumentID   optional.Optional[int64]
	Idx          optional.Optional[int64]
	Text         optional.Optional[string]
	Indexed      optional.Optional[int64]
	Partition    optional.Optional[string]
	Conversation optional.Optional[string]
	Tokens       optional.Optional[int64]
}

func init() {
	registerModelTableInfo(
		"chunk",
		"Chunk",
		"",

		"conversation", "Conversation",

		"document_id", "Document Id",

		"id", "Id",

		"idx", "Idx",

		"indexed", "Indexed",

		"partition", "Partition",

		"text", "Text",

		"tokens", "Tokens",
	)
}
