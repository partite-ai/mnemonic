// Generated source. DO NOT EDIT
package models

import (
	"github.com/partite-ai/optional"
)

type ConversationChunkCreateParams struct {
	DocumentID int64
	Idx        int64
	Text       string
	Tokens     int64
	SaidAt     int64
	Sequence   int64
}

type ConversationChunkUpdateParams struct {
	DocumentID optional.Optional[int64]
	Idx        optional.Optional[int64]
	Text       optional.Optional[string]
	Tokens     optional.Optional[int64]
	SaidAt     optional.Optional[int64]
	Sequence   optional.Optional[int64]
}

func init() {
	registerModelTableInfo(
		"conversation_chunk",
		"Conversation Chunk",
		"",

		"document_id", "Document Id",

		"id", "Id",

		"idx", "Idx",

		"said_at", "Said At",

		"sequence", "Sequence",

		"text", "Text",

		"tokens", "Tokens",
	)
}
