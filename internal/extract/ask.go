package extract

import (
	"context"
	"fmt"

	"github.com/partite-ai/mnemonic/internal/extract/modelmessages"
	"github.com/partite-ai/mnemonic/provider/model"
)

// askFacts reads a batch of chunks into the facts they hold, and returns what
// the call cost.
//
// The answer arrives in the shape the schema states, and what a scope did not
// declare is dropped from it: a model that answers outside the schema writes no
// entity that the scope did not ask for.
func (e *Engine) askFacts(ctx context.Context, req modelmessages.Request) ([]modelmessages.Fact, model.Usage, error) {
	var a modelmessages.FactsAnswer
	used, err := e.cfg.Model.Ask(ctx, modelmessages.FactsMessage(req), &a)
	if err != nil {
		return nil, used, fmt.Errorf("read a chunk into facts: %w", err)
	}
	return a.ReadFacts(req.Labels), used, nil
}

// askMerge decides which facts of a boundary another fact of it replaces, and
// returns what the call cost.
func (e *Engine) askMerge(ctx context.Context, req modelmessages.MergeRequest) (modelmessages.MergeResponse, model.Usage, error) {
	var a modelmessages.MergeAnswer
	used, err := e.cfg.Model.Ask(ctx, modelmessages.MergeMessage(req), &a)
	if err != nil {
		return modelmessages.MergeResponse{}, used, fmt.Errorf("decide between the facts of a window: %w", err)
	}
	return a.Read(), used, nil
}
