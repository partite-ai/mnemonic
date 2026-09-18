// Package model is the model extension point of mnemonic.
//
// One interface serves every call mnemonic makes to a model. A call states what
// the model is told, what it reads, and the shape its answer must hold; the
// answer comes back in a value of the caller's own.
//
// A provider implements [Model]. What it does is the service: the request, the
// authentication, the retry, and the shape its own API asks a schema in. What
// each call means is mnemonic's, and none of it is here.
//
// [Provider] chooses which model runs a piece of work. Mnemonic states the
// partition, the usage type and the model id that the scope of the work holds,
// and the provider answers with a [Model]. An application that runs one model
// for everything supplies [SingleModel].
package model

import (
	"context"
	"errors"

	"github.com/partite-ai/mnemonic/provider/jsonschema"
)

// A Request is one call to a model.
type Request struct {
	// Instructions is what the model is told. It is the same text for every
	// call of one shape, which is what makes it the part a service caches.
	Instructions string

	// Input is what this call reads. It varies from call to call and follows
	// the instructions, so the stable text is the prefix.
	Input string

	// AnswerSchema is the shape the answer must hold. A provider holds the
	// model to it, so an answer that arrives holds the fields asked for and no
	// others.
	AnswerSchema Schema
}

// A Schema is the shape of an answer, and the name a service knows it by.
//
// The fields keep the order they were written in. A model that answers in a
// strict schema fills the fields in the order the schema states them, so a
// field written early is decided before the fields that follow it.
type Schema struct {
	// Name names the schema for a service that asks for one. It is the same for
	// every call of one shape.
	Name string

	// Fields are the properties of the answer, in order.
	Fields jsonschema.Object
}

// Usage is what one call cost, as the service reported it. A service that
// reports none leaves it zero.
type Usage struct {
	// Input is how many tokens the request came to and Cached how many of those
	// the service read from a cache. Output is how many tokens the answer came
	// to.
	Input  int
	Cached int
	Output int
}

// A Model answers a request in the shape the request asks for.
type Model interface {
	// Ask makes one call and reads the answer into into, which must be a
	// pointer to a value that the answer schema describes.
	//
	// It returns [ErrTruncated] where the answer stopped at the token limit,
	// wrapped in a refusal: what came back is not the whole answer, and asking
	// again for the same content gives the same result.
	//
	// A provider reports content that a model refused with
	// [github.com/partite-ai/mnemonic/provider.Refusal]. Every other error is a
	// fault that may pass.
	Ask(ctx context.Context, r *Request, into any) (Usage, error)
}

// A UsageType is what a model call is for. It names the layer of mnemonic that
// makes the call, and the two layers ask different things of a model, so an
// application can answer them with different models.
//
// It has no relation to [Usage], which is what one call cost.
type UsageType string

const (
	// UsageTypeExtraction reads a chunk into facts, and decides between the
	// facts of a window.
	UsageTypeExtraction UsageType = "extraction"

	// UsageTypeConsolidation folds facts into observations, splits an
	// observation that came to cover more than one topic, and merges two that
	// say one thing.
	UsageTypeConsolidation UsageType = "consolidation"
)

// A Selection is what mnemonic states when it asks a [Provider] for a model.
//
// The three fields are what an application needs to choose: which tenant the
// work is for, what the call is for, and what the scope of that work asked for.
// Nothing else about the call is here, because a provider answers before the
// call is built.
type Selection struct {
	// Partition is the key of the partition the work belongs to. It is what an
	// application reads to give one tenant a model of its own.
	Partition string

	// UsageType is what the call is for.
	UsageType UsageType

	// Model is the model id that the scope of the work holds. It is the text an
	// application wrote on that scope, and mnemonic gives it back unread. It is
	// empty for a scope that names none, and the provider then chooses.
	Model string
}

// A Provider returns the model that one piece of work runs on.
//
// Mnemonic calls it once for each piece of work, before the call to the model.
// A provider that returns an error stops that piece of work, which stays in the
// queue and runs again.
//
// An implementation is safe to call from several goroutines at once.
type Provider interface {
	Model(ctx context.Context, s Selection) (Model, error)
}

// SingleModel returns a [Provider] that answers every selection with m. It is
// what an application supplies when one model runs every call.
func SingleModel(m Model) Provider { return oneModel{m} }

type oneModel struct{ m Model }

func (o oneModel) Model(context.Context, Selection) (Model, error) { return o.m, nil }

// ErrTruncated reports an answer that stopped at the token limit. What arrived
// is a part of the answer, and the caller says what was lost.
var ErrTruncated = errors.New("model: the answer reached the token limit")
