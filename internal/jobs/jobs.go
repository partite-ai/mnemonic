// Package jobs holds the shapes of the payloads of jobs.
//
// A store keeps a payload and reads none of it. Mnemonic writes the payload of
// a consolidation job. A store writes the payloads of the extraction and merge
// jobs it packs, in the shape that [store.ExtractionPlanner] states, and the
// types here read that shape.
package jobs

import (
	"encoding/json"
	"fmt"

	"github.com/partite-ai/mnemonic/store"
)

// An Extract payload holds the batch that one extraction call reads: the
// chunks, oldest first, and the scopes that are waiting for every one of them.
//
// The scopes of one payload share their extraction instructions, so one call
// to the model serves all of them and mnemonic writes its facts for each. The
// value of each pass comes from the tags of the chunk a fact came from, so the
// payload carries the scopes and no value.
//
// The subject of the job is the first chunk of the batch, so removing that
// chunk removes the job and the rest of the batch returns to the pending set.
type Extract struct {
	Chunks []store.ChunkID `json:"chunks"`
	Scopes []store.ScopeID `json:"scopes"`
}

// DecodeExtract reads the payload of an extraction job.
func DecodeExtract(payload []byte) (Extract, error) {
	var e Extract
	if err := json.Unmarshal(payload, &e); err != nil {
		return Extract{}, fmt.Errorf("read extraction payload: %w", err)
	}
	return e, nil
}

// A MergeFacts payload holds the conflicts that one merge call decides: the
// facts that a batch wrote from the chunks it read as background, and the
// chunk each one drew on.
//
// A merge call compares the facts of one scope with each other and never with
// the facts of another scope, so the payload holds the scope of them all.
type MergeFacts struct {
	Scope     store.ScopeID `json:"scope"`
	Conflicts []Conflict    `json:"conflicts"`
}

// A Conflict is one fact that may be a second version of a claim that a call
// over another chunk wrote.
type Conflict struct {
	Fact  store.FactID  `json:"fact"`
	Chunk store.ChunkID `json:"chunk"`
}

// DecodeMergeFacts reads the payload of a merge job.
func DecodeMergeFacts(payload []byte) (MergeFacts, error) {
	var m MergeFacts
	if err := json.Unmarshal(payload, &m); err != nil {
		return MergeFacts{}, fmt.Errorf("read merge payload: %w", err)
	}
	return m, nil
}

// A Consolidate payload holds the group of the scope that one pass reads: the
// scope tag and the class that its facts and observations hold. The subject of
// the job is the scope, so removing the scope removes the job.
type Consolidate struct {
	Tag   store.Tag   `json:"tag"`
	Class store.Class `json:"class"`
}

// ConsolidateKey returns the unique key of a consolidation job. The queue
// holds one pass for each group of a scope, so the key names the group.
func ConsolidateKey(c Consolidate) string {
	return string(c.Class) + "\x00" + c.Tag.Key + "\x00" + c.Tag.Value
}

// EncodeConsolidate returns the payload of a consolidation job.
func EncodeConsolidate(c Consolidate) ([]byte, error) {
	b, err := json.Marshal(c)
	if err != nil {
		return nil, fmt.Errorf("encode consolidation payload: %w", err)
	}
	return b, nil
}

// DecodeConsolidate reads the payload of a consolidation job.
func DecodeConsolidate(payload []byte) (Consolidate, error) {
	var c Consolidate
	if err := json.Unmarshal(payload, &c); err != nil {
		return Consolidate{}, fmt.Errorf("read consolidation payload: %w", err)
	}
	return c, nil
}
