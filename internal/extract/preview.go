package extract

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/partite-ai/mnemonic/internal/extract/modelmessages"
	"github.com/partite-ai/mnemonic/provider/model"
)

// Instructions is the part of the extraction prompt that mnemonic writes. It
// is the same text for every call.
//
// A tool that tries a prompt against real content reads it here, so that what
// it tries is what an ingest would send and not a copy of it.
func Instructions() string { return extractionInstructions }

// An Answer is one extraction call and what came back: what was sent, the
// answer as the service returned it, the facts read out of that answer, and
// what the call cost.
//
// Raw is there because the facts are what mnemonic kept, and a person reading
// a prompt against real content needs what the model wrote.
type Answer struct {
	Input string
	Raw   json.RawMessage

	// Claims is the inventory the model wrote before it wrote any fact, and
	// Facts what it made of that inventory.
	Claims []modelmessages.Claim
	Facts  []modelmessages.Fact

	Usage model.Usage
}

// AskFacts makes one extraction call over the request given and returns what
// it sent and what came back. It writes nothing to a store and queues no work.
//
// It is how a change to the prompt or to the schema is tried against real
// content: an ingest sends the same request over the same chunks, so what this
// returns is what an ingest would have written.
func AskFacts(ctx context.Context, m model.Model, req modelmessages.Request) (Answer, error) {
	if m == nil {
		return Answer{}, fmt.Errorf("extract: no model to ask")
	}
	if req.Instructions == "" {
		req.Instructions = Instructions()
	}
	ask := modelmessages.FactsMessage(req)
	out := Answer{Input: ask.Input}
	used, err := m.Ask(ctx, ask, &out.Raw)
	out.Usage = used
	if err != nil {
		return out, fmt.Errorf("read a batch of chunks into facts: %w", err)
	}
	var a modelmessages.FactsAnswer
	if err := json.Unmarshal(out.Raw, &a); err != nil {
		return out, fmt.Errorf("read the answer of an extraction call: %w", err)
	}
	out.Claims, out.Facts = a.ReadClaims(), a.ReadFacts(req.Labels)
	return out, nil
}
