package mnemonic

import (
	"github.com/partite-ai/optional"

	"github.com/partite-ai/mnemonic/page"
	"github.com/partite-ai/mnemonic/store"
)

// The types of this package are the types an application reads and writes, and
// the types of the store are what a storage provider implements. The two hold
// the same values, and the functions below turn one into the other at the
// boundary of each operation.

// parametersOf turns the parameters of a list into the same parameters under
// another sort type.
func parametersOf[To, From ~int](p page.Parameters[From]) page.Parameters[To] {
	return page.Parameters[To]{
		Cursor: p.Cursor,
		Limit:  p.Limit,
		Sort:   To(p.Sort),
		Order:  p.Order,
		Search: p.Search,
	}
}

// setOf turns each record of a page.
func setOf[To, From any](in page.Set[From], f func(From) To) page.Set[To] {
	out := page.Set[To]{Cursor: in.Cursor, Last: in.Last}
	if in.Records != nil {
		out.Records = make([]To, len(in.Records))
		for i, r := range in.Records {
			out.Records[i] = f(r)
		}
	}
	return out
}

// sliceOf turns each value of a slice, and keeps a nil slice nil.
func sliceOf[To, From any](in []From, f func(From) To) []To {
	if in == nil {
		return nil
	}
	out := make([]To, len(in))
	for i, v := range in {
		out[i] = f(v)
	}
	return out
}

// optionalOf turns the value of an optional, and keeps an optional that is not
// set, or that is set to nothing, as it is.
func optionalOf[To, From any](o optional.Optional[From], f func(From) To) optional.Optional[To] {
	switch {
	case !o.IsSet():
		return optional.Uninitialized[To]()
	case o.IsNil():
		return optional.Nil[To]()
	}
	return optional.Of(f(o.Value()))
}

// idsOf turns a slice of identities of one type into another.
func idsOf[To, From ~int64](in []From) []To {
	return sliceOf(in, func(id From) To { return To(id) })
}

func storeTag(t Tag) store.Tag                  { return store.Tag(t) }
func tagOf(t store.Tag) Tag                     { return Tag(t) }
func storeRange(r TimeRange) store.TimeRange    { return store.TimeRange(r) }
func rangeOf(r store.TimeRange) TimeRange       { return TimeRange(r) }
func storeWindow(w TimeWindow) store.TimeWindow { return store.TimeWindow(w) }
func windowOf(w store.TimeWindow) TimeWindow    { return TimeWindow(w) }

func refOf(r store.RecordRef) RecordRef {
	return RecordRef{Type: RecordType(r.Type), ID: r.ID}
}

func storeRef(r RecordRef) store.RecordRef {
	return store.RecordRef{Type: store.RecordType(r.Type), ID: r.ID}
}
