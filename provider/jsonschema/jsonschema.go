// Package jsonschema holds the pieces that the schemas of a model call are
// built from.
//
// A schema written with a Go map reaches a model with its fields sorted by
// name, because encoding/json writes the keys of a map in order. A model that
// answers in a strict schema fills the fields in the order the schema states
// them, so the order of the fields is part of what the schema asks for: a
// field written early is decided before the fields that follow it. An Object
// keeps the order the fields were written in.
package jsonschema

import (
	"bytes"
	"encoding/json"
)

// An Object is a JSON object that keeps the order its fields were written in.
type Object []Field

// A Field is one member of an Object.
type Field struct {
	// Name is the name of the field.
	Name string

	// Value is the schema of the field.
	Value any
}

// MarshalJSON writes the fields in the order they were given.
func (o Object) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, f := range o {
		if i > 0 {
			b.WriteByte(',')
		}
		name, err := json.Marshal(f.Name)
		if err != nil {
			return nil, err
		}
		value, err := json.Marshal(f.Value)
		if err != nil {
			return nil, err
		}
		b.Write(name)
		b.WriteByte(':')
		b.Write(value)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// Names returns the names of the fields, in the order they were given. A
// strict schema requires every field it holds, and this keeps that list from
// drifting from the fields themselves.
func (o Object) Names() []string {
	names := make([]string, len(o))
	for i, f := range o {
		names[i] = f.Name
	}
	return names
}
