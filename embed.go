package mnemonic

import (
	"context"
	"errors"
	"fmt"

	"github.com/partite-ai/mnemonic/internal/embed"
	"github.com/partite-ai/mnemonic/provider"
	"github.com/partite-ai/mnemonic/provider/embedding"
	"github.com/partite-ai/mnemonic/store"
)

// formats reports whether the embedders of an engine state what they produce,
// and that the two of them do not produce one format.
//
// The format decides which vectors a comparison reads and which records a
// re-embed writes, so an engine that cannot state it is an engine that cannot
// answer either question.
func (e *Engine) formats() error {
	if e.embedder == nil {
		if e.pending != nil {
			return errors.New("mnemonic: a pending embedder and no embedder")
		}
		return nil
	}
	active := e.embedder.Format()
	if active.Model == "" || active.Dimensions <= 0 {
		return fmt.Errorf("mnemonic: the embedder states a format of %q and %d dimensions,"+
			" want a model and a size", active.Model, active.Dimensions)
	}
	if e.pending == nil {
		return nil
	}
	pending := e.pending.Format()
	if pending.Model == "" || pending.Dimensions <= 0 {
		return fmt.Errorf("mnemonic: the pending embedder states a format of %q and %d"+
			" dimensions, want a model and a size", pending.Model, pending.Dimensions)
	}
	if pending == active {
		return fmt.Errorf("mnemonic: the pending embedder produces %q of %d dimensions,"+
			" which the embedder produces", pending.Model, pending.Dimensions)
	}
	return nil
}

// written returns the formats that this engine writes, active first.
func (e *Engine) written() []embedding.Format {
	var out []embedding.Format
	if e.embedder != nil {
		out = append(out, e.embedder.Format())
	}
	if e.pending != nil {
		out = append(out, e.pending.Format())
	}
	return out
}

// batches returns the batcher of each format this engine writes, in the order
// of [Engine.written].
func (e *Engine) batches() []*embedBatch {
	var out []*embedBatch
	if e.batch != nil {
		out = append(out, e.batch)
	}
	if e.pendingBatch != nil {
		out = append(out, e.pendingBatch)
	}
	return out
}

// embedInto returns the embedding of one text in each format this engine
// writes. The text goes through the batcher of each format, so the embedding
// work that runs at one time shares requests.
func (e *Engine) embedInto(ctx context.Context, text string) ([]store.Embedding, error) {
	out := make([]store.Embedding, 0, 2)
	for _, b := range e.batches() {
		format, vector, err := b.embed(ctx, text)
		if err != nil {
			return nil, err
		}
		out = append(out, store.Embedding{
			Format: store.EmbeddingFormat{
				Model:      format.Model,
				Dimensions: format.Dimensions,
			},
			Vector: vector,
		})
	}
	return out, nil
}

// embed writes the embedding of one record, in each format the engine writes.
//
// The job is written with its chunk, and a chunk takes its vectors from this
// job alone, so the chunk holds none when the job runs. A vector written again
// in a format replaces the one that is there, so work that runs twice writes
// the same record twice and leaves it correct.
func (e *Engine) embed(ctx context.Context, w WorkItem) error {
	job := w.job
	if e.batch == nil {
		return w.failed(ctx, WorkFailure{Unready: true, Err: errors.New("no embedder")})
	}
	text, err := e.recordText(ctx, job.Partition, job.Subject)
	if err != nil {
		return w.failed(ctx, WorkFailure{Err: err})
	}
	if text == "" {
		// The record went while the work waited, so there is nothing to embed
		// and nothing left to do.
		return w.claim.Done(ctx, job, func(context.Context, store.WriteTx) error { return nil })
	}

	got, err := e.embedInto(ctx, text)
	if err != nil {
		return w.failed(ctx, WorkFailure{Err: err})
	}
	if len(got) == 0 {
		return w.claim.Done(ctx, job, func(context.Context, store.WriteTx) error { return nil })
	}
	write := make([]store.RecordEmbedding, len(got))
	for i, e := range got {
		write[i] = store.RecordEmbedding{Ref: job.Subject, Embedding: e}
	}
	return w.claim.Done(ctx, job, func(ctx context.Context, tx store.WriteTx) error {
		return tx.PutEmbeddings(ctx, write)
	})
}

// recordText reads the text of one record. It returns the empty string for a
// record that is no longer there.
func (e *Engine) recordText(ctx context.Context, p store.Partition, ref store.RecordRef) (string, error) {
	var text string
	err := e.store.Read(ctx, p, func(ctx context.Context, tx store.ReadTx) error {
		set, err := tx.Records(ctx, []store.RecordRef{ref})
		if err != nil {
			return err
		}
		text = textOf(set, ref.Type)
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("read the record to embed: %w", err)
	}
	return text, nil
}

// textOf returns the text of the one record a set holds, and the empty string
// for a set that holds none.
func textOf(set store.RecordSet, kind store.RecordType) string {
	switch kind {
	case store.RecordChunk:
		if len(set.Chunks) > 0 {
			return set.Chunks[0].Text
		}
	case store.RecordFact:
		if len(set.Facts) > 0 {
			return set.Facts[0].Text
		}
	case store.RecordObservation:
		if len(set.Observations) > 0 {
			return set.Observations[0].Text
		}
	}
	return ""
}

// A ReembedResult is what one [Engine.Reembed] wrote.
type ReembedResult struct {
	// Embedded is how many records took a vector in the format of the
	// embedder.
	Embedded int

	// Refused is how many records the embedder would not take. Each of them
	// keeps the formats it held, and a later call tries it again.
	Refused int
}

// Reembed writes a vector in the format of an embedder for every record of the
// store that takes an embedding and holds none in this format. It is how an
// application moves to a new embedding model.
//
// It does the work in the call and returns when every such record holds the
// format. It reads the records in batches of the size [WithEmbedBatch] sets,
// embeds a batch, and writes its vectors before it reads the next. The work
// queue plays no part in it, so an application runs it from a process of its
// own, such as a command that it runs one time. It reads every partition the
// store holds.
//
// A chunk is read where the document it came from asks for an embedding, and a
// chunk of a document that asked for none is passed over and stays without one.
// Every fact and every observation takes an embedding, so this writes the format
// for every one of them that lacks it, including one written while the engine
// had no embedder.
//
// A move to a new model takes four steps:
//
//  1. Every process of the application takes the new model as its pending
//     embedder, with [WithPendingEmbedder]. From then on each record that a
//     process writes holds both formats.
//  2. Reembed runs with the new model once every process holds it. It writes
//     the new format for every record that was written before, and for every
//     record that a process without the pending embedder wrote while the
//     processes were being replaced.
//  3. Every process takes the new model as its active embedder.
//  4. [Engine.CleanupEmbeddings] runs from an engine that holds no embedder of
//     the old model, once every process has taken the new one.
//
// A batch that the embedder refuses is split, so that only the text it refuses
// is left without a vector, and the result counts that record. Any other
// failure of the embedder or of the store stops the call, and so does the end
// of ctx. The result then holds what was written before it stopped. A call
// that runs again reads only the records that still lack the format, so it
// takes up where the last one stopped.
//
// A record that takes the format from another process while this runs keeps
// the vector that process wrote. A record whose text is written again while
// this runs takes no vector of the text it held before.
func (e *Engine) Reembed(ctx context.Context, em embedding.Embedder) (ReembedResult, error) {
	var out ReembedResult
	if em == nil {
		return out, errors.New("mnemonic: no embedder to re-embed with")
	}
	f := em.Format()
	if f.Model == "" || f.Dimensions <= 0 {
		return out, fmt.Errorf("mnemonic: the embedder states a format of %q and %d dimensions,"+
			" want a model and a size", f.Model, f.Dimensions)
	}
	em = embed.Checked(em)
	format := store.EmbeddingFormat{Model: f.Model, Dimensions: f.Dimensions}

	for _, kind := range []store.RecordType{store.RecordChunk, store.RecordFact, store.RecordObservation} {
		var after int64
		for {
			var batch []store.RecordText
			err := e.store.ReadSystem(ctx, func(ctx context.Context, tx store.SystemReadTx) error {
				var err error
				batch, err = tx.RecordsWithoutEmbedding(ctx, kind, format, after, e.batchSize)
				return err
			})
			if err != nil {
				return out, translate(err)
			}
			if len(batch) == 0 {
				break
			}
			// A record the embedder refused still lacks the format, so the
			// next read starts above this batch rather than from the start.
			after = batch[len(batch)-1].Ref.ID

			vectors, refused, err := embedRefusing(ctx, em, batch, e.batchSize)
			out.Refused += refused
			if err != nil {
				return out, fmt.Errorf("mnemonic: re-embed: %w", err)
			}
			written, err := e.writeReembedded(ctx, format, batch, vectors)
			out.Embedded += written
			if err != nil {
				return out, err
			}
		}
	}
	return out, nil
}

// embedRefusing returns the vector of each record, in requests of at most size
// texts. A request that the embedder refuses is split, down to the one text it
// refuses, and that record is left with a nil vector and counted. Any other
// failure stops it.
func embedRefusing(ctx context.Context, em embedding.Embedder, batch []store.RecordText, size int) ([][]float32, int, error) {
	texts := make([]string, len(batch))
	for i, r := range batch {
		texts[i] = r.Text
	}
	out := make([][]float32, len(texts))
	refused := 0
	var send func(at, end int) error
	send = func(at, end int) error {
		res, err := em.Embed(ctx, texts[at:end])
		switch {
		case err == nil:
			copy(out[at:end], res.Vectors)
			return nil
		case !provider.Refused(err):
			return err
		case end-at > 1:
			half := at + (end-at)/2
			if err := send(at, half); err != nil {
				return err
			}
			return send(half, end)
		default:
			refused++
			return nil
		}
	}
	for at := 0; at < len(texts); at += max(size, 1) {
		if err := send(at, min(at+max(size, 1), len(texts))); err != nil {
			return nil, refused, err
		}
	}
	return out, refused, nil
}

// writeReembedded writes the vectors of a batch, one partition at a time in one
// transaction, and returns how many it wrote.
//
// Each vector is written with the text it was computed from, and the store
// writes it while the record holds that text and no vector in the format. A
// record that another process gave the format keeps the vector that process
// wrote, and a record whose text was written again, or that went, while the
// batch was embedded is neither written nor counted.
func (e *Engine) writeReembedded(ctx context.Context, format store.EmbeddingFormat, batch []store.RecordText, vectors [][]float32) (int, error) {
	byPartition := make(map[store.Partition][]store.TextEmbedding)
	var order []store.Partition
	for i, r := range batch {
		if vectors[i] == nil {
			continue
		}
		if _, seen := byPartition[r.Partition]; !seen {
			order = append(order, r.Partition)
		}
		byPartition[r.Partition] = append(byPartition[r.Partition], store.TextEmbedding{
			Ref:       r.Ref,
			Text:      r.Text,
			Embedding: store.Embedding{Format: format, Vector: vectors[i]},
		})
	}
	written := 0
	err := e.store.WriteSystem(ctx, func(ctx context.Context, tx store.SystemWriteTx) error {
		written = 0
		for _, p := range order {
			n, err := tx.In(p).AddEmbeddings(ctx, byPartition[p])
			if err != nil {
				return err
			}
			written += n
		}
		return nil
	})
	if err != nil {
		return 0, translate(err)
	}
	return written, nil
}

// CleanupEmbeddings removes every embedding whose format no embedder of this
// engine produces.
//
// It is the last step of a move to a new embedding model: the application
// makes the new embedder the active one, opens an engine that names the old
// one nowhere, and calls this. The vectors of the old format then go, with the
// storage they held.
//
// An engine that holds a pending embedder keeps both formats, so this is safe
// to call at any point of the move. An engine with no embedder returns an
// error rather than remove every vector the store holds.
func (e *Engine) CleanupEmbeddings(ctx context.Context) error {
	held := e.written()
	if len(held) == 0 {
		return errors.New("mnemonic: no embedder, so no format to keep")
	}
	keep := make([]store.EmbeddingFormat, len(held))
	for i, f := range held {
		keep[i] = store.EmbeddingFormat{Model: f.Model, Dimensions: f.Dimensions}
	}
	return translate(e.store.WriteSystem(ctx, func(ctx context.Context, tx store.SystemWriteTx) error {
		return tx.CleanupEmbeddings(ctx, keep)
	}))
}
