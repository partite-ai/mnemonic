package consolidate

import (
	"context"

	"github.com/partite-ai/mnemonic/internal/consolidate/modelmessages"
	"github.com/partite-ai/mnemonic/provider/model"
)

// askConsolidation asks what each fact of a batch does to the observations it
// matched.
func (e *Engine) askConsolidation(ctx context.Context, req modelmessages.Request) (modelmessages.Response, error) {
	var a modelmessages.ConsolidationAnswer
	used, err := e.consolidator.Ask(ctx, modelmessages.ConsolidationMessage(req), &a)
	if err != nil {
		return modelmessages.Response{Usage: usageOf(used)}, err
	}
	out := a.Read()
	out.Usage = usageOf(used)
	return out, nil
}

// askSplit asks whether an observation that has grown holds more than one
// thing.
func (e *Engine) askSplit(ctx context.Context, req modelmessages.SplitRequest) (modelmessages.Split, error) {
	var a modelmessages.SplitAnswer
	used, err := e.consolidator.Ask(ctx, modelmessages.SplitMessage(req), &a)
	if err != nil {
		return modelmessages.Split{Usage: usageOf(used)}, err
	}
	out := a.Read()
	out.Usage = usageOf(used)
	return out, nil
}

// askMerge asks whether two observations that read almost the same say one
// thing.
func (e *Engine) askMerge(ctx context.Context, req modelmessages.MergeRequest) (modelmessages.Merge, error) {
	var a modelmessages.MergeAnswer
	used, err := e.consolidator.Ask(ctx, modelmessages.MergeMessage(req), &a)
	if err != nil {
		return modelmessages.Merge{Usage: usageOf(used)}, err
	}
	out := a.Read()
	out.Usage = usageOf(used)
	return out, nil
}

// usageOf turns what a call cost into what a pass counts.
func usageOf(u model.Usage) modelmessages.Usage {
	return modelmessages.Usage{Input: u.Input, Cached: u.Cached, Output: u.Output}
}
