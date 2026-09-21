package mnemonic

import (
	"context"
	"errors"
	"testing"

	"github.com/partite-ai/mnemonic/store"
)

// A planStore keeps what the planner asks the store to pack.
type planStore struct {
	fakeStore
	sys *planSystemTx
}

func (s *planStore) Write(ctx context.Context, _ store.Partition, fn func(context.Context, store.WriteTx) error) error {
	return fn(ctx, s.sys)
}

// A planSystemTx reports that it wrote planned batches, or fails with err.
type planSystemTx struct {
	store.WriteTx

	planned int
	err     error

	extraction []store.ExtractionPlan
	scopes     [][]store.Scope
	merges     int
}

func (f *planSystemTx) PlanExtraction(_ context.Context, p store.ExtractionPlan, scopes []store.Scope) (int, error) {
	f.extraction = append(f.extraction, p)
	f.scopes = append(f.scopes, scopes)
	return f.planned, f.err
}

func (f *planSystemTx) PlanMerges(_ context.Context, _ []store.Scope) (int, error) {
	f.merges++
	return 0, nil
}

var errPlan = errors.New("the pending set cannot be read")

// A planning run asks the store to pack with the budget of a batch, and asks it
// to pack the conflicts that are ready in the same transaction.
func TestPlanningPacksWithTheBudgetOfABatch(t *testing.T) {
	sys := &planSystemTx{planned: 3}
	e := newEngine(t, &planStore{fakeStore: fakeStore{tx: &fakeTx{}}, sys: sys},
		WithExtractionBatch(ExtractionBatch{Chunks: 7, Tokens: 900}))

	if err := e.planExtraction(t.Context(), "tenant", nil); err != nil {
		t.Fatalf("planExtraction() = %v", err)
	}
	want := store.ExtractionPlan{Chunks: 7, Tokens: 900}
	if len(sys.extraction) != 1 || sys.extraction[0] != want {
		t.Errorf("the store was asked to pack %+v, want %+v", sys.extraction, want)
	}
	if sys.merges != 1 {
		t.Errorf("the store was asked to pack merges %d times, want one", sys.merges)
	}

	sys.err = errPlan
	if err := e.planExtraction(t.Context(), "tenant", nil); !errors.Is(err, errPlan) {
		t.Errorf("planExtraction() = %v, want the error of the store", err)
	}
}
