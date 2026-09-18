package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/partite-ai/modelg"
	"github.com/partite-ai/optional"

	"github.com/partite-ai/mnemonic/page"
	"github.com/partite-ai/mnemonic/store"
	"github.com/partite-ai/mnemonic/store/sqlite/models"
)

// stampOf is a nullable time as the store keeps it. A time that is not known
// is null.
func stampOf(t time.Time) optional.Optional[time.Time] {
	if t.IsZero() {
		return optional.Nil[time.Time]()
	}
	return optional.Of(stamp(t))
}

// timeOf returns the time that a nullable column holds. A column that holds
// nothing gives the zero time.
//
// The test is HasValue and not IsSet: a null is set, and it holds no value.
func timeOf(v optional.Optional[time.Time]) time.Time {
	if !v.HasValue() {
		return time.Time{}
	}
	return v.Value().UTC()
}

// int64Of returns what a nullable identity column holds, and zero for null.
func int64Of(v optional.Optional[int64]) int64 {
	if !v.HasValue() {
		return 0
	}
	return v.Value()
}

// stringOf returns what a nullable text column holds, and an empty string for
// null.
func stringOf(v optional.Optional[string]) string {
	if !v.HasValue() {
		return ""
	}
	return v.Value()
}

// inStrings returns strings as the values of an IN clause.
func inStrings(values []string) modelg.InValues {
	out := make(modelg.InValues, len(values))
	for i, v := range values {
		out[i] = v
	}
	return out
}

// inValues returns identities as the values of an IN clause.
func inValues[T ~int64](ids []T) modelg.InValues {
	out := make(modelg.InValues, len(ids))
	for i, id := range ids {
		out[i] = int64(id)
	}
	return out
}

// jsonText returns a value as JSON text, which a statement reads as a set with
// json_each. A set of pairs or triples goes in this way, because an IN clause
// holds one column.
func jsonText(v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", fmt.Errorf("write a set of values as JSON: %w", err)
	}
	return string(b), nil
}

// int64s returns identities as numbers.
func int64s[T ~int64](ids []T) []int64 {
	out := make([]int64, len(ids))
	for i, id := range ids {
		out[i] = int64(id)
	}
	return out
}

// idOf returns an identity, and nothing for the zero identity. A zero scope or
// chunk means the fact belongs to neither.
func idOf(id int64) optional.Optional[int64] {
	if id == 0 {
		return optional.Nil[int64]()
	}
	return optional.Of(id)
}

// entitiesOfPartition returns [store.ErrNotFound] when a fact links to an
// entity that is not an entity of the partition.
//
// A link counts the entity and the pairs it forms, and neither the triggers
// that count nor the reads of the graph name a partition. Every entity of a
// write is therefore one of the partition before anything is written.
func (c *conn) entitiesOfPartition(ctx context.Context, pid int64, facts []store.FactInput) error {
	var all []store.EntityID
	for _, f := range facts {
		all = append(all, f.Entities...)
	}
	all = distinct(all)
	if len(all) == 0 {
		return nil
	}
	held, err := c.q.entity.SelectEntities(ctx, pid, inValues(all))
	if err != nil {
		return fmt.Errorf("read the entities of a fact: %w", err)
	}
	if len(held) != len(all) {
		return store.ErrNotFound
	}
	return nil
}

// scopeTag returns the tag that the facts of a scope carry as their own.
//
// An unsliced scope applies one fixed tag, and it holds both halves. A sliced
// scope takes the value from the fact, whose tags hold the key of its scope
// one time. A fact of no scope carries no scope tag.
func scopeTag(sc store.Scope, tags []store.Tag) store.Tag {
	if sc.Key == "" {
		return store.Tag{}
	}
	if sc.Kind == store.ScopeUnsliced {
		return store.Tag{Key: sc.Key, Value: sc.Value}
	}
	for _, t := range tags {
		if t.Key == sc.Key {
			return store.Tag{Key: sc.Key, Value: t.Value}
		}
	}
	return store.Tag{Key: sc.Key}
}

// putFacts writes the facts of one extraction pass and returns their
// identities in the order given.
func (c *conn) putFacts(ctx context.Context, scope store.ScopeID, facts []store.FactInput) ([]store.FactID, error) {
	if len(facts) == 0 {
		return nil, nil
	}
	pid, err := c.requirePartition(ctx)
	if err != nil {
		return nil, err
	}
	if err := c.entitiesOfPartition(ctx, pid, facts); err != nil {
		return nil, err
	}
	// The scope tag of each fact is the tag that its scope applies, and the
	// fact keeps it after the scope is removed.
	var sc store.Scope
	if scope != 0 {
		held, err := c.q.scope.SelectScope(ctx, int64(scope), pid)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, store.ErrNotFound
			}
			return nil, fmt.Errorf("read the scope of the facts: %w", err)
		}
		if sc, err = scopeFrom(held); err != nil {
			return nil, err
		}
	}

	// Each fact is written on its own, because its identity comes back from
	// its insert and the order of the facts is the order of the identities.
	// Its tags and its entity links then go in one statement each for every
	// fact.
	ids := make([]store.FactID, len(facts))
	var embeddings []store.RecordEmbedding
	var tags [][]any
	var links [][2]int64
	for i, f := range facts {
		own := scopeTag(sc, f.Tags)
		row, err := c.q.fact.InsertFact(ctx, &models.FactCreateParams{
			PartitionID: pid,
			ScopeID:     idOf(int64(scope)),
			ChunkID:     idOf(int64(f.Chunk)),
			Text:        f.Text,
			Class:       string(f.Class),
			Origin:      string(f.Origin),
			ObservedAt:  stamp(f.ObservedAt),
			PeriodStart: stampOf(f.Period.Start),
			PeriodEnd:   stampOf(f.Period.End),
			Tokens:      int64(f.Tokens),
			State:       string(store.FactActive),

			ScopeTagKey:   own.Key,
			ScopeTagValue: own.Value,
		})
		if err != nil {
			return nil, fmt.Errorf("write fact: %w", err)
		}
		ids[i] = store.FactID(row.ID)

		for _, t := range f.Tags {
			tags = append(tags, []any{row.ID, t.Key, t.Value})
		}
		for _, e := range f.Entities {
			links = append(links, [2]int64{row.ID, int64(e)})
		}
		for _, e := range f.Embeddings {
			if len(e.Vector) == 0 {
				continue
			}
			embeddings = append(embeddings, store.RecordEmbedding{
				Ref:       store.RecordRef{Type: store.RecordFact, ID: row.ID},
				Embedding: e,
			})
		}
	}
	if len(tags) > 0 {
		held, err := jsonText(tags)
		if err != nil {
			return nil, err
		}
		if err := c.q.fact.InsertFactTags(ctx, held); err != nil {
			return nil, fmt.Errorf("write the tags of the facts: %w", err)
		}
	}
	if len(links) > 0 {
		held, err := jsonText(links)
		if err != nil {
			return nil, err
		}
		if err := c.q.fact.InsertFactEntities(ctx, held); err != nil {
			return nil, fmt.Errorf("write the entities of the facts: %w", err)
		}
	}
	if err := c.putEmbeddings(ctx, embeddings); err != nil {
		return nil, err
	}
	if err := c.indexFacts(ctx, pid, ids); err != nil {
		return nil, err
	}
	return ids, nil
}

// indexFacts writes what the search over words reads for each fact named: the
// text of the fact and the names of the entities it links to, read from the
// links written already.
//
// A fact whose text reads "he moved there" is found by a search for Bob,
// because the name of the entity is in the body. The time a fact holds is in
// its text, in the words the content used, so a search for "March 2015" reads
// it there.
func (c *conn) indexFacts(ctx context.Context, pid int64, ids []store.FactID) error {
	if len(ids) == 0 {
		return nil
	}
	if err := c.q.memorySearch.IndexMemoryFacts(ctx, inValues(ids)); err != nil {
		return fmt.Errorf("index the facts: %w", err)
	}
	err := c.q.memorySearch.WriteMemoryTextOfFacts(ctx, inValues(ids),
		string(store.RecordFact), partitionToken(pid))
	if err != nil {
		return fmt.Errorf("index the text of the facts: %w", err)
	}
	return nil
}

// facts returns the facts named, and omits an identity it does not find.
func (c *conn) facts(ctx context.Context, ids []store.FactID) ([]store.Fact, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	pid, err := c.partitionID(ctx)
	if err != nil || pid == 0 {
		return nil, err
	}
	rows, err := c.q.fact.SelectFacts(ctx, pid, inValues(ids))
	if err != nil {
		return nil, fmt.Errorf("read facts: %w", err)
	}
	return c.factRows(ctx, rows)
}

// unconsolidatedFacts returns the facts of one scope and one class that consolidation
// has not read, oldest first, up to the watermark of the pass. A fact a model
// refused is absent, because it left the pending set when the refusal was
// recorded.
func (c *conn) unconsolidatedFacts(ctx context.Context, g store.ConsolidationGroup, after, watermark store.FactID, limit int, f store.EmbeddingFormat) ([]store.UnconsolidatedFact, error) {
	if limit < 1 || watermark < 1 {
		return nil, nil
	}
	rows, err := c.q.fact.SelectUnconsolidatedFacts(ctx, f.Model, int64(f.Dimensions),
		int64(g.Scope), string(g.Class), g.Tag.Key, g.Tag.Value,
		int64(after), int64(watermark), int64(limit))
	if err != nil {
		return nil, fmt.Errorf("read the facts that are pending: %w", err)
	}
	held := make([]*models.Fact, len(rows))
	for i, r := range rows {
		held[i] = &r.Fact
	}
	facts, err := c.factRows(ctx, held)
	if err != nil {
		return nil, err
	}
	out := make([]store.UnconsolidatedFact, len(facts))
	for i, fact := range facts {
		out[i] = store.UnconsolidatedFact{Fact: fact}
		if vector := value(rows[i].Embedding); len(vector) > 0 {
			out[i].Embedding = store.Embedding{Format: f, Vector: decodeVector(vector)}
		}
	}
	return out, nil
}

// highestFact returns the largest fact id a scope holds, over every fact and
// not the pending ones alone. It is the watermark of a consolidation pass: work
// written after the pass began is above it and waits for the next pass, so a
// pass over a store that is still being written to ends.
func (c *conn) highestFact(ctx context.Context, scope store.ScopeID) (store.FactID, error) {
	id, err := c.q.fact.SelectHighestFact(ctx, int64(scope))
	if err != nil {
		return 0, fmt.Errorf("read the highest fact of a scope: %w", err)
	}
	return store.FactID(id), nil
}

// factsOfChunks returns the active facts of the chunks named, oldest first. A
// merged fact is absent, because another fact replaces it.
func (c *conn) factsOfChunks(ctx context.Context, chunks []store.ChunkID) ([]store.Fact, error) {
	if len(chunks) == 0 {
		return nil, nil
	}
	rows, err := c.q.fact.SelectFactsOfChunks(ctx, inValues(chunks), string(store.FactActive))
	if err != nil {
		return nil, fmt.Errorf("read the facts of chunks: %w", err)
	}
	return c.factRows(ctx, rows)
}

// markMerged records that another fact replaces each fact named. The row
// remains and its links are unchanged, and no arm of a recall returns it.
func (c *conn) markMerged(ctx context.Context, merges []store.FactMerge) error {
	if len(merges) == 0 {
		return nil
	}
	held := make([][]any, len(merges))
	for i, m := range merges {
		held[i] = []any{int64(m.Fact), int64(m.Into), m.Reason}
	}
	text, err := jsonText(held)
	if err != nil {
		return err
	}
	if err := c.q.fact.MarkFactsMerged(ctx, string(store.FactMerged), text); err != nil {
		return fmt.Errorf("mark facts merged: %w", err)
	}
	return nil
}

// factRows turns rows into facts, with the tags and the entities of each.
func (c *conn) factRows(ctx context.Context, rows []*models.Fact) ([]store.Fact, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	in := make(modelg.InValues, len(rows))
	for i, r := range rows {
		in[i] = r.ID
	}
	tags, err := c.q.fact.SelectFactTags(ctx, in)
	if err != nil {
		return nil, fmt.Errorf("read the tags of facts: %w", err)
	}
	byFact := make(map[int64][]store.Tag, len(rows))
	for _, t := range tags {
		byFact[t.FactID] = append(byFact[t.FactID], store.Tag{Key: t.Key, Value: t.Value})
	}
	entities, err := c.entitiesOfFacts(ctx, in)
	if err != nil {
		return nil, err
	}

	out := make([]store.Fact, len(rows))
	for i, r := range rows {
		f := store.Fact{
			ID:         store.FactID(r.ID),
			Text:       r.Text,
			Class:      store.Class(r.Class),
			Origin:     store.Origin(r.Origin),
			ObservedAt: r.ObservedAt,
			Period:     store.TimeRange{Start: timeOf(r.PeriodStart), End: timeOf(r.PeriodEnd)},
			Tokens:     int(r.Tokens),
			Chunk:      store.ChunkID(int64Of(r.ChunkID)),
			Scope:      store.ScopeID(int64Of(r.ScopeID)),
			Tags:       byFact[r.ID],

			State:        store.FactState(r.State),
			MergedInto:   store.FactID(int64Of(r.MergedInto)),
			MergedReason: stringOf(r.MergedReason),
			Entities:     entities[r.ID],
		}
		out[i] = f
	}
	return out, nil
}

// entitiesOfFacts returns the entities each of the facts named links to, in the
// order of the entity, in one query for every fact.
func (c *conn) entitiesOfFacts(ctx context.Context, ids modelg.InValues) (map[int64][]store.EntityID, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	links, err := c.q.fact.SelectFactEntities(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("read the entities of facts: %w", err)
	}
	out := make(map[int64][]store.EntityID, len(ids))
	for _, l := range links {
		out[l.FactID] = append(out[l.FactID], store.EntityID(l.EntityID))
	}
	return out, nil
}

// markConsolidated takes facts out of the pending set. Mnemonic calls it in the
// transaction that writes the observations they produced.
func (c *conn) markConsolidated(ctx context.Context, ids []store.FactID) error {
	if len(ids) == 0 {
		return nil
	}
	if err := c.q.fact.MarkFactsConsolidated(ctx, stamp(time.Now()), inValues(ids)); err != nil {
		return fmt.Errorf("mark facts consolidated: %w", err)
	}
	return nil
}

// markPending puts facts back in the pending set, so that a later batch of the
// same pass reads them again. A fact that a model refused stays out of the set:
// it left with a reason recorded on it.
func (c *conn) markPending(ctx context.Context, ids []store.FactID) error {
	if len(ids) == 0 {
		return nil
	}
	pid, err := c.partitionID(ctx)
	if err != nil || pid == 0 {
		return err
	}
	if err := c.q.fact.MarkFactsPending(ctx, pid, inValues(ids)); err != nil {
		return fmt.Errorf("return facts to the pending set: %w", err)
	}
	return nil
}

// refuseFactConsolidation takes a fact out of the pending set, with the reason
// a model or its provider refused it. The fact itself remains.
func (c *conn) refuseFactConsolidation(ctx context.Context, id store.FactID, reason string) error {
	if err := c.q.fact.RefuseFactConsolidation(ctx, reason, int64(id)); err != nil {
		return fmt.Errorf("record that a fact was refused: %w", err)
	}
	return nil
}

// deleteFacts removes facts.
func (c *conn) deleteFacts(ctx context.Context, ids []store.FactID) error {
	if len(ids) == 0 {
		return nil
	}
	pid, err := c.partitionID(ctx)
	if err != nil || pid == 0 {
		return err
	}
	going := models.FactSelection{Partition: pid, IDs: int64s(ids)}
	if err := c.beforeFactRemoval(ctx, going); err != nil {
		return err
	}
	if err := c.q.fact.DeleteFacts(ctx, going); err != nil {
		return fmt.Errorf("remove facts: %w", err)
	}
	return nil
}

// beforeFactRemoval writes what a removal of facts changes in the rows that
// stay, and runs before the removal, while the links to those facts remain.
//
// It keeps each chain of merged facts whole, and it marks every observation
// that holds one of the facts, so that the next pass of its scope writes the
// observation again. The mark commits with the removal. It names no work: a
// pass reads the marks of its scope before its first wave, and what it reads is
// everything that lost a fact since the last pass.
//
// A removal of documents takes their facts through the foreign keys, and it
// runs this first over the same facts.
func (c *conn) beforeFactRemoval(ctx context.Context, going models.FactSelection) error {
	err := c.q.fact.RelinkMerges(ctx, going, string(store.FactMerged), string(store.FactActive))
	if err != nil {
		return fmt.Errorf("relink the facts merged into removed facts: %w", err)
	}
	if err := c.q.observation.MarkObservationsDirty(ctx, going); err != nil {
		return fmt.Errorf("mark the observations that lost a fact: %w", err)
	}
	return nil
}

// listFacts returns one page of the facts of this partition.
func (c *conn) listFacts(ctx context.Context, p store.FactSearch) (page.Set[store.Fact], error) {
	var out page.Set[store.Fact]
	pid, err := c.partitionID(ctx)
	if err != nil || pid == 0 {
		out.Last = true
		return out, err
	}
	search, ok, err := c.memorySearchFor(ctx, p.Search)
	if err != nil || !ok {
		out.Last = true
		return out, err
	}
	cursor, limit := cursorOf(p.Cursor), limitOf(p.Limit)
	f := factFilters(p)
	rows, err := c.q.fact.ListFacts(ctx, factSort(p.Sort), order(p.Order), pid, cursor,
		f.origin, f.state, f.document, f.conversation, f.key, f.value, search, limit)
	if err != nil {
		return out, fmt.Errorf("list the facts of a partition: %w", err)
	}
	held := make([]*models.Fact, 0, 8)
	for row := range rows.Rows() {
		held = append(held, row)
	}
	out.Records, err = c.factRows(ctx, held)
	if err != nil {
		return page.Set[store.Fact]{}, err
	}
	out.Cursor, _ = rows.EndCursor()
	out.Last = rows.IsLast()
	return out, nil
}

// countFacts returns how many facts the search matches.
func (c *conn) countFacts(ctx context.Context, p store.FactSearch) (int, error) {
	pid, err := c.partitionID(ctx)
	if err != nil || pid == 0 {
		return 0, err
	}
	search, ok, err := c.memorySearchFor(ctx, p.Search)
	if err != nil || !ok {
		return 0, err
	}
	f := factFilters(p)
	n, err := c.q.fact.CountFacts(ctx, pid, f.origin, f.state, f.document,
		f.conversation, f.key, f.value, search)
	if err != nil {
		return 0, fmt.Errorf("count the facts of a partition: %w", err)
	}
	return int(n), nil
}

// listFilter holds what narrows a list of facts, as the query reads it.
type listFilter struct {
	origin, state, conversation, key, value optional.Optional[string]
	document                                optional.Optional[int64]
}

func factFilters(p store.FactSearch) listFilter {
	out := listFilter{
		origin:       optional.Nil[string](),
		state:        optional.Nil[string](),
		conversation: optional.Nil[string](),
		key:          optional.Nil[string](),
		value:        optional.Nil[string](),
		document:     optional.Nil[int64](),
	}
	if p.Origin.HasValue() {
		out.origin = optional.Of(string(p.Origin.Value()))
	}
	if p.State.HasValue() {
		out.state = optional.Of(string(p.State.Value()))
	}
	if p.Conversation.HasValue() {
		out.conversation = optional.Of(string(p.Conversation.Value()))
	}
	if p.Document.HasValue() {
		out.document = optional.Of(int64(p.Document.Value()))
	}
	if p.Tag.HasValue() {
		held := p.Tag.Value()
		out.key, out.value = optional.Of(held.Key), optional.Of(held.Value)
	}
	return out
}

// factSort turns what a caller asked for into what a query writes.
func factSort(s store.FactSort) models.FactSort {
	if s == store.FactByWritten {
		return models.FactByWritten
	}
	return models.FactByObserved
}

// deleteFactsByTag removes every fact that holds one tag.
func (c *conn) deleteFactsByTag(ctx context.Context, t store.Tag) (int, error) {
	pid, err := c.partitionID(ctx)
	if err != nil || pid == 0 {
		return 0, err
	}
	going := models.FactSelection{Partition: pid, Tag: &models.Tag{Key: t.Key, Value: t.Value}}
	n, err := c.q.fact.CountSelectedFacts(ctx, going)
	if err != nil {
		return 0, fmt.Errorf("count the facts of a tag: %w", err)
	}
	if n == 0 {
		return 0, nil
	}
	if err := c.beforeFactRemoval(ctx, going); err != nil {
		return 0, err
	}
	if err := c.q.fact.DeleteFacts(ctx, going); err != nil {
		return 0, fmt.Errorf("remove the facts of a tag: %w", err)
	}
	return int(n), nil
}

// resetConsolidation returns facts of the partition to the pending set. The
// count comes first, because an UPDATE states how many rows it matched and not
// how many of them the marks were set on.
func (c *conn) resetConsolidation(ctx context.Context, what store.ConsolidationReset) (int, error) {
	pid, err := c.partitionID(ctx)
	if err != nil || pid == 0 {
		return 0, err
	}
	var n int64
	switch what {
	case store.ResetRefused:
		n, err = c.q.fact.CountRefusedFacts(ctx, pid)
	case store.ResetAll:
		n, err = c.q.fact.CountReadFacts(ctx, pid)
	default:
		return 0, fmt.Errorf("a reset of %d, which is no ConsolidationReset", what)
	}
	if err != nil {
		return 0, fmt.Errorf("count the facts to return to the pending set: %w", err)
	}
	if n == 0 {
		return 0, nil
	}
	switch what {
	case store.ResetRefused:
		err = c.q.fact.ResetRefusedFacts(ctx, pid)
	case store.ResetAll:
		err = c.q.fact.ResetAllFacts(ctx, pid)
	}
	if err != nil {
		return 0, fmt.Errorf("return facts to the pending set: %w", err)
	}
	return int(n), nil
}
