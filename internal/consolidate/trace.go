package consolidate

import "github.com/partite-ai/mnemonic/store"

// The records of one consolidation call, each one beside the key the call read
// it under. A model answers in keys, so a trace that holds this and the answer
// states which record every action of that answer names.
type tracedRequest struct {
	Tag          string              `json:"tag"`
	Class        string              `json:"class"`
	Facts        []tracedFact        `json:"facts"`
	Observations []tracedObservation `json:"observations"`
}

// One fact of a call: the key, the fact it names, and the text the call read.
type tracedFact struct {
	Key  string       `json:"key"`
	ID   store.FactID `json:"id"`
	Text string       `json:"text"`
}

// One observation of a call. Facts holds the keys of the facts under it, in the
// form the call read them.
type tracedObservation struct {
	Key   string              `json:"key"`
	ID    store.ObservationID `json:"id"`
	Topic string              `json:"topic"`
	Text  string              `json:"text"`
	Facts []string            `json:"facts"`
}

// traceRequest returns what a batch put in front of a model.
func traceRequest(g claimGroup, b *batch) tracedRequest {
	out := tracedRequest{
		Tag:   g.tag.Key + "=" + g.tag.Value,
		Class: string(g.class),
	}
	for _, f := range b.req.Facts {
		out.Facts = append(out.Facts, tracedFact{
			Key: f.Key, ID: b.keys.facts[f.Key].ID, Text: f.Text,
		})
	}
	for _, o := range b.req.Observations {
		out.Observations = append(out.Observations, tracedObservation{
			Key: o.Key, ID: b.keys.observations[o.Key].id,
			Topic: o.Topic, Text: o.Text, Facts: o.Facts,
		})
	}
	return out
}
