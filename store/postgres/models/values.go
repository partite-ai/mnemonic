package models

import "time"

// The sets that a query matches against, each bound as one array.
//
// A set goes into a statement as `x = ANY(:set)` rather than as `x IN (...)`.
// An IN clause writes one placeholder for each value, so the text of the
// statement changes with the size of the set: the database plans each size
// apart, and a set of tens of thousands of values passes the number of
// parameters a statement can hold. An array is one parameter whatever the set
// holds, so one statement serves every size.
//
// Each type carries HasValues, which a query reads to leave out a condition
// that names no value.

// An IDs is a set of identities.
type IDs []int64

// HasValues reports whether the set holds anything.
func (v IDs) HasValues() bool { return len(v) > 0 }

// Identities returns the identities given as a set, whatever they are counted
// in: a chunk, a fact, an observation or any other record of the store.
func Identities[T ~int64](ids []T) IDs {
	out := make(IDs, len(ids))
	for i, id := range ids {
		out[i] = int64(id)
	}
	return out
}

// A Names is a set of text values.
type Names []string

// HasValues reports whether the set holds anything.
func (v Names) HasValues() bool { return len(v) > 0 }

// NamesOf returns the values given as a set.
func NamesOf[T ~string](values []T) Names {
	out := make(Names, len(values))
	for i, v := range values {
		out[i] = string(v)
	}
	return out
}

// A Flags is a set of boolean values.
type Flags []bool

// HasValues reports whether the set holds anything.
func (v Flags) HasValues() bool { return len(v) > 0 }

// A Times is a set of times.
type Times []time.Time

// HasValues reports whether the set holds anything.
func (v Times) HasValues() bool { return len(v) > 0 }

// A Stamps is a set of times where a time is allowed to be absent. The zero
// time goes into the column as nothing, which is what a record that holds no
// such time reads back as.
type Stamps []*time.Time

// HasValues reports whether the set holds anything.
func (v Stamps) HasValues() bool { return len(v) > 0 }

// StampsOf returns the times given as a set, and writes the zero time as
// nothing.
func StampsOf(times []time.Time) Stamps {
	out := make(Stamps, len(times))
	for i, t := range times {
		if t.IsZero() {
			continue
		}
		// The store holds times in UTC, and a copy keeps the set apart from
		// the slice the caller gave.
		held := t.UTC()
		out[i] = &held
	}
	return out
}
