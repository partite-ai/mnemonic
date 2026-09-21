package extract

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/partite-ai/mnemonic/internal/extract/modelmessages"
	"github.com/partite-ai/mnemonic/internal/resolve"
	"github.com/partite-ai/mnemonic/store"
)

// EntityRefs are the three ways one fact refers to entities: the entity names
// its claim holds, the entities a caller gave by identity, and the values of
// its labels.
//
// Extraction returns names and labels. An application that writes a fact gives
// names, identities, or both.
type EntityRefs struct {
	// Names are the entity names the claim holds. Each of them resolves onto an
	// entity, or becomes one.
	Names []string

	// IDs are the entities the caller named by identity. They are taken as they
	// are, and they are evidence while the names of the same fact resolve.
	IDs []store.EntityID

	// Labels are the names of the entities that the labels of the fact make, as
	// [Assignment.EntityName] writes them. A label is a value of a controlled
	// vocabulary, so its name is exact.
	Labels []string
}

// ResolveEntities returns the entities of each fact: the ones a caller gave by
// identity, then the ones its names resolved onto, then the ones its labels
// name, each one time and in the order the names appeared. It writes an entity
// for each name that resolved onto none.
//
// A fact that an application writes reads this as well, so one path turns a
// name into an entity whether extraction found the name or a caller supplied
// it.
//
// Each name is scored beside the other entities of its own fact, so one name in
// two facts of a call can resolve onto two entities. The candidates of a name
// are read one time and shared by every fact that holds it.
//
// A label is not resolved. It links to the entity whose normalized name is its
// own, and to a new entity of that name when there is none. Resolution would
// link a label to the entity of a similar value: in a vocabulary that holds
// health and healthcare, the first fact labelled healthcare would link to the
// entity of health, and no entity of healthcare would ever be written.
func ResolveEntities(ctx context.Context, tx store.WriteTx, refs []EntityRefs, at time.Time) ([][]store.EntityID, error) {
	out := make([][]store.EntityID, len(refs))
	r := newResolution(tx, at, refs)
	if r.namesNothing() {
		for i, f := range refs {
			out[i] = distinctEntities(f.IDs)
		}
		return out, nil
	}
	if err := r.matchExistingEntities(ctx); err != nil {
		return nil, err
	}
	if err := r.writeLabelEntities(ctx); err != nil {
		return nil, err
	}

	resolved := make([]map[string]store.EntityID, len(refs))
	for i := range refs {
		held, err := r.resolveNamesOfFact(ctx, i, refs[i].IDs)
		if err != nil {
			return nil, err
		}
		resolved[i] = held
	}

	if err := r.writeUnmatchedEntities(ctx); err != nil {
		return nil, err
	}
	for i := range refs {
		out[i] = r.entitiesOfFact(i, refs[i], resolved[i])
	}
	return out, nil
}

// A resolution turns the entity references of one call into entities. It holds
// what the call has read and written so far, so that a name is read one time
// and an entity is written one time however many facts name it.
type resolution struct {
	tx store.WriteTx
	at time.Time

	// names and labels are what each fact names, trimmed and with each name one
	// time for that fact. keys and labelKeys are the normalized names of all of
	// them, each one time for the call, which is what the store is read by.
	names, labels   [][]string
	keys, labelKeys []string

	// entityOf holds the entity of a normalized name: the ones the store
	// already held, the ones the labels wrote, and the ones the names that
	// matched nothing wrote.
	entityOf map[string]store.EntityID

	// candidates holds the entities that a name might resolve onto, under the
	// normalized name. A name is read one time for the whole call.
	candidates map[string][]resolve.Candidate

	// graph reads how often two entities appear together, which is one term of
	// the score.
	graph *entityGraph

	// unmatched are the names that resolved onto no entity, in the order they
	// appeared and each one time. They become entities together at the end.
	unmatched    []string
	unmatchedSet map[string]bool
}

func newResolution(tx store.WriteTx, at time.Time, refs []EntityRefs) *resolution {
	names := make([][]string, len(refs))
	labels := make([][]string, len(refs))
	for i, f := range refs {
		names[i], labels[i] = f.Names, f.Labels
	}
	r := &resolution{
		tx:           tx,
		at:           at,
		entityOf:     make(map[string]store.EntityID),
		candidates:   make(map[string][]resolve.Candidate),
		graph:        &entityGraph{tx: tx},
		unmatchedSet: make(map[string]bool),
	}
	r.names, r.keys = cleanNames(names)
	r.labels, r.labelKeys = cleanNames(labels)
	return r
}

// namesNothing reports whether the call holds no name and no label. Every fact
// of such a call takes the entities its caller gave and nothing else.
func (r *resolution) namesNothing() bool {
	return len(r.keys) == 0 && len(r.labelKeys) == 0
}

// matchExistingEntities reads the entity whose normalized name is each name of
// the call. An exact match answers that name for every fact, so it needs
// neither candidates nor a score.
func (r *resolution) matchExistingEntities(ctx context.Context) error {
	held, err := r.tx.EntitiesByName(ctx, append(slices.Clone(r.keys), r.labelKeys...))
	if err != nil {
		return err
	}
	for _, e := range held {
		r.entityOf[e.NormalizedName] = e.ID
	}
	return nil
}

// writeLabelEntities writes an entity for each label of the call that matched
// none. A label has the name it was given, so two labels of one call are two
// entities however alike their names are.
//
// This runs before any name resolves. A name of the call that is the name of a
// label then matches that entity exactly, and writes no second entity of that
// name.
func (r *resolution) writeLabelEntities(ctx context.Context) error {
	var write []store.NewEntity
	for _, held := range r.labels {
		for _, label := range held {
			key := resolve.Key(label)
			if _, ok := r.entityOf[key]; ok {
				continue
			}
			// A placeholder, so that a label two facts hold is written one time.
			r.entityOf[key] = 0
			write = append(write, store.NewEntity{Name: resolve.Normalize(label), Normalized: key})
		}
	}
	if len(write) == 0 {
		return nil
	}
	made, err := r.tx.CreateEntities(ctx, write)
	if err != nil {
		return err
	}
	for i, e := range write {
		r.entityOf[e.Normalized] = made[i]
	}
	return nil
}

// resolveNamesOfFact returns the entity of each name of one fact that resolved,
// under the normalized name. A name that resolved onto no entity is absent from
// the result and is held for writeUnmatchedEntities.
//
// The entities the fact already names are the evidence a name is scored
// against: the ones the caller gave, the ones its other names matched exactly,
// and the ones its labels name. A name that resolves joins them, so a later
// name of the same fact is scored against it.
func (r *resolution) resolveNamesOfFact(ctx context.Context, at int, given []store.EntityID) (map[string]store.EntityID, error) {
	known := newFactEntities(given)
	resolved := make(map[string]store.EntityID, len(r.names[at]))

	for _, name := range r.names[at] {
		key := resolve.Key(name)
		if id, ok := r.entityOf[key]; ok {
			resolved[key] = id
			known.add(id)
		}
	}
	for _, label := range r.labels[at] {
		known.add(r.entityOf[resolve.Key(label)])
	}

	for _, name := range r.names[at] {
		key := resolve.Key(name)
		if _, ok := resolved[key]; ok {
			continue
		}
		candidates, err := r.candidatesFor(ctx, name)
		if err != nil {
			return nil, err
		}
		scored, err := r.graph.withCoOccurrence(ctx, candidates, known.ids)
		if err != nil {
			return nil, err
		}
		mention := resolve.Mention{Name: name, Beside: known.int64s(), At: r.at}
		best, _, ok := resolve.Best(mention, scored)
		if !ok {
			r.holdUnmatched(name)
			continue
		}
		resolved[key] = store.EntityID(best.ID)
		known.add(store.EntityID(best.ID))
	}
	return resolved, nil
}

// candidatesFor returns the entities that a name might resolve onto, with what
// the score needs of each one. The candidates of a name are read one time and
// kept for the rest of the call.
func (r *resolution) candidatesFor(ctx context.Context, name string) ([]resolve.Candidate, error) {
	key := resolve.Key(name)
	if held, ok := r.candidates[key]; ok {
		return held, nil
	}
	found, err := r.tx.EntityCandidates(ctx, name, resolve.CandidateCap)
	if err != nil {
		return nil, err
	}
	out := make([]resolve.Candidate, len(found))
	for i, e := range found {
		out[i] = resolve.Candidate{
			ID:       int64(e.ID),
			Name:     e.Name,
			Trigrams: resolve.Trigrams(e.Name),
			LastSeen: e.LastSeen,
		}
	}
	admitted := resolve.Admissible(name, out)
	r.candidates[key] = admitted
	return admitted, nil
}

// holdUnmatched keeps a name that resolved onto no entity. The names of the
// call that resolved onto none become entities together.
func (r *resolution) holdUnmatched(name string) {
	key := resolve.Key(name)
	if r.unmatchedSet[key] {
		return
	}
	r.unmatchedSet[key] = true
	r.unmatched = append(r.unmatched, name)
}

// writeUnmatchedEntities writes the entities of the names that resolved onto
// none, and holds the entity of each.
//
// Those names are compared with each other first, and two that
// [resolve.Together] reports as one become one entity. Without that step two
// spellings of one name that arrive together both match writeNothing, because
// neither is an entity yet, and each writes a row of its own.
func (r *resolution) writeUnmatchedEntities(ctx context.Context) error {
	if len(r.unmatched) == 0 {
		return nil
	}
	var write []store.NewEntity
	var written []string
	at := make(map[string]int, len(r.unmatched))

	for _, name := range r.unmatched {
		same := -1
		for i, already := range written {
			if resolve.Together(name, already) {
				same = i
				break
			}
		}
		if same >= 0 {
			at[name] = same
			continue
		}
		at[name] = len(write)
		write = append(write, store.NewEntity{Name: resolve.Normalize(name), Normalized: resolve.Key(name)})
		written = append(written, name)
	}

	made, err := r.tx.CreateEntities(ctx, write)
	if err != nil {
		return err
	}
	for _, name := range r.unmatched {
		r.entityOf[resolve.Key(name)] = made[at[name]]
	}
	return nil
}

// entitiesOfFact returns the entities of one fact: the ones the caller gave,
// then the one each of its names came to, then the ones its labels name, each
// one time and in that order.
func (r *resolution) entitiesOfFact(at int, refs EntityRefs, resolved map[string]store.EntityID) []store.EntityID {
	held := make([]store.EntityID, 0, len(refs.IDs)+len(r.names[at])+len(r.labels[at]))
	held = append(held, refs.IDs...)
	for _, name := range r.names[at] {
		key := resolve.Key(name)
		if id, ok := resolved[key]; ok {
			held = append(held, id)
			continue
		}
		// A name that resolved onto nothing is an entity this call wrote.
		if id, ok := r.entityOf[key]; ok {
			held = append(held, id)
		}
	}
	for _, label := range r.labels[at] {
		held = append(held, r.entityOf[resolve.Key(label)])
	}
	return distinctEntities(held)
}

// factEntities are the entities of one fact that are known while its names
// resolve, in the order they were found.
type factEntities struct {
	ids  []store.EntityID
	held map[store.EntityID]bool
}

func newFactEntities(given []store.EntityID) *factEntities {
	f := &factEntities{held: make(map[store.EntityID]bool, len(given))}
	for _, id := range given {
		f.add(id)
	}
	return f
}

// add takes an entity the fact names, and passes over one it names already.
func (f *factEntities) add(id store.EntityID) {
	if f.held[id] {
		return
	}
	f.held[id] = true
	f.ids = append(f.ids, id)
}

// int64s returns the entities as the scorer reads them.
func (f *factEntities) int64s() []int64 {
	out := make([]int64, len(f.ids))
	for i, id := range f.ids {
		out[i] = int64(id)
	}
	return out
}

// An entityGraph reads how often two entities appear together, which is one
// term of the score, and keeps what it read for the rest of the call. One name
// in several facts therefore costs one read for each candidate and each entity
// beside it.
type entityGraph struct {
	tx store.WriteTx

	// degree is how many entities an entity has appeared beside, and together
	// holds that degree for each entity that a candidate has appeared beside.
	// asked holds the pairs that were read, so a pair that never appeared
	// together is not read again.
	degree   map[store.EntityID]int64
	together map[store.EntityID]map[int64]int64
	asked    map[store.EntityID]map[store.EntityID]bool
}

// withCoOccurrence returns the candidates with the counts that the score needs
// of each one. It reads nothing when the fact names no entity yet, because the
// term is then zero for every candidate.
func (g *entityGraph) withCoOccurrence(ctx context.Context, candidates []resolve.Candidate, beside []store.EntityID) ([]resolve.Candidate, error) {
	if len(candidates) == 0 || len(beside) == 0 {
		return candidates, nil
	}
	out := make([]resolve.Candidate, len(candidates))
	copy(out, candidates)
	for i := range out {
		held, err := g.coOccurrencesWith(ctx, store.EntityID(out[i].ID), beside)
		if err != nil {
			return nil, err
		}
		out[i].Beside = held
	}
	return out, nil
}

// coOccurrencesWith returns, for each entity of beside that the candidate has
// appeared with, the degree of that entity.
func (g *entityGraph) coOccurrencesWith(ctx context.Context, candidate store.EntityID, beside []store.EntityID) (map[int64]int64, error) {
	if g.asked == nil {
		g.degree = make(map[store.EntityID]int64)
		g.together = make(map[store.EntityID]map[int64]int64)
		g.asked = make(map[store.EntityID]map[store.EntityID]bool)
	}
	asked := g.asked[candidate]
	if asked == nil {
		asked = make(map[store.EntityID]bool, len(beside))
		g.asked[candidate] = asked
	}
	var unread []store.EntityID
	for _, id := range beside {
		if !asked[id] {
			asked[id] = true
			unread = append(unread, id)
		}
	}
	if len(unread) == 0 {
		return g.together[candidate], nil
	}
	if err := g.readDegrees(ctx, unread); err != nil {
		return nil, err
	}
	pairs, err := g.tx.CoOccurrences(ctx, candidate, unread)
	if err != nil {
		return nil, err
	}
	for other, count := range pairs {
		if count <= 0 {
			continue
		}
		if g.together[candidate] == nil {
			g.together[candidate] = make(map[int64]int64)
		}
		g.together[candidate][int64(other)] = g.degree[other]
	}
	return g.together[candidate], nil
}

// readDegrees reads the degree of each entity the call has not read yet.
func (g *entityGraph) readDegrees(ctx context.Context, ids []store.EntityID) error {
	var unread []store.EntityID
	for _, id := range ids {
		if _, ok := g.degree[id]; !ok {
			unread = append(unread, id)
		}
	}
	if len(unread) == 0 {
		return nil
	}
	found, err := g.tx.Degrees(ctx, unread)
	if err != nil {
		return err
	}
	for _, id := range unread {
		g.degree[id] = found[id]
	}
	return nil
}

// cleanNames returns the names of each fact, trimmed and with each name one
// time for that fact, and the normalized name of every one of them, each one
// time for the call. A name that is nothing but whitespace is not a name.
func cleanNames(held [][]string) ([][]string, []string) {
	out := make([][]string, len(held))
	var keys []string
	seen := make(map[string]bool)
	for i, names := range held {
		taken := make(map[string]bool, len(names))
		for _, name := range names {
			name = strings.TrimSpace(name)
			key := resolve.Key(name)
			if key == "" || taken[key] {
				continue
			}
			taken[key] = true
			out[i] = append(out[i], name)
			if !seen[key] {
				seen[key] = true
				keys = append(keys, key)
			}
		}
	}
	return out, keys
}

// distinctEntities returns the entities given, each one time and in the order
// it first appeared.
func distinctEntities(held []store.EntityID) []store.EntityID {
	if len(held) == 0 {
		return nil
	}
	seen := make(map[store.EntityID]bool, len(held))
	out := make([]store.EntityID, 0, len(held))
	for _, id := range held {
		if seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

// entityRefsOf returns what each fact of a call refers to. A label names an
// entity that its key qualifies, so two vocabularies that hold one value stay
// apart.
func entityRefsOf(found []modelmessages.Fact) []EntityRefs {
	out := make([]EntityRefs, len(found))
	for i, f := range found {
		labels := make([]string, len(f.Labels))
		for j, l := range f.Labels {
			labels[j] = l.EntityName()
		}
		out[i] = EntityRefs{Names: f.Entities, Labels: labels}
	}
	return out
}
