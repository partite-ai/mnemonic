package extract

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/partite-ai/mnemonic/internal/embed"
	"github.com/partite-ai/mnemonic/internal/extract/modelmessages"
	"github.com/partite-ai/mnemonic/internal/scope"
	"github.com/partite-ai/mnemonic/internal/tokens"
	"github.com/partite-ai/mnemonic/provider/embedding"
	"github.com/partite-ai/mnemonic/store"
)

// Batch reads one batch of chunks and returns the write that stores the facts
// they hold, one set for each pass of every scope the batch covers.
//
// A batch is a run of chunks of one conversation, and the call reads the
// chunks before it as background. Every claim of the run is therefore put to a
// model one time, and only a claim that runs across the head of the batch can
// produce a second version of itself. `ingest.md` gives the rule.
//
// The write stores the facts and takes the batch out of the pending set, so the
// two commit together. It returns [ErrNoModel] when the engine has no model,
// and the refusal of a model that will not read the batch as it came back.
func (e *Engine) Batch(ctx context.Context, p store.Partition, batch Batch) (Written, error) {
	if e.cfg.Models == nil {
		return Written{}, ErrNoModel
	}
	if len(batch.Chunks) == 0 || len(batch.Scopes) == 0 {
		return Written{Write: writeNothing}, nil
	}

	// What this unit of work did, which a caller reads whether it wrote facts
	// or stopped.
	run := &store.ExtractionRun{Kind: store.RunBatch, Started: time.Now()}
	out := Written{Run: run}

	source, err := e.batchToExtract(ctx, p, batch)
	if err != nil {
		return out, err
	}
	if len(source.chunks) == 0 || len(source.passes) == 0 {
		// The chunks went, or every scope of the batch was removed or turned
		// off, while the work waited. Either way there is nothing to read. The
		// rows of a scope that was removed went with it, and the rows of a
		// scope that is not enabled stay in the pending set.
		out.Write = e.writeBatch(source, nil, nil, nil, run)
		return out, nil
	}
	run.Scopes = len(batch.Scopes)
	run.Chunks = len(source.chunks)

	// Every scope of a batch asks for one model, because the scopes that share
	// a call share the model id as well as the instructions and the vocabulary.
	m, err := e.modelFor(ctx, p, source.scope.ExtractionModel)
	if err != nil {
		return out, err
	}
	e = e.withModel(m)

	before, err := e.cfg.Window.read(ctx, e, p, source.chunks[0].ID)
	if err != nil {
		return out, err
	}
	run.Background = len(before)

	found, err := e.sendBatchExtractRequest(ctx, source, before, run)
	if err != nil {
		return out, err
	}
	run.Facts = len(found)

	// The embedding is computed before the transaction opens, because it
	// leaves the process and a transaction holds a store connection.
	// Extraction already waits on a model, so one more call adds no delay that
	// matters, and a fact is then searchable by meaning the moment it is
	// written. A batch whose facts cannot be embedded writes none of them, and
	// the work runs again.
	vectors, err := e.embedFacts(ctx, p, found)
	if err != nil {
		return out, err
	}

	out.Write = e.writeBatch(source, before, found, vectors, run)
	return out, nil
}

// writeNothing is the write of work that stores nothing.
func writeNothing(context.Context, store.WriteTx) error { return nil }

// sendBatchExtractRequest sends the request of one batch to the model and
// returns the facts it found.
//
// The batch is not taken apart when the model refuses it: a call reads the
// window of chunks before the batch as background, and a refusal of that
// background stands however the batch is divided.
func (e *Engine) sendBatchExtractRequest(ctx context.Context, source batchSource, before []store.SourceChunk, run *store.ExtractionRun) ([]modelmessages.Fact, error) {
	background, read := batchChunks(before, source.chunks)
	found, used, err := e.askFacts(ctx, modelmessages.Request{
		Instructions: extractionInstructions,
		Guidance:     source.scope.ExtractionInstructions,
		Labels:       toLabels(source.scope.Labels),
		Background:   background,
		Source:       read,
		Agent:        e.cfg.Agent,
	})
	run.Calls++
	run.Input += used.Input
	run.Cached += used.Cached
	run.Output += used.Output
	if err != nil {
		return nil, err
	}
	return dropUndeclaredLabels(found, source.scope.Labels), nil
}

// writeBatch returns the write that stores what a batch produced and takes the
// batch out of the pending set, in one commit.
func (e *Engine) writeBatch(source batchSource, before []store.SourceChunk, found []modelmessages.Fact, vectors [][]store.Embedding, run *store.ExtractionRun) func(context.Context, store.WriteTx) error {
	return func(ctx context.Context, tx store.WriteTx) error {
		if len(found) > 0 {
			if err := e.writeFacts(ctx, tx, source, before, found, vectors, run); err != nil {
				return err
			}
		}
		return tx.RemovePending(ctx, source.pendingChunks, source.pendingScopes)
	}
}

// pastYears and futureYears bound how far the period of a fact may fall from
// the time of its document.
//
// A model that writes the year 0219 from a typo would otherwise put a fact
// eighteen centuries from what it was said about. The bounds are wide, because
// a document can hold a birth year or a plan years out, and they are narrow
// enough to catch a date that no content produced.
const (
	pastYears   = 200
	futureYears = 100
)

// nearDocumentTime reports whether a date falls near enough to the time of its
// document to have come from the content.
func nearDocumentTime(t, document time.Time) bool {
	if document.IsZero() {
		return true
	}
	return t.After(document.AddDate(-pastYears, 0, 0)) &&
		t.Before(document.AddDate(futureYears, 0, 0))
}

// periodOfFact returns the period of a fact.
//
// One end near the time of the document keeps the period whole. A claim that
// starts this month and runs on can hold a far end, and a claim that started
// long ago can run to now, so a far end beside a near one is what the content
// said rather than a mistake.
//
// A period with no end near the document came from no content, so the fact
// keeps its text and holds no period at all.
func periodOfFact(f modelmessages.Fact, document time.Time) store.TimeRange {
	out := store.TimeRange{Start: f.Start, End: f.End}
	near := (!out.Start.IsZero() && nearDocumentTime(out.Start, document)) ||
		(!out.End.IsZero() && nearDocumentTime(out.End, document))
	if !near {
		return store.TimeRange{}
	}
	return out
}

// A batchSource is what one extraction call reads: the chunks of the batch in
// the order they were said, the scope whose instructions the call takes, the
// passes of each chunk, and the rows of the pending set that the batch covers.
type batchSource struct {
	chunks []store.SourceChunk
	scope  store.Scope
	set    *scope.Set

	// passes holds the passes of each chunk, which decide the rows a fact of
	// that chunk produces. A chunk of the batch that no pass covers is read
	// for its text and writes nothing.
	passes map[store.ChunkID][]store.ScopePass

	// pendingChunks and pendingScopes name the rows of the set that this batch
	// covers: the row of each of the chunks for each of the scopes. They go
	// with the facts, in one commit.
	pendingChunks []store.ChunkID
	pendingScopes []store.ScopeID
}

// batchToExtract reads the chunks of a batch and the scopes of its partition.
//
// A chunk that is no longer there is left out, and a scope that was removed
// while the work waited covers nothing. A scope that is not enabled covers
// nothing either, and the batch leaves its rows in the pending set: they return
// to the set when the job goes, and they wait there until the scope is enabled
// again. The passes of a chunk come from its tags, so two chunks of one batch
// with different tags write their facts under different values of one scope.
func (e *Engine) batchToExtract(ctx context.Context, p store.Partition, batch Batch) (batchSource, error) {
	var out batchSource
	err := e.cfg.Store.Read(ctx, p, func(ctx context.Context, tx store.ReadTx) error {
		var err error
		if out.chunks, err = tx.SourceChunks(ctx, batch.Chunks); err != nil {
			return err
		}
		held, err := tx.Scopes(ctx)
		if err != nil {
			return err
		}
		out.set = scope.New(held)
		return nil
	})
	if err != nil {
		return batchSource{}, fmt.Errorf("read the chunks to extract: %w", err)
	}
	if len(out.chunks) == 0 {
		return out, nil
	}

	// Every scope of a batch shares its instructions with the rest, so the
	// call takes the instructions of the first one that is still there.
	covers := make(map[store.ScopeID]bool, len(batch.Scopes))
	for _, id := range batch.Scopes {
		sc, ok := out.set.Scope(id)
		if !ok || !sc.ExtractionEnabled {
			continue
		}
		covers[id] = true
		if out.scope.ID == 0 {
			out.scope = sc
		}
	}
	if len(covers) == 0 {
		return out, nil
	}

	out.passes = make(map[store.ChunkID][]store.ScopePass, len(out.chunks))
	for _, c := range out.chunks {
		var passes []store.ScopePass
		for _, pass := range out.set.ExtractionPasses(c.Tags) {
			if covers[pass.Scope] {
				passes = append(passes, pass)
			}
		}
		out.passes[c.ID] = passes
	}
	out.pendingChunks = batch.Chunks
	for _, s := range batch.Scopes {
		if covers[s] {
			out.pendingScopes = append(out.pendingScopes, s)
		}
	}
	return out, nil
}

// batchChunks returns the chunks of a call as the model reads them: the chunks
// before the batch, oldest first, and then the chunks of the batch.
//
// Each chunk holds an id, when it was said, and who produced it when the
// document names anybody. The id is what a fact names to say where it came
// from: a fact that names a chunk of the batch is written against that chunk,
// and a fact that names a chunk before it may be a second version of a claim
// that the call over that chunk wrote.
func batchChunks(before, batch []store.SourceChunk) (background, source []modelmessages.Chunk) {
	// The store returns the chunks before the batch newest first, and the
	// model reads the nearest one last.
	held := slices.Clone(before)
	slices.Reverse(held)

	background = make([]modelmessages.Chunk, len(held))
	for i, c := range held {
		background[i] = chunkForRequest(chunkKey(i), c)
	}
	source = make([]modelmessages.Chunk, len(batch))
	for i, c := range batch {
		source[i] = chunkForRequest(chunkKey(len(held)+i), c)
	}
	return background, source
}

// chunkForRequest returns one chunk as an extraction call reads it.
func chunkForRequest(id string, c store.SourceChunk) modelmessages.Chunk {
	return modelmessages.Chunk{
		ID:       id,
		Text:     c.Text,
		Speaker:  toSpeaker(c.Speaker),
		Observed: c.Time,
	}
}

// writeFacts resolves the names that extraction returned and writes each fact
// against the chunk it came from, one row for each pass of that chunk.
//
// A fact names the chunks it drew on. It is written against the last chunk of
// the batch that it names, which is where the claim is complete, and a fact
// that names none of them is written against the first chunk of the batch. A
// fact that names a chunk before the batch may be a second version of a claim
// that the call over that chunk wrote, and the conflict it records is what
// decides between the two.
func (e *Engine) writeFacts(ctx context.Context, tx store.WriteTx, source batchSource, before []store.SourceChunk, found []modelmessages.Fact, vectors [][]store.Embedding, run *store.ExtractionRun) error {
	at := source.chunks[0].Time
	entities, err := ResolveEntities(ctx, tx, entityRefsOf(found), at)
	if err != nil {
		return err
	}

	byChunk := make(map[store.ChunkID]store.SourceChunk, len(source.chunks))
	for _, c := range source.chunks {
		byChunk[c.ID] = c
	}
	byLabel, inBatch := chunksByLabel(before, source.chunks)

	// The facts of one pass are written together, so the rows of one scope
	// come back in one call and a conflict names the row of its own scope.
	type written struct {
		fact  modelmessages.Fact
		input store.FactInput
	}
	byScope := make(map[store.ScopeID][]written)

	for i, f := range found {
		from := chunkOfFact(f, byLabel, inBatch, source.chunks)
		c := byChunk[from]
		in := store.FactInput{
			Chunk:      from,
			Text:       f.Text,
			Class:      toClass(f.Class),
			Origin:     store.OriginInferred,
			ObservedAt: c.Time,
			Period:     periodOfFact(f, c.Time),
			Entities:   entities[i],
		}
		in.Tokens = tokens.Estimate(in.Text)
		if i < len(vectors) {
			in.Embeddings = vectors[i]
		}
		for _, p := range source.passes[from] {
			held := in
			held.Tags = source.set.Tags(c.Tags, p)
			byScope[p.Scope] = append(byScope[p.Scope], written{fact: f, input: held})
		}
	}

	var conflicts []store.ExtractionConflict
	for id, rows := range byScope {
		inputs := make([]store.FactInput, len(rows))
		for i, r := range rows {
			inputs[i] = r.input
		}
		ids, err := tx.PutFacts(ctx, id, inputs)
		if err != nil {
			return err
		}
		run.Rows += len(ids)
		for i, r := range rows {
			if i >= len(ids) {
				break
			}
			for _, c := range backgroundChunksOfFact(r.fact, byLabel, inBatch) {
				conflicts = append(conflicts,
					store.ExtractionConflict{Fact: ids[i], Chunk: c})
			}
		}
	}
	if len(conflicts) > 0 {
		run.Conflicts += len(conflicts)
		if err := tx.WriteConflicts(ctx, conflicts); err != nil {
			return err
		}
	}
	return nil
}

// chunksByLabel returns the chunk that each label of the call names, and the
// place of each chunk of the batch in it.
//
// The labels count from the oldest chunk before the batch, so the batch takes
// the labels after them.
func chunksByLabel(before, batch []store.SourceChunk) (byLabel map[string]store.ChunkID, inBatch map[store.ChunkID]int) {
	byLabel = make(map[string]store.ChunkID, len(before)+len(batch))
	for i := range before {
		// The store returns them newest first, and the labels count from the
		// oldest.
		byLabel[chunkKey(i)] = before[len(before)-1-i].ID
	}
	inBatch = make(map[store.ChunkID]int, len(batch))
	for i, c := range batch {
		byLabel[chunkKey(len(before)+i)] = c.ID
		inBatch[c.ID] = i
	}
	return byLabel, inBatch
}

// chunkOfFact returns the chunk a fact is written against: the last chunk of
// the batch that it names, and the first chunk of the batch when it names none.
func chunkOfFact(f modelmessages.Fact, byLabel map[string]store.ChunkID, inBatch map[store.ChunkID]int, batch []store.SourceChunk) store.ChunkID {
	at := -1
	for _, s := range f.Sources {
		id, ok := byLabel[s]
		if !ok {
			continue
		}
		if place, ok := inBatch[id]; ok && place > at {
			at = place
		}
	}
	if at < 0 {
		return batch[0].ID
	}
	return batch[at].ID
}

// backgroundChunksOfFact returns the chunks before the batch that a fact names,
// each one time. The call over the batch that ended in one of those chunks read
// it as its own source and wrote what it found there, so there may now be two
// versions of one claim.
func backgroundChunksOfFact(f modelmessages.Fact, byLabel map[string]store.ChunkID, inBatch map[store.ChunkID]int) []store.ChunkID {
	var out []store.ChunkID
	seen := make(map[store.ChunkID]bool)
	for _, s := range f.Sources {
		id, ok := byLabel[s]
		if !ok || seen[id] {
			continue
		}
		if _, inside := inBatch[id]; inside {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

// embedFacts returns the embedding of each fact, in the order given, one for
// each format the partition writes. It returns nothing when the partition has
// no embedder.
//
// The texts of every fact go to each embedder together. A call finds its facts
// all at one time, so there is nothing to wait for before the request goes.
//
// A fact is written with an embedding in every format the partition writes, or it
// is not written. Consolidation searches by meaning with the vector a pending
// fact holds, and a move to a new format reads every record in the old one, so
// a fact without its vectors would be one that neither of them can read. It
// returns the error of a request that failed, and the work that asked fails
// with it.
func (e *Engine) embedFacts(ctx context.Context, p store.Partition, facts []modelmessages.Fact) ([][]store.Embedding, error) {
	if len(facts) == 0 {
		return nil, nil
	}
	embedders, err := e.embedders(ctx, p)
	if err != nil || len(embedders) == 0 {
		return nil, err
	}
	texts := make([]string, len(facts))
	for i, f := range facts {
		texts[i] = f.Text
	}
	out := make([][]store.Embedding, len(facts))
	for _, em := range embedders {
		got, err := embed.Texts(ctx, em, texts, e.cfg.EmbedBatch)
		if err != nil {
			return nil, fmt.Errorf("embed the facts of a batch: %w", err)
		}
		for i, held := range got {
			out[i] = append(out[i], held)
		}
	}
	return out, nil
}

// embedders returns the embedders that write the vectors of a fact of one
// partition, the active one first.
func (e *Engine) embedders(ctx context.Context, p store.Partition) ([]embedding.Embedder, error) {
	if e.cfg.Embedders == nil {
		return nil, nil
	}
	set, err := e.cfg.Embedders(ctx, p)
	if err != nil {
		return nil, err
	}
	return set.All(), nil
}

// dropUndeclaredLabels returns the facts with every label the scope did not
// declare taken out.
//
// A provider that holds a model to a schema returns no other label, and a
// provider that cannot returns whatever the model wrote. A label becomes an
// entity of the fact, so one invented label would leave an entity that stays as
// long as the fact does.
func dropUndeclaredLabels(found []modelmessages.Fact, labels []store.Label) []modelmessages.Fact {
	allowed := make(map[string]map[string]bool, len(labels))
	for _, l := range labels {
		values := make(map[string]bool, len(l.Values))
		for _, v := range l.Values {
			values[v.Value] = true
		}
		allowed[l.Key] = values
	}
	for i, f := range found {
		if len(f.Labels) == 0 {
			continue
		}
		kept := make([]modelmessages.Assignment, 0, len(f.Labels))
		for _, a := range f.Labels {
			if allowed[a.Key][a.Value] {
				kept = append(kept, a)
			}
		}
		found[i].Labels = kept
	}
	return found
}

// toClass turns the class a model gave into the one a store holds. A class
// that is neither is world, which is what a claim about anything but an agent
// is.
func toClass(c modelmessages.Class) store.Class {
	if c == modelmessages.ClassExperience {
		return store.ClassExperience
	}
	return store.ClassWorld
}

// toSpeaker turns the speaker of a document into the one an extractor reads.
func toSpeaker(s *store.Speaker) modelmessages.Speaker {
	if s == nil {
		return modelmessages.Speaker{}
	}
	role := modelmessages.RoleExternal
	if s.Role == store.SpeakerAgent {
		role = modelmessages.RoleAgent
	}
	return modelmessages.Speaker{Name: s.Name, Role: role}
}

// toLabels turns the vocabulary of a scope into the one an extractor reads.
func toLabels(labels []store.Label) []modelmessages.Label {
	if len(labels) == 0 {
		return nil
	}
	out := make([]modelmessages.Label, len(labels))
	for i, l := range labels {
		values := make([]modelmessages.LabelValue, len(l.Values))
		for j, v := range l.Values {
			values[j] = modelmessages.LabelValue{Value: v.Value, Description: v.Description}
		}
		out[i] = modelmessages.Label{
			Key:         l.Key,
			Description: l.Description,
			Values:      values,
			Multiple:    l.Multiple,
		}
	}
	return out
}
