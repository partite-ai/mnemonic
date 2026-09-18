package sqlite

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/partite-ai/modelg"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mnemonic/page"
	"github.com/partite-ai/mnemonic/store"
	"github.com/partite-ai/mnemonic/store/sqlite/models"
)

// archiveCap is how many states of one observation the archive keeps. Each
// write removes the rows of that observation above the cap, so the archive
// stays bounded without a pass of its own.
const archiveCap = 50

// createObservation writes a new observation, links it to its facts, and puts
// it in the index that the search over words reads.
func (c *conn) createObservation(ctx context.Context, o store.ObservationCreate) (store.ObservationID, error) {
	pid, err := c.requirePartition(ctx)
	if err != nil {
		return 0, err
	}
	row, err := c.q.observation.InsertObservation(ctx, &models.ObservationCreateParams{
		PartitionID:   pid,
		ScopeID:       idOf(int64(o.Scope)),
		Topic:         o.Topic,
		Text:          o.Text,
		Class:         string(o.Class),
		ScopeTagKey:   o.ScopeTag.Key,
		ScopeTagValue: o.ScopeTag.Value,
		PeriodStart:   stampOf(o.Period.Start),
		PeriodEnd:     stampOf(o.Period.End),
		Tokens:        int64(o.Tokens),
		UpdatedAt:     stamp(time.Now()),
	})
	if err != nil {
		return 0, fmt.Errorf("write observation: %w", err)
	}
	id := store.ObservationID(row.ID)
	if err := c.linkFacts(ctx, id, o.Facts); err != nil {
		return 0, err
	}
	if err := c.embedObservation(ctx, id, o.Embeddings); err != nil {
		return 0, err
	}
	if err := c.indexObservation(ctx, pid, id, o.Class, o.Text, o.Facts); err != nil {
		return 0, err
	}
	return id, nil
}

// updateObservation archives the state an observation is in, writes the new
// text and period over it, links the facts that the write adds and unlinks the
// facts that it removes.
//
// It leaves the dirty mark as it stands. An observation that lost a fact still
// needs a rebuild after this, because the text this write carries came from a
// call that was not told which claims lost their facts.
func (c *conn) updateObservation(ctx context.Context, o store.ObservationUpdate) error {
	pid, err := c.partitionID(ctx)
	if err != nil {
		return err
	}
	if pid == 0 {
		return store.ErrNotFound
	}
	archived := models.ObservationSelection{Partition: pid, IDs: []int64{int64(o.ID)}}
	if err := c.archiveObservations(ctx, archived); err != nil {
		return err
	}
	err = c.q.observation.WriteObservationText(ctx, o.Text,
		stampOf(o.Period.Start), stampOf(o.Period.End),
		int64(o.Tokens), stamp(time.Now()), int64(o.ID))
	if err != nil {
		return fmt.Errorf("write the text of an observation: %w", err)
	}
	if err := c.linkFacts(ctx, o.ID, o.AddFacts); err != nil {
		return err
	}
	if len(o.RemoveFacts) > 0 {
		if err := c.q.observation.DeleteObservationFacts(ctx, int64(o.ID), inValues(o.RemoveFacts)); err != nil {
			return fmt.Errorf("unlink facts from an observation: %w", err)
		}
	}
	if err := c.embedObservation(ctx, o.ID, o.Embeddings); err != nil {
		return err
	}

	// The index holds the names of the entities of every fact under the
	// observation, so it is written from the facts as they now stand and not
	// from the ones this write added or removed.
	held, err := c.observations(ctx, []store.ObservationID{o.ID})
	if err != nil {
		return err
	}
	if len(held) == 0 {
		return store.ErrNotFound
	}
	return c.indexObservation(ctx, pid, o.ID, held[0].Class, o.Text, held[0].Facts)
}

// markRebuilt clears the count of removals of an observation, while it holds
// the count that the rebuild read.
//
// A removal raises the count in the transaction that removes the fact, and a
// write transaction runs alone, so no removal commits between this check and
// the commit of the rebuild.
func (c *conn) markRebuilt(ctx context.Context, id store.ObservationID, removals int) error {
	pid, err := c.partitionID(ctx)
	if err != nil {
		return err
	}
	_, ok, err := found(c.q.observation.MarkObservationRebuilt(ctx, pid, int64(id), int64(removals)))
	if err != nil {
		return fmt.Errorf("clear the mark on an observation that was rebuilt: %w", err)
	}
	if !ok {
		return store.ErrObservationChanged
	}
	return nil
}

// observationTimelines returns the events under the observations named, oldest
// first, under the observation each one belongs to.
func (c *conn) observationTimelines(ctx context.Context, ids []store.ObservationID) (map[store.ObservationID][]store.TimelineEntry, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := c.q.observation.SelectObservationTimelines(ctx, inValues(ids),
		string(store.FactActive))
	if err != nil {
		return nil, fmt.Errorf("read the events under observations: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	out := make(map[store.ObservationID][]store.TimelineEntry)
	for _, r := range rows {
		id := store.ObservationID(r.ObservationID)
		out[id] = append(out[id], store.TimelineEntry{
			Fact:   store.FactID(r.FactID),
			Text:   r.Text,
			Tokens: int(r.Tokens),
			At:     r.ObservedAt,
		})
	}
	return out, nil
}

// observationsOfFacts returns the observations that hold each of the facts
// named, oldest first, under the fact, in one query for every fact.
func (c *conn) observationsOfFacts(ctx context.Context, ids []store.FactID) (map[store.FactID][]store.ObservationID, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	pid, err := c.partitionID(ctx)
	if err != nil || pid == 0 {
		return nil, err
	}
	rows, err := c.q.observation.SelectObservationsOfFacts(ctx, pid, inValues(ids))
	if err != nil {
		return nil, fmt.Errorf("read the observations of facts: %w", err)
	}
	out := make(map[store.FactID][]store.ObservationID, len(ids))
	for _, r := range rows {
		f := store.FactID(r.FactID)
		out[f] = append(out[f], store.ObservationID(r.ObservationID))
	}
	return out, nil
}

// deleteObservations removes observations and archives the state each one was
// in. Their facts remain, and each was consolidated one time, so no later pass
// builds the observation again.
func (c *conn) deleteObservations(ctx context.Context, ids []store.ObservationID) error {
	if len(ids) == 0 {
		return nil
	}
	pid, err := c.partitionID(ctx)
	if err != nil || pid == 0 {
		return err
	}
	return c.removeObservations(ctx, models.ObservationSelection{Partition: pid, IDs: int64s(ids)})
}

// deleteObservationsByTag removes every observation that holds the tag. An
// observation holds its scope tag and no other, so this removes the
// observations of one scope tag value.
func (c *conn) deleteObservationsByTag(ctx context.Context, t store.Tag) (int, error) {
	pid, err := c.partitionID(ctx)
	if err != nil || pid == 0 {
		return 0, err
	}
	going := models.ObservationSelection{Partition: pid, Tag: &models.Tag{Key: t.Key, Value: t.Value}}
	n, err := c.q.observation.CountSelectedObservations(ctx, going)
	if err != nil {
		return 0, fmt.Errorf("count the observations of a tag: %w", err)
	}
	if n == 0 {
		return 0, nil
	}
	if err := c.removeObservations(ctx, going); err != nil {
		return 0, err
	}
	return int(n), nil
}

// removeObservations archives the observations a selection names, and removes
// them.
func (c *conn) removeObservations(ctx context.Context, going models.ObservationSelection) error {
	if err := c.archiveObservations(ctx, going); err != nil {
		return err
	}
	if err := c.q.observation.DeleteObservations(ctx, going); err != nil {
		return fmt.Errorf("remove observations: %w", err)
	}
	return nil
}

// linkFacts puts facts under an observation.
func (c *conn) linkFacts(ctx context.Context, id store.ObservationID, facts []store.FactID) error {
	if len(facts) == 0 {
		return nil
	}
	held, err := jsonText(facts)
	if err != nil {
		return err
	}
	if err := c.q.observation.InsertObservationFacts(ctx, int64(id), held); err != nil {
		return fmt.Errorf("link facts to an observation: %w", err)
	}
	return nil
}

// embedObservation writes the embeddings of an observation, one for each
// format the engine writes, and does nothing for a write that carries none.
func (c *conn) embedObservation(ctx context.Context, id store.ObservationID, es []store.Embedding) error {
	ref := store.RecordRef{Type: store.RecordObservation, ID: int64(id)}
	write := make([]store.RecordEmbedding, 0, len(es))
	for _, e := range es {
		if len(e.Vector) == 0 {
			continue
		}
		write = append(write, store.RecordEmbedding{Ref: ref, Embedding: e})
	}
	// A vector stands for the text it was computed from, so the vectors an
	// observation held are removed before the text is written over them. A
	// write that carries none leaves the observation with none, and the search
	// over meaning returns it again once something embeds the text it now
	// holds.
	if err := c.q.embedding.DeleteEmbeddingsOfSubject(ctx,
		string(store.RecordObservation), int64(id)); err != nil {
		return fmt.Errorf("remove the embeddings of an observation: %w", err)
	}
	if len(write) == 0 {
		return nil
	}
	return c.putEmbeddings(ctx, write)
}

// indexObservation writes what the search over words reads: the text of the
// observation and the names of the entities that its facts name.
//
// An observation stores no entity link of its own. Its entities are the
// entities of the facts under it, so the body is built from them.
func (c *conn) indexObservation(ctx context.Context, pid int64, id store.ObservationID, class store.Class, text string, facts []store.FactID) error {
	links, err := c.entitiesOfFacts(ctx, inValues(facts))
	if err != nil {
		return err
	}
	parts := []string{text}
	names, err := c.entityNames(ctx, facts, links)
	if err != nil {
		return err
	}
	parts = append(parts, names...)
	held := factEntities(facts, links)
	row, err := c.q.memorySearch.IndexMemoryObservation(ctx, int64(id), pid, string(class))
	if err != nil {
		return fmt.Errorf("index an observation: %w", err)
	}
	return c.writeMemoryText(ctx, row, store.RecordObservation, pid,
		strings.Join(parts, " "), entityTokens(held))
}

// factEntities returns the entities that a set of facts names, one entry for
// each link and in the order the facts gave them. An entity that several facts
// name appears once for each of them. links holds the entities of each fact.
func factEntities(facts []store.FactID, links map[int64][]store.EntityID) []store.EntityID {
	var out []store.EntityID
	for _, f := range facts {
		out = append(out, links[int64(f)]...)
	}
	return out
}

// entityNames returns the name of each entity that a set of facts names, each
// one time and in the order the facts gave them. links holds the entities of
// each fact.
func (c *conn) entityNames(ctx context.Context, facts []store.FactID, links map[int64][]store.EntityID) ([]string, error) {
	var ids []store.EntityID
	seen := make(map[store.EntityID]bool)
	for _, f := range facts {
		for _, e := range links[int64(f)] {
			if seen[e] {
				continue
			}
			seen[e] = true
			ids = append(ids, e)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	named, err := c.entities(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]string, len(named))
	for i, e := range named {
		out[i] = e.Name
	}
	return out, nil
}

// archiveObservations writes the state of the observations a selection names to
// the archive, and removes the rows of each of them above the cap.
func (c *conn) archiveObservations(ctx context.Context, held models.ObservationSelection) error {
	if err := c.q.observation.ArchiveObservations(ctx, stamp(time.Now()), held); err != nil {
		return fmt.Errorf("archive observations: %w", err)
	}
	if err := c.q.observation.TrimObservationArchive(ctx, held, archiveCap); err != nil {
		return fmt.Errorf("trim the archive of observations: %w", err)
	}
	return nil
}

// observations returns the observations named, and omits an identity it does
// not find.
func (c *conn) observations(ctx context.Context, ids []store.ObservationID) ([]store.Observation, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	pid, err := c.partitionID(ctx)
	if err != nil || pid == 0 {
		return nil, err
	}
	rows, err := c.q.observation.SelectObservations(ctx, pid, inValues(ids))
	if err != nil {
		return nil, fmt.Errorf("read observations: %w", err)
	}
	return c.observationRows(ctx, rows)
}

// dirtyObservations returns the observations of a consolidation group that
// lost a fact and need their text written again.
func (c *conn) dirtyObservations(ctx context.Context, g store.ConsolidationGroup, limit int) ([]store.Observation, error) {
	if limit < 1 {
		return nil, nil
	}
	rows, err := c.q.observation.SelectDirtyObservations(ctx, int64(g.Scope), string(g.Class),
		g.Tag.Key, g.Tag.Value, int64(limit))
	if err != nil {
		return nil, fmt.Errorf("read the observations that need a rebuild: %w", err)
	}
	return c.observationRows(ctx, rows)
}

// observationRows turns rows into observations, with the facts of each.
func (c *conn) observationRows(ctx context.Context, rows []*models.Observation) ([]store.Observation, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	ids := make(modelg.InValues, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	links, err := c.q.observation.SelectObservationFacts(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("read the facts of observations: %w", err)
	}
	facts := make(map[int64][]store.FactID, len(rows))
	for _, l := range links {
		facts[l.ObservationID] = append(facts[l.ObservationID], store.FactID(l.FactID))
	}
	saidRows, err := c.q.observation.SelectObservationSaidAt(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("read the day the content of observations was said: %w", err)
	}
	said := make(map[int64]time.Time, len(saidRows))
	for _, r := range saidRows {
		said[r.ObservationID] = r.SaidAt
	}

	out := make([]store.Observation, len(rows))
	for i, r := range rows {
		out[i] = store.Observation{
			ID:       store.ObservationID(r.ID),
			Topic:    r.Topic,
			Text:     r.Text,
			Class:    store.Class(r.Class),
			Scope:    store.ScopeID(int64Of(r.ScopeID)),
			ScopeTag: store.Tag{Key: r.ScopeTagKey, Value: r.ScopeTagValue},
			Facts:    facts[r.ID],
			Period: store.TimeRange{
				Start: timeOf(r.PeriodStart),
				End:   timeOf(r.PeriodEnd),
			},
			Tokens:    int(r.Tokens),
			Removals:  int(r.Removals),
			UpdatedAt: r.UpdatedAt,
			SaidAt:    said[r.ID],
		}
	}
	return out, nil
}

// observationHistory returns the archived states of one observation, newest
// first. A limit of zero or less is every state the archive holds, which the
// cap bounds.
func (c *conn) observationHistory(ctx context.Context, id store.ObservationID, limit int) ([]store.ArchivedObservation, error) {
	pid, err := c.partitionID(ctx)
	if err != nil || pid == 0 {
		return nil, err
	}
	if limit < 1 {
		limit = -1
	}
	rows, err := c.q.observation.SelectObservationArchive(ctx, pid, int64(id), int64(limit))
	if err != nil {
		return nil, fmt.Errorf("read the archive of an observation: %w", err)
	}
	out := make([]store.ArchivedObservation, len(rows))
	for i, r := range rows {
		out[i] = store.ArchivedObservation{
			Observation: store.ObservationID(r.ObservationID),
			Text:        r.Text,
			Facts:       archivedFacts(r.Facts),
			Period: store.TimeRange{
				Start: timeOf(r.PeriodStart),
				End:   timeOf(r.PeriodEnd),
			},
			ArchivedAt: r.ArchivedAt,
		}
	}
	return out, nil
}

// archivedFacts reads back the identities that an archive row holds. A row
// that cannot be read holds no facts, because the archive is a record for a
// person and nothing in mnemonic acts on it.
func archivedFacts(raw string) []store.FactID {
	var ids []int64
	if err := json.Unmarshal([]byte(raw), &ids); err != nil {
		return nil
	}
	out := make([]store.FactID, len(ids))
	for i, id := range ids {
		out[i] = store.FactID(id)
	}
	return out
}

// listObservations returns one page of the observations of this partition.
func (c *conn) listObservations(ctx context.Context, p store.ObservationSearch) (page.Set[store.Observation], error) {
	var out page.Set[store.Observation]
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
	class, key, value, fact := observationFilters(p)
	rows, err := c.q.observation.ListObservations(ctx, observationSort(p.Sort), order(p.Order),
		pid, cursor, class, key, value, fact, search, limit)
	if err != nil {
		return out, fmt.Errorf("list the observations of a partition: %w", err)
	}
	held := make([]*models.Observation, 0, 8)
	for row := range rows.Rows() {
		held = append(held, row)
	}
	out.Records, err = c.observationRows(ctx, held)
	if err != nil {
		return page.Set[store.Observation]{}, err
	}
	out.Cursor, _ = rows.EndCursor()
	out.Last = rows.IsLast()
	return out, nil
}

// countObservations returns how many observations the search matches.
func (c *conn) countObservations(ctx context.Context, p store.ObservationSearch) (int, error) {
	pid, err := c.partitionID(ctx)
	if err != nil || pid == 0 {
		return 0, err
	}
	search, ok, err := c.memorySearchFor(ctx, p.Search)
	if err != nil || !ok {
		return 0, err
	}
	class, key, value, fact := observationFilters(p)
	n, err := c.q.observation.CountObservations(ctx, pid, class, key, value, fact, search)
	if err != nil {
		return 0, fmt.Errorf("count the observations of a partition: %w", err)
	}
	return int(n), nil
}

// observationFilters turns what narrows a list into what the query reads.
func observationFilters(p store.ObservationSearch) (class, key, value optional.Optional[string], fact optional.Optional[int64]) {
	class, key, value = optional.Nil[string](), optional.Nil[string](), optional.Nil[string]()
	fact = optional.Nil[int64]()
	if p.Class.HasValue() {
		class = optional.Of(string(p.Class.Value()))
	}
	if p.Tag.HasValue() {
		held := p.Tag.Value()
		key, value = optional.Of(held.Key), optional.Of(held.Value)
	}
	if p.Fact.HasValue() {
		fact = optional.Of(int64(p.Fact.Value()))
	}
	return class, key, value, fact
}

// observationSort turns what a caller asked for into what a query writes.
func observationSort(s store.ObservationSort) models.ObservationSort {
	if s == store.ObservationByOpened {
		return models.ObservationByOpened
	}
	return models.ObservationByUpdated
}

// deleteAllObservations removes every observation of this partition.
func (c *conn) deleteAllObservations(ctx context.Context) (int, error) {
	pid, err := c.partitionID(ctx)
	if err != nil || pid == 0 {
		return 0, err
	}
	n, err := c.q.observation.CountPartitionObservations(ctx, pid)
	if err != nil {
		return 0, fmt.Errorf("count the observations of a partition: %w", err)
	}
	if n == 0 {
		return 0, nil
	}
	if err := c.q.observation.DeletePartitionObservations(ctx, pid); err != nil {
		return 0, fmt.Errorf("remove the observations of a partition: %w", err)
	}
	return int(n), nil
}
