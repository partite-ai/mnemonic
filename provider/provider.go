// Package provider holds what every model an application supplies has in
// common.
//
// Mnemonic depends on interfaces and on no implementation of them. Each kind
// of model has its own package below this one. Package embedding holds the
// model that turns text into vectors, and package model holds the model that
// answers a request.
//
// A call that leaves the process can fail for three kinds of reason, and each
// needs different handling. A fault in the system that ran the call may clear,
// so mnemonic runs the work again. A refusal of the content will not clear, so
// mnemonic sets that work aside. A rate limit will clear at a time the service
// names, so mnemonic waits for that time and asks again. A provider tells the
// three apart, and reports the last two with [Refusal] and [RateLimit].
package provider

import (
	"errors"
	"fmt"
	"time"
)

// A Refusal reports content that a model or its provider will not accept, such
// as text that is too long or that a filter stopped.
//
// Work that fails this way cannot succeed however many times it runs, so
// mnemonic sets it aside rather than running it again.
type Refusal struct {
	// Reason describes what was refused, for a person reading it later.
	Reason string

	// Err is the error the provider reported. It is optional.
	Err error
}

func (r *Refusal) Error() string {
	if r.Err == nil {
		return fmt.Sprintf("refused: %s", r.Reason)
	}
	return fmt.Sprintf("refused: %s: %v", r.Reason, r.Err)
}

func (r *Refusal) Unwrap() error { return r.Err }

// Refused reports whether err is a refusal of the content. Everything else is
// a fault that may pass.
func Refused(err error) bool {
	var r *Refusal
	return errors.As(err, &r)
}

// A RateLimit reports a service that will take no more work now. The content
// is not at fault, and the same call succeeds later.
//
// Mnemonic waits and asks again, so a provider reports this for a service that
// is over its limit and for one that is overloaded. Package
// github.com/partite-ai/mnemonic/provider/backoff holds the layer that does
// the waiting for every call to one service.
type RateLimit struct {
	// After is how long the service asked mnemonic to wait. It is zero when
	// the service named no time, and a caller then waits for a time of its
	// own.
	After time.Duration

	// Reason describes what the service said, for a person reading it later.
	Reason string

	// Err is the error the provider reported. It is optional.
	Err error
}

func (l *RateLimit) Error() string {
	if l.Err == nil {
		return fmt.Sprintf("rate limited: %s", l.Reason)
	}
	return fmt.Sprintf("rate limited: %s: %v", l.Reason, l.Err)
}

func (l *RateLimit) Unwrap() error { return l.Err }

// Limited reports whether err is a rate limit, and how long the service asked
// mnemonic to wait. The duration is zero for a service that named no time.
func Limited(err error) (time.Duration, bool) {
	var l *RateLimit
	if !errors.As(err, &l) {
		return 0, false
	}
	return l.After, true
}
