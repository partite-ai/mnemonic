package consolidate

import (
	"context"
	"fmt"

	"github.com/partite-ai/mnemonic/internal/embed"
	"github.com/partite-ai/mnemonic/provider/embedding"
	"github.com/partite-ai/mnemonic/store"
)

// embedObservationActions computes the embedding of every text of the actions that has
// none. It returns the error of an embedder that failed, and the wave writes
// nothing.
func (e *Engine) embedObservationActions(ctx context.Context, p store.Partition, actions observationActionSet) error {
	writes := make([]*answerObservation, 0, len(actions))
	at := make([]int, 0, len(actions))
	for i := range actions {
		if actions[i].kind == observationActionKindDeleteObservation || len(actions[i].embedding.Vector) > 0 {
			continue
		}
		writes = append(writes, &answerObservation{text: actions[i].text})
		at = append(at, i)
	}
	if len(writes) == 0 {
		return nil
	}
	if err := e.embedTexts(ctx, p, writes); err != nil {
		return err
	}
	for i, w := range writes {
		actions[at[i]].embedding, actions[at[i]].extraEmbeddings = w.vector, w.extra
	}
	return nil
}

// embedTexts computes the embedding of each new and rewritten observation,
// before any transaction opens.
//
// An observation is written with a vector in every format the partition writes,
// or it is not written. The later waves of a pass find it by meaning, and the
// check against a near duplicate reads its vector, so an observation without
// one would be opened again beside itself. A text the embedder would not take
// fails the work that wrote it, and that work runs again.
func (e *Engine) embedTexts(ctx context.Context, p store.Partition, writes []*answerObservation) error {
	if len(writes) == 0 {
		return nil
	}
	set, err := e.embedderSet(ctx, p)
	if err != nil {
		return err
	}
	// The active embedder writes the vector that a comparison reads, and a
	// pending one writes a vector beside it in the format an application is
	// building out.
	if set.Active != nil {
		if err := e.embedWith(ctx, set.Active, writes, true); err != nil {
			return err
		}
	}
	if set.Pending != nil {
		if err := e.embedWith(ctx, set.Pending, writes, false); err != nil {
			return err
		}
	}
	return nil
}

// An embeddingError is an embedder that failed for the text of observations.
// The work that asked for the vectors writes nothing, and the pass fails with
// it rather than going on without them.
type embeddingError struct{ err error }

func (e embeddingError) Error() string { return e.err.Error() }

func (e embeddingError) Unwrap() error { return e.err }

// embedWith writes the vector of each text from one embedder. It writes the
// vector that a comparison reads when active is set, and one beside it when it
// is not.
//
// The texts are all in hand, so they go to the embedder together, in as few
// requests as the size of a request allows. The batcher of the engine is for
// the work that asks for one text at a time and has to be gathered; asking it
// for these one by one would put one text in every request.
func (e *Engine) embedWith(ctx context.Context, em embedding.Embedder, writes []*answerObservation, active bool) error {
	texts := make([]string, len(writes))
	for i, w := range writes {
		texts[i] = w.text
	}
	got, err := embed.Texts(ctx, em, texts, e.batchSize)
	if err != nil {
		return embeddingError{fmt.Errorf("embed the text of observations: %w", err)}
	}
	for i, held := range got {
		if active {
			writes[i].vector = held
			continue
		}
		writes[i].extra = append(writes[i].extra, held)
	}
	return nil
}
