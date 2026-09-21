package consolidate

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/partite-ai/mnemonic/internal/consolidate/modelmessages"
	"github.com/partite-ai/mnemonic/internal/tokens"
	"github.com/partite-ai/mnemonic/provider"
	"github.com/partite-ai/mnemonic/store"
	"github.com/partite-ai/mnemonic/trace"
)

// finishObservationActions performs the final operations of a wave: splits observations that
// have grown too large, checks for duplicates of newly created observations, embeds newly
// created observations, and determines what facts failed to consolidate.
//
// It returns the actions as they now stand, the facts an observation took,
// which leave the pending set, and the facts a split left under nothing, which
// go back to it.
func (e *Engine) finishObservationActions(ctx context.Context, p store.Partition, sc store.Scope, g claimGroup, out Result, actions observationActionSet, read []store.Fact) (Result, observationActionSet, []store.FactID, []store.FactID, error) {
	ctx, done := trace.Start(ctx, "finish what the wave came to")
	defer done()

	at := time.Now()
	got, restore, err := e.splitObservationActions(ctx, p, sc, &actions)
	out.add(got)
	out.SplitTime += time.Since(at)
	if err != nil {
		return out, nil, nil, nil, err
	}

	at = time.Now()
	err = e.embedObservationActions(ctx, p, actions)
	out.EmbedTime += time.Since(at)
	if err != nil {
		return out, nil, nil, nil, err
	}

	got, err = e.mergeDuplicateObservationActions(ctx, p, sc, g, &actions)
	out.add(got)
	if err != nil {
		return out, nil, nil, nil, err
	}

	at = time.Now()
	err = e.embedObservationActions(ctx, p, actions)
	out.EmbedTime += time.Since(at)
	if err != nil {
		return out, nil, nil, nil, err
	}

	for _, a := range actions {
		switch a.kind {
		case observationActionKindCreateObservation:
			out.Created++
		case observationActionKindChangeObservation:
			out.Updated++
		case observationActionKindDeleteObservation:
			out.Deleted++
		}
	}
	consolidated := actions.processedFacts(read)
	out.Facts += len(consolidated)
	trace.Add(ctx, "actions", len(actions))
	return out, actions, consolidated, restore, nil
}

// writeObservations writes all observation updates, in one transaction: the
// observations its actions create, change and delete, and the state of the facts it
// read.
func (e *Engine) writeObservations(ctx context.Context, p store.Partition, sc store.Scope, g claimGroup, actions observationActionSet, consolidated, pending []store.FactID) error {
	if len(actions) == 0 && len(consolidated) == 0 && len(pending) == 0 {
		return nil
	}
	err := e.store.Write(ctx, p, func(ctx context.Context, tx store.WriteTx) error {
		var ends []store.ObservationID
		for _, a := range actions {
			if a.kind == observationActionKindDeleteObservation {
				ends = append(ends, a.on)
			}
		}
		if len(ends) > 0 {
			if err := tx.DeleteObservations(ctx, ends); err != nil {
				return err
			}
		}
		for _, a := range actions {
			if a.kind != observationActionKindChangeObservation {
				continue
			}
			if err := tx.UpdateObservation(ctx, store.ObservationUpdate{
				ID: a.on, Text: a.text, AddFacts: a.facts, Period: a.period,
				Tokens: a.tokens, Embeddings: embeddingsToWrite(a.embedding, a.extraEmbeddings),
			}); err != nil {
				return err
			}
		}
		for _, a := range actions {
			if a.kind != observationActionKindCreateObservation {
				continue
			}
			if _, err := tx.CreateObservation(ctx, store.ObservationCreate{
				Scope: sc.ID, ScopeTag: g.tag, Class: g.class,
				Topic: a.topic, Text: a.text, Facts: a.facts, Period: a.period,
				Tokens: a.tokens, Embeddings: embeddingsToWrite(a.embedding, a.extraEmbeddings),
			}); err != nil {
				return err
			}
		}
		if err := tx.MarkConsolidated(ctx, consolidated); err != nil {
			return err
		}
		return tx.MarkPending(ctx, pending)
	})
	if err != nil {
		return fmt.Errorf("write wave observations: %w", err)
	}
	return nil
}

// grewPastBudget reports whether an observation that came to was tokens and
// comes to now tokens has grown past a multiple of the budget, which is what
// asks whether it can be split.
//
// Crossing a multiple is the question, so an observation is asked one time for
// each budget it grows by. Nothing about the question is stored: what the
// observation came to before the wave and what it comes to after are the whole
// of it.
func grewPastBudget(was, now, budget int) bool {
	return now/budget > was/budget
}

// splitObservationActions checks if any observations created or updated by this wave have grown
// large, and if so, asks the model if they should be split.
//
// It returns the facts that the parts of a split did not take. The parts
// replace the observation, so those facts are under nothing once the split is
// written, and the caller returns them to the pending set in the same commit.
func (e *Engine) splitObservationActions(ctx context.Context, p store.Partition, sc store.Scope, actions *observationActionSet) (Result, []store.FactID, error) {
	var out Result
	var restore []store.FactID
	if e.splitBudget <= 0 {
		return out, nil, nil
	}
	// An observation is asked one time for each budget it grows by. Crossing a
	// multiple of the budget is what asks, so nothing about the question is
	// stored: what the observation came to before the wave and what it comes to
	// after are the whole of it.
	var splitCandidateIndexes []int
	for i, a := range actions.iter() {
		if a.kind == observationActionKindDeleteObservation {
			continue
		}
		if !grewPastBudget(a.previousTokens, a.tokens, e.splitBudget) {
			continue
		}
		splitCandidateIndexes = append(splitCandidateIndexes, i)
	}
	if len(splitCandidateIndexes) == 0 {
		return out, restore, nil
	}
	ctx, done := trace.Start(ctx, "split what has grown")
	defer done()
	trace.Add(ctx, "splitCandidates", len(splitCandidateIndexes))

	// What an observation of the store holds, for the actions that change one.
	var loadObservationIDs []store.ObservationID
	for _, i := range splitCandidateIndexes {
		if actions.at(i).kind == observationActionKindChangeObservation {
			loadObservationIDs = append(loadObservationIDs, actions.at(i).on)
		}
	}
	existingObservations := make(map[store.ObservationID]store.Observation, len(loadObservationIDs))
	if len(loadObservationIDs) > 0 {
		var rows []store.Observation
		err := e.store.Read(ctx, p, func(ctx context.Context, tx store.ReadTx) error {
			var err error
			rows, err = tx.Observations(ctx, loadObservationIDs)
			return err
		})
		if err != nil {
			return out, restore, fmt.Errorf("read the observations a wave makes longer: %w", err)
		}
		for _, o := range rows {
			existingObservations[o.ID] = o
		}
	}

	var mu sync.Mutex
	var failed error
	var running sync.WaitGroup
	calls := make(chan struct{}, e.callWidth())
	made := make([]observationActionSet, len(splitCandidateIndexes))
	left := make([][]store.FactID, len(splitCandidateIndexes))
	for at, splitCandidateIndex := range splitCandidateIndexes {
		a := actions.at(splitCandidateIndex)
		topic, facts := a.topic, a.facts
		if a.kind == observationActionKindChangeObservation {
			o, ok := existingObservations[a.on]
			if !ok {
				continue
			}
			topic, facts = o.Topic, unionFacts(o.Facts, a.facts)
		}
		if len(facts) < 2 {
			continue
		}
		calls <- struct{}{}
		running.Add(1)
		go func(at int, topic, text string, facts []store.FactID) {
			defer running.Done()
			defer func() { <-calls }()
			got, parts, orphans, err := e.splitOneAction(ctx, p, sc, topic, text, facts)
			mu.Lock()
			defer mu.Unlock()
			out.add(got)
			made[at] = parts
			left[at] = orphans
			if err != nil {
				failed = errors.Join(failed, err)
			}
		}(at, topic, a.text, facts)
	}
	running.Wait()
	if failed != nil {
		return out, restore, failed
	}

	drop := make(map[int]bool)
	var opened observationActionSet
	for at, parts := range made {
		splitCandidateIndex := splitCandidateIndexes[at]
		if len(parts) < 2 {
			// The observation is one thing. It is asked again when it grows
			// past the next multiple of the budget.
			continue
		}
		drop[splitCandidateIndex] = true
		if actions.at(splitCandidateIndex).kind == observationActionKindChangeObservation {
			opened = append(opened, observationAction{kind: observationActionKindDeleteObservation, on: actions.at(splitCandidateIndex).on})
		}
		opened = append(opened, parts...)
		restore = append(restore, left[at]...)
		out.Split++
	}
	if len(opened) == 0 {
		return out, restore, nil
	}
	actions.dropActions(drop)
	(*actions) = append(*actions, opened...)
	return out, restore, nil
}

// splitOneAction asks whether one observation the wave writes is more than one
// thing, and returns the observations it is. It returns fewer than two when the
// observation is one thing.
func (e *Engine) splitOneAction(ctx context.Context, p store.Partition, sc store.Scope, topic, text string, ids []store.FactID) (Result, observationActionSet, []store.FactID, error) {
	var out Result
	var facts []store.Fact
	err := e.store.Read(ctx, p, func(ctx context.Context, tx store.ReadTx) error {
		var err error
		facts, err = tx.Facts(ctx, ids)
		return err
	})
	if err != nil {
		return out, nil, nil, fmt.Errorf("read what an observation holds: %w", err)
	}
	if len(facts) < 2 {
		return out, nil, nil, nil
	}

	req := modelmessages.SplitRequest{
		Instructions: splitInstructions,
		Guidance:     sc.ConsolidationInstructions,
		Observation:  modelmessages.Observation{Topic: topic, Text: text},
	}
	keys := make(map[string]store.Fact, len(facts))
	for i, f := range facts {
		key := existingFactKey(i)
		keys[key] = f
		req.Facts = append(req.Facts, factForRequest(key, f))
		req.Observation.Facts = append(req.Observation.Facts, key)
	}
	got, err := e.askSplit(ctx, req)
	out.Calls++
	out.Input, out.Cached, out.Output = got.Usage.Input, got.Usage.Cached, got.Usage.Output
	if err != nil {
		if provider.Refused(err) {
			// The model will not read this observation. It stays as it is,
			// which is what a model that read it and found one thing answers.
			// A refusal stands however many times the pass runs, so an error
			// here would hold up every scope the pass covers.
			return out, nil, nil, nil
		}
		return out, nil, nil, fmt.Errorf("split an observation that has grown: %w", err)
	}
	if !got.Split {
		return out, nil, nil, nil
	}

	periods := make(factPeriods, len(facts))
	for _, f := range facts {
		periods[f.ID] = f.Period
	}
	var made observationActionSet
	for _, n := range got.Observations {
		var under []store.FactID
		for _, key := range n.Facts {
			if f, ok := keys[key]; ok {
				under = unionFacts(under, []store.FactID{f.ID})
			}
		}
		if len(under) == 0 {
			continue
		}
		tokens := tokens.Estimate(n.Text)
		made = append(made, observationAction{
			kind: observationActionKindCreateObservation, topic: n.Topic, text: n.Text,
			facts: under, period: periods.cover(under),
			tokens: tokens,
		})
	}
	if len(made) < 2 {
		return out, nil, nil, nil
	}
	// The parts replace the observation, so a fact that no part names is under
	// nothing once the split is written. Those facts go back to the pending
	// set, and a later batch of the same pass reads them beside the parts.
	took := make(map[store.FactID]bool, len(facts))
	for _, a := range made {
		for _, id := range a.facts {
			took[id] = true
		}
	}
	var orphans []store.FactID
	for _, f := range facts {
		if !took[f.ID] {
			orphans = append(orphans, f.ID)
		}
	}
	out.Restored += len(orphans)
	return out, made, orphans, nil
}

// mergeDuplicateObservationActions checks every observation to be created for
// near-duplicates in the store.
func (e *Engine) mergeDuplicateObservationActions(ctx context.Context, p store.Partition, sc store.Scope, g claimGroup, actions *observationActionSet) (Result, error) {
	var out Result
	ctx, done := trace.Start(ctx, "fold the near duplicates")
	defer done()

	// Where the wave already acts on an observation of the store.
	updatedThisWave := make(map[store.ObservationID]int)
	for i, a := range *actions {
		if a.on != 0 {
			updatedThisWave[a.on] = i
		}
	}

	drop := make(map[int]bool)
	for i, action := range actions.iter() {
		if action.kind != observationActionKindCreateObservation {
			continue
		}
		embedding := action.embedding
		if len(embedding.Vector) == 0 {
			continue
		}
		near, err := e.nearStored(ctx, p, g, embedding)
		if err != nil {
			return out, err
		}
		if near == nil {
			continue
		}
		editActionIdx, wasEdited := updatedThisWave[near.ID]
		existingText := near.Text
		if wasEdited {
			if actions.at(editActionIdx).kind == observationActionKindDeleteObservation {
				continue
			}
			existingText = actions.at(editActionIdx).text
		}

		var plan writePlan
		merge, err := e.sendMergeRequest(ctx, existingText, action.text, &plan)
		out.Calls += plan.calls
		out.Input += merge.Usage.Input
		out.Cached += merge.Usage.Cached
		out.Output += merge.Usage.Output
		if err != nil {
			if provider.Refused(err) {
				// The model will not compare these two. They stay two
				// observations, which is what a comparison that found them
				// different answers, and no fact is marked merged.
				continue
			}
			return out, err
		}
		if !merge.Merge {
			continue
		}
		// The observation that is already there takes the text and the facts,
		// and the one the wave was to open is never written. The text is new,
		// so the vector of the action goes and the embedding runs again.
		tokens := tokens.Estimate(merge.Text)
		if wasEdited {
			editAction := actions.at(editActionIdx)
			editAction.text = merge.Text
			editAction.facts = append(editAction.facts, action.facts...)
			editAction.period = editAction.period.Cover(action.period)
			editAction.tokens = tokens
			editAction.embedding, action.extraEmbeddings = store.Embedding{}, nil
			drop[i] = true
		} else {
			(*actions)[i] = observationAction{
				kind: observationActionKindChangeObservation, on: near.ID, text: merge.Text,
				facts: action.facts, period: near.Period.Cover(action.period),
				tokens: tokens, previousTokens: near.Tokens,
			}
			updatedThisWave[near.ID] = i
		}
		out.Merged++
	}
	if len(drop) == 0 {
		return out, nil
	}
	actions.dropActions(drop)
	return out, nil
}

// duplicateSimilarity is how near a new or rewritten observation must be to
// another one, in cosine similarity, for a second call to decide whether the
// two say one claim.
//
// A model writes a near duplicate even with the observation that matches in
// front of it. The threshold is high, so the second call runs for a pair that
// reads almost the same and for no other.
const duplicateSimilarity = 0.97

// duplicateDepth is how many near observations the check reads for one new or
// rewritten text.
const duplicateDepth = 3

// nearStored returns the observation already in the store that is nearest a
// text, when the two read almost the same.
func (e *Engine) nearStored(ctx context.Context, p store.Partition, g claimGroup, vector store.Embedding) (*store.Observation, error) {
	var out *store.Observation
	err := e.store.Read(ctx, p, func(ctx context.Context, tx store.ReadTx) error {
		found, _, err := tx.SearchEmbedding(ctx, store.RecallFilter{
			Types:         []store.RecordType{store.RecordObservation},
			Tags:          []store.TagMatch{store.MatchTag(g.tag.Key, g.tag.Value)},
			Class:         g.class,
			MinSimilarity: duplicateSimilarity,
		}, vector, duplicateDepth, store.GraphSeeds{})
		if err != nil || len(found) == 0 {
			return err
		}
		rows, err := tx.Observations(ctx, []store.ObservationID{store.ObservationID(found[0].Ref.ID)})
		if err != nil || len(rows) == 0 {
			return err
		}
		out = &rows[0]
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read the observation nearest a text: %w", err)
	}
	return out, nil
}

// sendMergeRequest asks whether two observations that read almost the same
// say one claim.
func (e *Engine) sendMergeRequest(ctx context.Context, a, b string, plan *writePlan) (modelmessages.Merge, error) {
	got, err := e.askMerge(ctx, modelmessages.MergeRequest{
		Instructions: mergeInstructions,
		A:            modelmessages.Observation{Key: "A", Text: a},
		B:            modelmessages.Observation{Key: "B", Text: b},
	})
	plan.calls++
	if err != nil {
		return got, fmt.Errorf("compare two observations that read the same: %w", err)
	}
	return got, nil
}
