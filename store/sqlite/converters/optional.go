// Package converters maps the optional values of a row to and from SQL null.
//
// A column that holds no value reads as an unset [optional.Optional], and an
// unset value writes as null. Mnemonic gives these to modelg through
// modelg.yaml, and the generated code selects them by the type of a field.
package converters

import (
	"database/sql"
	"database/sql/driver"

	"github.com/partite-ai/modelg"
	"github.com/partite-ai/optional"
)

// Scanner reads a column into an optional value. A null column leaves it unset.
func Scanner[T any](into *optional.Optional[T], scanner func(*T) sql.Scanner) sql.Scanner {
	return &optionalScanner[T]{into: into, scanner: scanner}
}

type optionalScanner[T any] struct {
	into    *optional.Optional[T]
	scanner func(*T) sql.Scanner
}

func (s *optionalScanner[T]) Scan(src any) error {
	if src == nil {
		*s.into = optional.Nil[T]()
		return nil
	}
	var value T
	if err := s.scanner(&value).Scan(src); err != nil {
		*s.into = optional.Optional[T]{}
		return err
	}
	*s.into = optional.Of(value)
	return nil
}

// Valuer writes an optional value to a column. A value that is not set writes
// as null.
func Valuer[T any](from optional.Optional[T], valuer func(T) driver.Valuer) driver.Valuer {
	return &optionalValuer[T]{from: from, valuer: valuer}
}

type optionalValuer[T any] struct {
	from   optional.Optional[T]
	valuer func(T) driver.Valuer
}

func (v *optionalValuer[T]) Value() (driver.Value, error) {
	if !v.from.IsSet() || v.from.IsNil() {
		return nil, nil
	}
	return v.valuer(v.from.Value()).Value()
}

// Texter writes an optional value into the text of a query. A value that is
// not set writes nothing.
func Texter[T any](from optional.Optional[T], texter func(T) modelg.SQLTexter) modelg.SQLTexter {
	return &optionalTexter[T]{from: from, texter: texter}
}

type optionalTexter[T any] struct {
	from   optional.Optional[T]
	texter func(T) modelg.SQLTexter
}

func (t *optionalTexter[T]) SQLText(ctx *modelg.SQLTexterContext) (string, error) {
	if !t.from.IsSet() || t.from.IsNil() {
		return "", nil
	}
	return t.texter(t.from.Value()).SQLText(ctx)
}
