package extract

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/partite-ai/mnemonic/internal/extract/modelmessages"
	"github.com/partite-ai/mnemonic/provider/model"
	"github.com/partite-ai/mnemonic/store"
)

// MergeFacts reads the facts of one boundary and returns the write that marks
// the ones another fact of that boundary replaces.
//
// An extraction call reads a chunk beside the chunks before it, so a later turn
// can add a detail to a claim that an earlier turn already produced. Both calls
// write a fact. This keeps the fuller one and marks the other one merged, which
// takes it out of every arm of a recall and leaves the row where it is.
//
// The write marks the facts and takes the conflicts out of their set, so the
// two commit together. It returns [ErrNoModel] when the engine has no model,
// and the refusal of a model that will not read the boundary as it came back.
//
// A boundary of a scope that is not enabled makes no call and writes nothing.
// Its conflicts return to their set when the job goes, and they wait there
// until the scope is enabled again.
func (e *Engine) MergeFacts(ctx context.Context, p store.Partition, boundary Boundary) (Written, error) {
	if e.cfg.Models == nil {
		return Written{}, ErrNoModel
	}
	if len(boundary.Conflicts) == 0 {
		return Written{Write: writeNothing}, nil
	}

	// What this unit of work did.
	run := &store.ExtractionRun{
		Kind:    store.RunMerge,
		Started: time.Now(),
		ExtractionCounts: store.ExtractionCounts{
			Scopes:    1,
			Conflicts: len(boundary.Conflicts),
		},
	}
	out := Written{Run: run}

	// Each conflict names a fact and the chunk it drew on. The facts of that
	// chunk are the claims the call over it wrote, and the named fact is the
	// second version of one of them.
	chunks := make([]store.ChunkID, 0, len(boundary.Conflicts))
	named := make([]store.FactID, 0, len(boundary.Conflicts))
	for _, c := range boundary.Conflicts {
		chunks = append(chunks, c.Chunk)
		named = append(named, c.Fact)
	}

	var facts []store.Fact
	var asked string
	off := false
	err := e.cfg.Store.Read(ctx, p, func(ctx context.Context, tx store.ReadTx) error {
		held, err := tx.Scope(ctx, boundary.Scope)
		asked = held.ExtractionModel
		switch {
		case errors.Is(err, store.ErrNotFound):
			// The scope was removed while the work waited, and its facts
			// hold no scope, so no fact below is compared.
		case err != nil:
			return err
		case !held.ExtractionEnabled:
			off = true
			return nil
		}
		of, err := tx.FactsOfChunks(ctx, chunks)
		if err != nil {
			return err
		}
		by, err := tx.Facts(ctx, named)
		if err != nil {
			return err
		}
		facts = factsToCompare(of, by, boundary.Scope)
		return nil
	})
	if err != nil {
		return out, fmt.Errorf("read the facts of a boundary: %w", err)
	}
	if off {
		return Written{Write: writeNothing}, nil
	}
	run.Facts = len(facts)

	// A merge compares the facts of one scope, so it runs on the model that
	// scope asked for.
	m, err := e.modelFor(ctx, p, asked)
	if err != nil {
		return out, err
	}
	e = e.withModel(m)

	found, used, err := e.sendGroupMergeRequest(ctx, facts)
	run.Calls++
	run.Input += used.Input
	run.Cached += used.Cached
	run.Output += used.Output
	if err != nil {
		return out, err
	}
	run.Merged = len(found)
	out.Write = func(ctx context.Context, tx store.WriteTx) error {
		if len(found) > 0 {
			if err := tx.MarkMerged(ctx, found); err != nil {
				return err
			}
		}
		return tx.RemoveConflicts(ctx, boundary.Conflicts)
	}
	return out, nil
}

// factsToCompare returns the facts that one merge call compares: the active
// facts of the chunks that a batch drew on, and the facts that the batch wrote
// from them, each one time and of one scope.
//
// A fact that another fact replaced already is left out, and so is a fact of
// another scope: each scope reads a chunk with instructions of its own, so its
// facts say what that scope attends to and a fact of another scope replaces
// none of them.
func factsToCompare(of, by []store.Fact, scope store.ScopeID) []store.Fact {
	seen := make(map[store.FactID]bool, len(of)+len(by))
	out := make([]store.Fact, 0, len(of)+len(by))
	for _, set := range [][]store.Fact{of, by} {
		for _, f := range set {
			if f.Scope != scope || f.State != store.FactActive || seen[f.ID] {
				continue
			}
			seen[f.ID] = true
			out = append(out, f)
		}
	}
	return out
}

// sendGroupMergeRequest sends the request over the facts of one scope, and
// returns the facts that another fact of the group replaces, each with the fact
// that replaces it.
func (e *Engine) sendGroupMergeRequest(ctx context.Context, facts []store.Fact) ([]store.FactMerge, model.Usage, error) {
	if len(facts) < 2 {
		// One fact has nothing to be replaced by.
		return nil, model.Usage{}, nil
	}
	req := modelmessages.MergeRequest{
		Instructions: factMergeInstructions,
		Facts:        make([]modelmessages.MergeFact, len(facts)),
	}
	byKey := make(map[string]store.FactID, len(facts))
	for i, f := range facts {
		key := factKey(i)
		byKey[key] = f.ID
		req.Facts[i] = modelmessages.MergeFact{
			Key:      key,
			Text:     f.Text,
			Observed: f.ObservedAt,
		}
	}
	res, used, err := e.askMerge(ctx, req)
	if err != nil {
		return nil, used, err
	}
	return factMergesOf(res.Merged, byKey), used, nil
}

// factKey names one fact of a merge call.
func factKey(at int) string { return "f" + strconv.Itoa(at+1) }

// factMergesOf returns the facts of one call to mark merged, each with the fact
// that replaces it and the reason the call gave.
//
// Each answer names the fact that replaces it, and that fact can itself be
// replaced: a chain is correct, because the end of it is a fact that is kept.
// An answer that names a fact of no other call, or one that runs in a circle,
// would take a claim away and put nothing in its place, so it is dropped.
//
// The first answer for a fact is the one that counts. A model that names two
// replacements for one fact has stated its answer twice, and the second is not
// a further claim to act on.
func factMergesOf(merged []modelmessages.Merged, byKey map[string]store.FactID) []store.FactMerge {
	into := make(map[string]string, len(merged))
	reason := make(map[string]string, len(merged))
	order := make([]string, 0, len(merged))
	for _, m := range merged {
		if _, ok := byKey[m.Fact]; !ok {
			continue
		}
		if _, ok := byKey[m.Into]; !ok {
			continue
		}
		if _, seen := into[m.Fact]; seen {
			continue
		}
		into[m.Fact], reason[m.Fact] = m.Into, m.Reason
		order = append(order, m.Fact)
	}

	out := make([]store.FactMerge, 0, len(order))
	for _, key := range order {
		if replacementChainEnds(key, into) {
			out = append(out, store.FactMerge{
				Fact:   byKey[key],
				Into:   byKey[into[key]],
				Reason: reason[key],
			})
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// replacementChainEnds reports whether the chain of replacements that starts at
// one fact reaches a fact that nothing replaces.
func replacementChainEnds(key string, into map[string]string) bool {
	seen := map[string]bool{key: true}
	for {
		next, ok := into[key]
		if !ok {
			return true
		}
		if seen[next] {
			return false
		}
		seen[next] = true
		key = next
	}
}
