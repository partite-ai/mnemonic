// Package model is the model extension point of mnemonic.
//
// One interface serves every call mnemonic makes to a model. A call states what
// the model is told, what it reads, and the shape its answer must hold; the
// answer comes back in a value of the caller's own.
//
// A provider implements [Model]. What it does is the service: the request, the
// authentication, the retry, and the shape its own API asks a schema in. What
// each call means is mnemonic's, and none of it is here.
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

// ErrTruncated reports an answer that stopped at the token limit. What arrived
// is a part of the answer, and the caller says what was lost.
var ErrTruncated = errors.New("model: the answer reached the token limit")
