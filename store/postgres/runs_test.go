package postgres

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mnemonic"
)

func TestAPassRecordsWhatItDid(t *testing.T) {
	s := withFacts(t, []factOut{
		{Text: "Bob moved to Lisbon", Class: "world"},
		{Text: "Bob works at Figma", Class: "world"},
	})
	c := &fakeModel{answer: createEach}
	e := consolidating(t, s, mnemonic.WithConsolidationModel(c))

	got, err := e.Consolidate(t.Context(), "tenant")
	if err != nil {
		t.Fatalf("Consolidate() = %v", err)
	}
	if got.Created != 2 || got.Scopes != 1 {
		t.Fatalf("Consolidate() = %+v, want the two observations of one scope", got)
	}

	runs, err := e.ConsolidationRuns(t.Context(), "tenant", mnemonic.RunSearch{})
	if err != nil {
		t.Fatalf("ConsolidationRuns() = %v", err)
	}
	if len(runs.Records) != 1 {
		t.Fatalf("%d runs, want the one pass that ran", len(runs.Records))
	}
	run := runs.Records[0]
	if run.Scope == 0 || run.Started.IsZero() || run.Finished.Before(run.Started) {
		t.Errorf("the run reads %+v, want the scope it read and when it ran", run)
	}
	if run.Error != "" {
		t.Errorf("the run reports %q, want no error", run.Error)
	}
	// What the call returned is what the pass recorded.
	if run.Created != got.Created || run.Facts != got.Facts || run.Calls != got.Calls {
		t.Errorf("the run reads %+v, want what the call returned: %+v", run, got)
	}
	if run.Calls == 0 {
		t.Error("the run counts no calls, want the ones the pass made")
	}
	if n, err := e.CountConsolidationRuns(t.Context(), "tenant", mnemonic.RunSearch{}); err != nil || n != 1 {
		t.Errorf("CountConsolidationRuns() = %d, %v, want the one pass", n, err)
	}
	// The filter reads the passes of one scope.
	if n, err := e.CountConsolidationRuns(t.Context(), "tenant", mnemonic.RunSearch{
		Scope: optional.Of(mnemonic.ScopeID(999)),
	}); err != nil || n != 0 {
		t.Errorf("CountConsolidationRuns() = %d, %v, want none for a scope that ran nothing", n, err)
	}
}

func TestAPassThatStoppedRecordsWhyItStopped(t *testing.T) {
	s := withFacts(t, []factOut{
		{Text: "Bob moved to Lisbon", Class: "world"},
	})
	// A model that fails every call, which stops the pass.
	c := &fakeModel{answer: func(*ask) (any, error) {
		return nil, errors.New("the model is down")
	}}
	e := consolidating(t, s, mnemonic.WithConsolidationModel(c))
	got, err := e.Consolidate(t.Context(), "tenant")
	// The pass records the reason and the call reports it: a caller that reads
	// the error alone would otherwise take a pass that did nothing for a pass
	// with nothing to do.
	if !errors.Is(err, mnemonic.ErrPassFailed) {
		t.Fatalf("Consolidate() = %v, want ErrPassFailed", err)
	}
	if !strings.Contains(err.Error(), "down") {
		t.Errorf("Consolidate() = %v, want why the pass stopped", err)
	}
	if got == nil {
		t.Fatal("Consolidate() returned no result beside the error")
	}
	if got.Scopes != 1 {
		t.Errorf("the result covers %d scopes, want the one that ran", got.Scopes)
	}

	runs, err := e.ConsolidationRuns(t.Context(), "tenant", mnemonic.RunSearch{})
	if err != nil {
		t.Fatalf("ConsolidationRuns() = %v", err)
	}
	if len(runs.Records) != 1 {
		t.Fatalf("%d runs, want the pass that stopped", len(runs.Records))
	}
	if !strings.Contains(runs.Records[0].Error, "down") {
		t.Errorf("the run reports %q, want why the pass stopped", runs.Records[0].Error)
	}
}

func TestABatchRecordsWhatItRead(t *testing.T) {
	s := open(t)
	x := &reader{}
	e, q, ingest := batching(t, s, x)
	for i, text := range []string{"one.", "two."} {
		ingest(mnemonic.DocumentInput{Conversation: "chat", Sequence: int64(i + 1)}, text)
	}
	if got := extracted(t, e, q); got != 1 {
		t.Fatalf("%d pieces of extraction work, want the one batch", got)
	}

	runs, err := e.ExtractionRuns(t.Context(), "tenant", mnemonic.RunSearch{})
	if err != nil {
		t.Fatalf("ExtractionRuns() = %v", err)
	}
	if len(runs.Records) != 1 {
		t.Fatalf("%d runs, want the one batch that ran", len(runs.Records))
	}
	run := runs.Records[0]
	if run.Kind != mnemonic.RunBatch {
		t.Errorf("the run is of kind %q, want a batch", run.Kind)
	}
	if run.Chunks != 2 || run.Scopes != 1 || run.Calls != 1 {
		t.Errorf("the run reads %+v, want the two chunks of one scope in one call", run)
	}
	if run.Facts == 0 || run.Rows == 0 {
		t.Errorf("the run reads %+v, want the facts it wrote", run)
	}
	if run.Started.IsZero() || run.Finished.Before(run.Started) {
		t.Errorf("the run ran from %v to %v", run.Started, run.Finished)
	}
	if n, err := e.CountExtractionRuns(t.Context(), "tenant", mnemonic.RunSearch{
		Kind: optional.Of(mnemonic.RunMerge),
	}); err != nil || n != 0 {
		t.Errorf("CountExtractionRuns() = %d, %v, want no merge", n, err)
	}
}

// A refused batch still records its run: the one call it made, and the reason
// the work failed.
func TestARefusedBatchRecordsTheCallAndTheReason(t *testing.T) {
	s := open(t)
	x := &picky{most: 1}
	e, q, ingest := batchingUnder(t, s, x,
		func(context.Context, mnemonic.WorkFailure) mnemonic.WorkAction {
			return mnemonic.AbandonWork()
		})
	for i, text := range []string{"one.", "two."} {
		ingest(mnemonic.DocumentInput{Conversation: "chat", Sequence: int64(i + 1)}, text)
	}
	if got := extracted(t, e, q); got != 1 {
		t.Fatalf("%d pieces of extraction work, want the one batch", got)
	}

	runs, err := e.ExtractionRuns(t.Context(), "tenant", mnemonic.RunSearch{})
	if err != nil {
		t.Fatalf("ExtractionRuns() = %v", err)
	}
	if len(runs.Records) != 1 {
		t.Fatalf("%d runs, want the one unit of work", len(runs.Records))
	}
	if got := runs.Records[0].Calls; got != 1 {
		t.Errorf("the run counts %d calls, want the one call that was refused", got)
	}
	if runs.Records[0].Error == "" {
		t.Errorf("the run records no error, want the refusal")
	}
	if got := runs.Records[0].Facts; got != 0 {
		t.Errorf("the run counts %d facts, want none", got)
	}
}

// A pass that stopped does not hide what the other passes of the call did. The
// error names the scope that stopped, and the result holds the work that the
// scopes that finished committed.
func TestAPassThatStoppedDoesNotHideWhatTheOthersDid(t *testing.T) {
	s := open(t, WithCommonTerms(1))
	e := newEngine(t, s)
	if _, err := e.CreateScope(t.Context(), "tenant", mnemonic.ScopeCreateInput{
		Key: "user", Name: "The user",
		ConsolidationInstructions: "this is the scope the model will not read",
	}); err != nil {
		t.Fatalf("CreateScope() = %v", err)
	}
	// The document carries the tag of that scope, so its facts land in the
	// user scope and in the global scope, and each scope runs a pass.
	runExtraction(t, s, extracting(
		factOut{Text: "Bob moved to Lisbon", Class: "world"},
	), mnemonic.DocumentInput{
		Time: time.Now(),
		Tags: []mnemonic.Tag{{Key: "user", Value: "bob"}},
	}, "a turn of the conversation")

	c := &fakeModel{answer: func(a *ask) (any, error) {
		if strings.Contains(a.Input, "will not read") {
			return nil, errors.New("the model is down")
		}
		return createEach(a)
	}}
	e2 := consolidating(t, s, mnemonic.WithConsolidationModel(c))
	got, err := e2.Consolidate(t.Context(), "tenant")
	if !errors.Is(err, mnemonic.ErrPassFailed) {
		t.Fatalf("Consolidate() = %v, want ErrPassFailed", err)
	}
	if got.Scopes != 2 {
		t.Fatalf("the result covers %d scopes, want both passes", got.Scopes)
	}
	// The scope that finished wrote its observation, and the count of it comes
	// back beside the error.
	if got.Created != 1 {
		t.Errorf("Consolidate() = %+v, want the observation the other pass opened", got)
	}
	if texts := observations(t, s); len(texts) != 1 {
		t.Errorf("the store holds %v, want the one observation", texts)
	}
}
