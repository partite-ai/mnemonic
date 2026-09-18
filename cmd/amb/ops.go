package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/partite-ai/mnemonic"
	"github.com/partite-ai/mnemonic/store"
	"github.com/partite-ai/mnemonic/trace"
)

// An ingestArg names the documents to ingest and the partition to put them in.
type ingestArg struct {
	// Unit is the partition. The benchmark isolates one conversation, one user
	// or one episode from the next, and a partition is the boundary that
	// mnemonic holds nothing across.
	Unit string `json:"unit"`

	Documents []documentArg `json:"documents"`

	// Drain says whether to wait for the embedding and the extraction that the
	// ingest queues. It defaults to true, because a recall that runs before
	// that work reads a store that holds no facts and no vectors.
	Drain *bool `json:"drain"`

	// Wait is how long to wait for that work, in milliseconds. It defaults to
	// the -drain flag.
	Wait int64 `json:"wait_ms"`
}

// A documentArg is one document of the benchmark.
type documentArg struct {
	ID      string `json:"id"`
	Content string `json:"content"`

	// Time is when the content was said, in RFC 3339. An empty Time takes the
	// time of the ingest, which makes every document equally recent.
	Time string `json:"timestamp"`

	// Context says where the document came from. The benchmark supplies it for
	// datasets that hold conversation sessions, and it goes at the head of the
	// content so that extraction reads it.
	Context string `json:"context"`

	// Format is how to read the content: text, json or jsonlines. It defaults
	// to text.
	//
	// Several datasets hold each session as a JSON array of turns. Read as
	// text, such a document is cut wherever the characters run out, and the
	// chunks hold broken JSON. Read as json, it is cut between whole turns.
	Format string `json:"format"`

	// Tags are the labels of the dataset. Each becomes a tag under the key
	// "label", so a recall can match them.
	Tags []string `json:"tags"`

	// Sequence orders this document within its unit. A document that leaves it
	// zero takes the next number of the unit.
	Sequence int64 `json:"sequence"`

	// Conversation is the continuous exchange this document belongs to. It
	// defaults to the unit.
	//
	// A window walks back through the documents of one conversation, so what
	// this names is what a chunk is read beside. A dataset that holds a unit as
	// sessions weeks apart states the session here: the last document of one
	// session and the first of the next share no context, and reading them
	// together gives a claim of one session the date of the other.
	Conversation string `json:"conversation"`

	// Speaker is who produced the document, for a dataset that says.
	Speaker *speakerArg `json:"speaker"`
}

// A speakerArg is who produced a document.
type speakerArg struct {
	Name string `json:"name"`

	// Role is agent or external. Anything else is external.
	Role string `json:"role"`
}

// An ingestResult says what the ingest wrote and what the work that followed
// it produced.
type ingestResult struct {
	Documents int   `json:"documents"`
	Chunks    int64 `json:"chunks"`
	IngestMS  int64 `json:"ingest_ms"`
	DrainMS   int64 `json:"drain_ms"`

	// Facts, Observations and Embeddings are what the store holds after the
	// work, and Parked is the work that no provider of this process can run.
	Facts        int64 `json:"facts"`
	Observations int64 `json:"observations"`
	Embeddings   int64 `json:"embeddings"`
	Parked       int64 `json:"parked"`
	Failed       int64 `json:"failed"`

	// ConsolidateMS is how long the consolidation of this ingest took, and the
	// counts beside it are what that pass wrote. They are zero for a run with
	// no consolidation model.
	ConsolidateMS int64 `json:"consolidate_ms"`
	Created       int   `json:"created"`
	Updated       int   `json:"updated"`
	Deleted       int   `json:"deleted"`
	Merged        int   `json:"merged"`
	Consolidated  int   `json:"consolidated"`

	// Waves is how many waves the pass ran. OpenBatches is how many batches
	// belong to the pass that opens observations and OpenFacts how many facts
	// they read, so Batches less OpenBatches is what ran inside a wave.
	//
	// WaveMS is how long the waves took and OpenMS how long the batches that
	// open observations took. The batches of a wave run together and the ones
	// that open observations run one after another, so OpenMS is the serial
	// part of the pass.
	Waves       int   `json:"consolidate_waves"`
	OpenBatches int   `json:"consolidate_open_batches"`
	OpenFacts   int   `json:"consolidate_open_facts"`
	WaveMS      int64 `json:"consolidate_wave_ms"`
	OpenMS      int64 `json:"consolidate_open_ms"`

	// ContendMS is how long the calls that decide a contended set took,
	// SplitMS how long the calls that ask whether an observation can be split
	// took, and EmbedMS how long the embeddings took. Split is how many
	// observations a split took apart.
	ContendMS int64 `json:"consolidate_contend_ms"`
	SplitMS   int64 `json:"consolidate_split_ms"`
	EmbedMS   int64 `json:"consolidate_embed_ms"`
	Split     int   `json:"consolidate_split"`

	// InputTokens is what the prompts of the pass came to and CachedTokens how
	// many of those the service read from a cache. OutputTokens is what the
	// answers came to.
	InputTokens  int `json:"consolidate_input_tokens"`
	CachedTokens int `json:"consolidate_cached_tokens"`
	OutputTokens int `json:"consolidate_output_tokens"`

	Refused int `json:"refused"`
	Calls   int `json:"calls"`

	// Batches is how many batches that pass assembled, and Tokens what their
	// variable part came to. Oversized counts the batches that went over the
	// budget because one fact brought more than it allows, and Unassigned the
	// facts that no observation took, which stay pending for the next pass.
	Batches    int `json:"batches"`
	Tokens     int `json:"consolidate_tokens"`
	Oversized  int `json:"oversized"`
	Unassigned int `json:"unassigned"`

	// ConsolidateError says why the consolidation of this ingest stopped, when
	// it stopped. The facts it did not read stay pending, and the ingest still
	// answers: a run that reports this holds fewer observations than its facts
	// support.
	ConsolidateError string `json:"consolidate_error,omitempty"`

	// Timeout reports a drain that reached its deadline with work still in the
	// queue. The records that work would have written are missing, so a run
	// that reports this is not a fair measurement.
	Timeout bool `json:"timeout"`
}

// ingest writes documents into one partition and waits for the work they
// queue.
func (s *server) ingest(ctx context.Context, arg ingestArg) (*ingestResult, error) {
	e, err := s.ready()
	if err != nil {
		return nil, err
	}
	p := partitionOf(arg.Unit)
	if err := prepare(ctx, e, p); err != nil {
		return nil, err
	}

	started := time.Now()
	for _, d := range arg.Documents {
		doc, content, err := s.document(arg.Unit, d)
		if err != nil {
			return nil, fmt.Errorf("document %q: %w", d.ID, err)
		}
		if _, err := e.Ingest(ctx, p, doc, strings.NewReader(content)); err != nil {
			return nil, fmt.Errorf("ingest %q: %w", d.ID, err)
		}
	}
	out := &ingestResult{
		Documents: len(arg.Documents),
		IngestMS:  time.Since(started).Milliseconds(),
	}
	s.logf("ingested %d documents into %s in %dms", out.Documents, arg.Unit, out.IngestMS)

	if arg.Drain == nil || *arg.Drain {
		wait := s.o.drain
		if arg.Wait > 0 {
			wait = time.Duration(arg.Wait) * time.Millisecond
		}
		at := time.Now()
		parked, timeout, err := s.planAndDrain(ctx, e, arg.Unit, wait)
		if err != nil {
			return nil, err
		}
		out.DrainMS = time.Since(at).Milliseconds()
		out.Parked, out.Timeout = parked, timeout
		s.logf("drained the queue of %s in %dms, %d parked", arg.Unit, out.DrainMS, parked)
	}
	// Consolidation runs one time for the whole ingest, after the work that
	// wrote the facts. A pass for each document would read the facts of that
	// document alone and never see two of them together.
	if s.o.consolidate {
		if err := s.consolidate(ctx, e, p, arg.Unit, out); err != nil {
			return nil, err
		}
	} else {
		s.logf("%s holds facts alone: no consolidation", arg.Unit)
	}

	out.Chunks = s.number(`SELECT count(*) FROM chunks`)
	out.Facts = s.number(`SELECT count(*) FROM facts`)
	out.Observations = s.number(`SELECT count(*) FROM observations`)
	out.Embeddings = s.number(`SELECT count(*) FROM embeddings`)
	out.Failed = s.number(`SELECT count(*) FROM failed_jobs`)
	return out, nil
}

// consolidate folds the facts that this ingest produced into the observations
// of their scope, and waits for that to finish.
//
// It runs after the drain, because the facts it reads are what the extraction
// work wrote. A recall that follows the ingest therefore reads observations
// that cover every document of the ingest.
//
// A pass that stops is recorded and does not fail the ingest. The facts it did
// not read stay pending, and the next ingest of the same unit reads them.
func (s *server) consolidate(ctx context.Context, e *mnemonic.Engine, p mnemonic.Partition, unit string, out *ingestResult) error {
	at := time.Now()
	got, err := e.Consolidate(ctx, p)
	out.ConsolidateMS = time.Since(at).Milliseconds()
	out.Created, out.Updated, out.Deleted, out.Merged = got.Created, got.Updated, got.Deleted, got.Merged
	out.Consolidated, out.Refused, out.Calls = got.Facts, got.Refused, got.Calls
	out.Batches, out.Tokens = got.Batches, got.Tokens
	out.Waves, out.OpenBatches, out.OpenFacts = got.Waves, got.OpenBatches, got.OpenFacts
	out.WaveMS, out.OpenMS = got.WaveTime.Milliseconds(), got.OpenTime.Milliseconds()
	out.ContendMS, out.SplitMS = got.ContendTime.Milliseconds(), got.SplitTime.Milliseconds()
	out.EmbedMS, out.Split = got.EmbedTime.Milliseconds(), got.Split
	out.InputTokens, out.CachedTokens, out.OutputTokens = got.Input, got.Cached, got.Output
	out.Oversized, out.Unassigned = got.Oversized, got.Unassigned

	if err != nil {
		if errors.Is(err, mnemonic.ErrNoConsolidator) {
			// A run with no consolidation model holds facts and no
			// observations, which is a run of its own and not a failure.
			out.ConsolidateMS = 0
			return nil
		}
		if ctx.Err() != nil {
			return err
		}
		out.ConsolidateError = err.Error()
		s.logf("consolidation of %s stopped: %v", unit, err)
		return nil
	}
	s.logf("consolidated %d facts of %s in %dms: %d created, %d updated, %d merged, "+
		"%d calls over %d batches, %d tokens, %d oversized, %d unassigned, "+
		"%d waves (%dms) and %d opening batches over %d facts (%dms), "+
		"contend %dms, split %dms over %d, embed %dms, "+
		"tokens in %d (cached %d) out %d",
		got.Facts, unit, out.ConsolidateMS, got.Created, got.Updated, got.Merged,
		got.Calls, got.Batches, got.Tokens, got.Oversized, got.Unassigned,
		got.Waves, out.WaveMS, got.OpenBatches, got.OpenFacts, out.OpenMS,
		out.ContendMS, out.SplitMS, got.Split, out.EmbedMS,
		got.Input, got.Cached, got.Output)
	return nil
}

// document turns a document of the benchmark into a document of mnemonic, and
// returns the content to ingest with it.
func (s *server) document(unit string, d documentArg) (mnemonic.DocumentInput, string, error) {
	format, err := documentFormat(d.Format)
	if err != nil {
		return mnemonic.DocumentInput{}, "", err
	}
	// Every document of a unit is one conversation unless the benchmark states
	// a narrower one, so a recall can read the turns of that unit in order and
	// lift the recent ones.
	conversation := d.Conversation
	if conversation == "" {
		conversation = unit
	}
	doc := mnemonic.DocumentInput{
		ExternalID:   d.ID,
		Format:       format,
		Conversation: mnemonic.ConversationID(conversation),
		Sequence:     d.Sequence,
	}
	if d.Time != "" {
		at, err := parseTime(d.Time)
		if err != nil {
			return doc, "", err
		}
		doc.Time = at
	}
	if doc.Sequence == 0 {
		doc.Sequence = s.next(unit)
	}
	for _, t := range d.Tags {
		doc.Tags = append(doc.Tags, mnemonic.Tag{Key: "label", Value: t})
	}
	if d.Speaker != nil {
		role := mnemonic.SpeakerExternal
		if d.Speaker.Role == string(mnemonic.SpeakerAgent) {
			role = mnemonic.SpeakerAgent
		}
		doc.Speaker = &mnemonic.Speaker{Name: d.Speaker.Name, Role: role}
	}
	content, err := withContext(format, d.Content, d.Context)
	if err != nil {
		return doc, "", err
	}
	return doc, content, nil
}

// documentFormat reads the format of a document.
func documentFormat(name string) (mnemonic.Format, error) {
	switch name {
	case "", "text":
		return mnemonic.FormatText, nil
	case "json":
		return mnemonic.FormatJSON, nil
	case "jsonlines":
		return mnemonic.FormatJSONLines, nil
	default:
		return 0, fmt.Errorf("no format %q, want text, json or jsonlines", name)
	}
}

// withContext puts the context of a document at the head of its content, in a
// way that keeps the content readable in its format.
//
// Text takes the context as a line of its own. A JSON array takes it as its
// first element, and JSON lines as a line of its own, so that neither stops
// holding the format the document declares. Any other JSON value has nowhere to
// put the context, and loses it.
func withContext(format mnemonic.Format, content, context string) (string, error) {
	if context == "" {
		return content, nil
	}
	switch format {
	case mnemonic.FormatText:
		return context + "\n\n" + content, nil

	case mnemonic.FormatJSONLines:
		line, err := json.Marshal(context)
		if err != nil {
			return "", err
		}
		return string(line) + "\n" + content, nil

	case mnemonic.FormatJSON:
		var elements []json.RawMessage
		if err := json.Unmarshal([]byte(content), &elements); err != nil {
			// Not an array, so there is no element to put the context in
			// front of. The content is ingested as it stands.
			return content, nil
		}
		first, err := json.Marshal(context)
		if err != nil {
			return "", err
		}
		with, err := json.Marshal(append([]json.RawMessage{first}, elements...))
		if err != nil {
			return "", err
		}
		return string(with), nil
	}
	return content, nil
}

// A recallArg states what to read back.
type recallArg struct {
	Unit  string `json:"unit"`
	Query string `json:"query"`

	// K is the largest number of records to return, and Budget is the number
	// of tokens they may cost. Each defaults to its flag.
	//
	// The budget is what mnemonic packs against: it returns as many of the
	// best records as the budget holds. K then takes the first of those, so a
	// caller that counts memories and a caller that counts tokens both get
	// what they asked for.
	K      int `json:"k"`
	Budget int `json:"budget"`

	// At is what the question is about, in RFC 3339: a recall that names it
	// searches for the records near that time as well. It is not the time the
	// question was put. A recall that leaves it out runs no search by time.
	At string `json:"at"`

	// Types are the kinds of record to search, and Class narrows a fact recall
	// to world claims or to experience claims. Each defaults to its flag.
	Types []string `json:"types"`
	Class string   `json:"class"`

	// Explain asks for the account of what the recall did, as a tree of spans.
	Explain bool `json:"explain"`

	// Timelines asks for the events under each observation, which are written
	// into the text of the memory under the claim. It defaults to true, and a
	// caller that states false gets the text of each observation alone.
	Timelines *bool `json:"timelines"`
}

// A memoryOut is one record that a recall returned.
type memoryOut struct {
	// ID names the record, as its kind and its number: "fact:12".
	ID   string `json:"id"`
	Type string `json:"type"`
	Text string `json:"text"`

	// SourceIDs are the external identities of the documents this record came
	// from, which is what the benchmark scores a retrieval against.
	SourceIDs []string `json:"source_ids,omitempty"`

	// Sequence is where those documents sit in their conversation, ascending.
	// A record of one document holds one number, and an observation holds one
	// for each document its facts came from.
	//
	// It is the order the content was said in, which no date of a record gives:
	// the turns of one session share a day, and two claims that disagree are
	// settled by which came later.
	Sequence []int64 `json:"sequence,omitempty"`

	Score  float64 `json:"score"`
	Tokens int     `json:"tokens"`
	At     string  `json:"at,omitempty"`
	Class  string  `json:"class,omitempty"`
	Origin string  `json:"origin,omitempty"`

	// Found says where each search put this record, counting from one. A zero
	// means that search ran and did not return it.
	Found foundOut `json:"found"`
}

// A foundOut is where each search put one record.
type foundOut struct {
	Text    int `json:"text"`
	Meaning int `json:"meaning"`
}

// A recallResult is what a recall returned and what it cost.
type recallResult struct {
	Memories []memoryOut `json:"memories"`

	// Weighed is how many records the recall weighed, Spent is what the ones it
	// returned cost, and Depth is how far into each search it reached.
	Weighed int `json:"weighed"`
	Spent   int `json:"spent"`
	Budget  int `json:"budget"`
	Depth   int `json:"depth"`

	TookMS int64 `json:"took_ms"`

	// Explain is what the recall did, as a tree, for a request that asked.
	Explain string `json:"explain,omitempty"`

	// EmbedError reports a recall that could not embed its query, and so
	// searched the words alone.
	EmbedError string `json:"embed_error,omitempty"`
}

// recall returns the records that answer a query.
func (s *server) recall(ctx context.Context, arg recallArg) (*recallResult, error) {
	e, err := s.ready()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(arg.Query) == "" {
		return &recallResult{Memories: []memoryOut{}}, nil
	}
	p := partitionOf(arg.Unit)

	q := mnemonic.RecallQuery{Query: arg.Query, Budget: arg.Budget, Timelines: s.o.timelines}
	if arg.Timelines != nil {
		q.Timelines = *arg.Timelines
	}
	if q.Budget <= 0 {
		q.Budget = s.o.budget
	}
	switch mnemonic.Class(arg.Class) {
	case "", mnemonic.ClassWorld, mnemonic.ClassExperience:
		q.Class = mnemonic.Class(arg.Class)
	default:
		return nil, fmt.Errorf("no class %q, want world or experience", arg.Class)
	}
	names := strings.Join(arg.Types, ",")
	if names == "" {
		names = s.o.types
	}
	if q.Types, err = recordTypes(names); err != nil {
		return nil, err
	}
	var plan *trace.Trace
	if arg.Explain || s.o.explain {
		ctx, plan = trace.Named(ctx, "recall")
	}
	started := time.Now()
	got, err := e.Recall(ctx, p, q)
	if err != nil {
		return nil, err
	}
	took := time.Since(started)

	k := arg.K
	if k <= 0 {
		k = s.o.k
	}
	kept := got.Records
	if len(kept) > k {
		kept = kept[:k]
	}
	from, err := s.sources(ctx, p, kept)
	if err != nil {
		return nil, err
	}

	out := &recallResult{
		Memories: make([]memoryOut, 0, len(kept)),
		Weighed:  got.Weighed,
		Spent:    got.Spent,
		Budget:   got.Budget,
		Depth:    got.Depth,
		TookMS:   took.Milliseconds(),
	}
	if got.EmbedError != nil {
		out.EmbedError = got.EmbedError.Error()
	}
	if plan != nil {
		out.Explain = plan.String()
	}
	for _, r := range kept {
		m := r.Record
		one := memoryOut{
			ID:        fmt.Sprintf("%s:%d", m.Ref.Type, m.Ref.ID),
			Type:      string(m.Ref.Type),
			Text:      withEvents(m.Text, m.Timeline),
			SourceIDs: from[m.Ref].ids,
			Sequence:  from[m.Ref].sequence,
			Score:     r.Score,
			Tokens:    r.Tokens,
			Class:     string(m.Class),
			Origin:    string(m.Origin),
			Found: foundOut{
				Text:    r.Ranks.Text,
				Meaning: r.Ranks.Meaning,
			},
		}
		if !m.At.IsZero() {
			one.At = m.At.Format(time.RFC3339)
		}
		out.Memories = append(out.Memories, one)
	}
	return out, nil
}

// withEvents writes the events under an observation after its text, oldest
// first, one to a line and each with the day the content that states it was
// said.
//
// The text of an observation is timeless, so the dates are here and nowhere
// else. The answer model reads one text for each memory, so the events go in
// that text: the claim first, because it is what the observation is for, and
// the events after it as the record of when each part of it was said.
func withEvents(text string, timeline []mnemonic.TimelineEntry) string {
	if len(timeline) == 0 {
		return text
	}
	var b strings.Builder
	b.WriteString(text)
	b.WriteString("\n\nEvents:")
	for _, e := range timeline {
		b.WriteString("\n- ")
		b.WriteString(e.Text)
		if !e.At.IsZero() {
			b.WriteString(" | Mentioned At ")
			b.WriteString(e.At.Format("Monday, 2 January, 2006"))
		}
	}
	return b.String()
}

// A source is where one record came from: the documents of the dataset, and
// where each of those sits in its conversation.
type source struct {
	ids      []string
	sequence []int64
}

// sources returns where each record came from.
//
// A chunk names its document. A fact names the chunk it was extracted from, so
// its document is read through that chunk. An observation names the facts under
// it, so its documents are read through them, and it carries as many as it has
// facts. A fact that an application wrote names no chunk and has no source.
func (s *server) sources(ctx context.Context, p mnemonic.Partition, records []mnemonic.Scored[mnemonic.Memory]) (map[mnemonic.RecordRef]source, error) {
	var facts []store.FactID
	var chunks []store.ChunkID
	documents := map[store.DocumentID]bool{}
	for _, r := range records {
		if r.Record.Document != 0 {
			documents[store.DocumentID(r.Record.Document)] = true
		}
		if r.Record.Chunk != 0 {
			chunks = append(chunks, store.ChunkID(r.Record.Chunk))
		}
		for _, f := range r.Record.Facts {
			facts = append(facts, store.FactID(f))
		}
	}
	if len(chunks) == 0 && len(documents) == 0 && len(facts) == 0 {
		return nil, nil
	}

	// The chunk of each fact under an observation, which is read before the
	// chunks are, because those chunks join the ones the records named.
	factChunk := map[store.FactID]store.ChunkID{}
	chunkDocument := map[store.ChunkID]store.DocumentID{}
	chunkSequence := map[store.ChunkID]int64{}
	external := map[store.DocumentID]string{}
	err := s.store.Read(ctx, store.Partition(p), func(ctx context.Context, tx store.ReadTx) error {
		if len(facts) > 0 {
			held, err := tx.Facts(ctx, facts)
			if err != nil {
				return err
			}
			for _, f := range held {
				if f.Chunk != 0 {
					factChunk[f.ID] = f.Chunk
					chunks = append(chunks, f.Chunk)
				}
			}
		}
		if len(chunks) > 0 {
			held, err := tx.SourceChunks(ctx, chunks)
			if err != nil {
				return err
			}
			for _, c := range held {
				chunkDocument[c.ID] = c.Document
				chunkSequence[c.ID] = c.Sequence
				documents[c.Document] = true
			}
		}
		for id := range documents {
			d, err := tx.Document(ctx, id)
			if err != nil {
				return err
			}
			external[id] = d.ExternalID
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read the documents of the records: %w", err)
	}

	out := make(map[mnemonic.RecordRef]source, len(records))
	for _, r := range records {
		m := r.Record
		if len(m.Facts) > 0 {
			out[m.Ref] = named(m.Facts, factChunk, chunkDocument, chunkSequence, external)
			continue
		}
		chunk := store.ChunkID(m.Chunk)
		id := store.DocumentID(m.Document)
		if chunk != 0 {
			id = chunkDocument[chunk]
		}
		if name := external[id]; name != "" {
			held := source{ids: []string{name}}
			if at, ok := chunkSequence[chunk]; ok {
				held.sequence = []int64{at}
			}
			out[m.Ref] = held
		}
	}
	return out, nil
}

// named returns where the facts of an observation came from: the document of
// each of them, each one time and in the order the facts are under it, and
// where those documents sit in their conversation, ascending.
func named(facts []mnemonic.FactID, factChunk map[store.FactID]store.ChunkID, chunkDocument map[store.ChunkID]store.DocumentID, chunkSequence map[store.ChunkID]int64, external map[store.DocumentID]string) source {
	var out source
	seen := map[string]bool{}
	held := map[int64]bool{}
	for _, f := range facts {
		chunk := factChunk[store.FactID(f)]
		if at, ok := chunkSequence[chunk]; ok && !held[at] {
			held[at] = true
			out.sequence = append(out.sequence, at)
		}
		name := external[chunkDocument[chunk]]
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out.ids = append(out.ids, name)
	}
	slices.Sort(out.sequence)
	return out
}

// A statsResult says what the store holds and what is left in its queue.
type statsResult struct {
	Documents    int64 `json:"documents"`
	Chunks       int64 `json:"chunks"`
	Facts        int64 `json:"facts"`
	Pending      int64 `json:"pending"`
	Observations int64 `json:"observations"`
	Entities     int64 `json:"entities"`
	Embeddings   int64 `json:"embeddings"`

	Queued map[string]int64 `json:"queued"`
	Failed int64            `json:"failed"`
}

// stats says what the store holds.
func (s *server) stats(context.Context) (*statsResult, error) {
	if _, err := s.ready(); err != nil {
		return nil, err
	}
	out := &statsResult{
		Documents: s.number(`SELECT count(*) FROM documents`),
		Chunks:    s.number(`SELECT count(*) FROM chunks`),
		Facts:     s.number(`SELECT count(*) FROM facts`),
		Pending: s.number(`SELECT count(*) FROM facts` +
			` WHERE consolidated_at IS NULL AND refused_reason IS NULL`),
		Observations: s.number(`SELECT count(*) FROM observations`),
		Entities:     s.number(`SELECT count(*) FROM entities`),
		Embeddings:   s.number(`SELECT count(*) FROM embeddings`),
		Failed:       s.number(`SELECT count(*) FROM failed_jobs`),
		Queued:       map[string]int64{},
	}
	for _, t := range []store.JobType{
		store.JobEmbed, store.JobExtract, store.JobMergeFacts,
	} {
		out.Queued[string(t)] = s.number(`SELECT count(*) FROM jobs WHERE type = ?`, string(t))
	}
	return out, nil
}

// partitionOf returns the partition of a unit, and one partition for every unit
// that the benchmark left unnamed.
func partitionOf(unit string) mnemonic.Partition {
	if unit == "" {
		return "default"
	}
	return mnemonic.Partition(unit)
}

// prepare writes the partition and the scope that the benchmark runs in, if
// they are absent. Mnemonic writes neither on its own, and a partition holds no
// scope until one is written, so a run of the benchmark declares both.
//
// The scope is unsliced with an empty match prefix, so it takes every document
// of its partition and tags what it produces scope:all. The benchmark measures
// one memory over each unit, and a unit is already one partition, so it needs
// no second scope and no slice.
func prepare(ctx context.Context, e *mnemonic.Engine, p mnemonic.Partition) error {
	err := e.CreatePartition(ctx, p)
	if err != nil && !errors.Is(err, mnemonic.ErrPartitionExists) {
		return fmt.Errorf("create the partition %s: %w", p, err)
	}
	_, err = e.CreateScope(ctx, p, mnemonic.ScopeCreateInput{
		Name:  "All",
		Kind:  mnemonic.ScopeUnsliced,
		Key:   "scope",
		Value: "all",
	})
	if err != nil && !errors.Is(err, mnemonic.ErrDuplicateScopeKey) {
		return fmt.Errorf("create the scope of %s: %w", p, err)
	}
	return nil
}

// The layouts that a timestamp of the benchmark arrives in. The datasets are
// not consistent, and a timestamp that none of these reads is an error rather
// than a silent fall back to the time of the ingest.
var layouts = []string{
	time.RFC3339,
	"2006-01-02T15:04:05",
	"2006-01-02 15:04:05",
	"2006-01-02 15:04",
	"2006-01-02",
	"2 January 2006",
	"3:04 pm on 2 January, 2006",
}

// parseTime reads a timestamp of the benchmark.
func parseTime(s string) (time.Time, error) {
	for _, layout := range layouts {
		if at, err := time.Parse(layout, s); err == nil {
			return at, nil
		}
	}
	return time.Time{}, fmt.Errorf("no layout reads the time %q", s)
}
