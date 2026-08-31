package converters

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
)

// JSONScanner reads a column of JSON into a value. A null column leaves the
// value as its zero.
func JSONScanner[T any](wrapped *T) *jsonScanner[T] {
	return &jsonScanner[T]{wrapped: wrapped}
}

type jsonScanner[T any] struct {
	wrapped *T
}

func (w *jsonScanner[T]) Scan(src any) error {
	if src == nil {
		var empty T
		*w.wrapped = empty
		return nil
	}
	b, err := bytesOf(src)
	if err != nil {
		return err
	}
	if len(b) == 0 {
		var empty T
		*w.wrapped = empty
		return nil
	}
	return json.Unmarshal(b, w.wrapped)
}

// JSONValuer writes a value to a column as JSON.
func JSONValuer[T any](wrapped T) *jsonValuer[T] {
	return &jsonValuer[T]{wrapped: wrapped}
}

type jsonValuer[T any] struct {
	wrapped T
}

func (w *jsonValuer[T]) Value() (driver.Value, error) {
	return json.Marshal(w.wrapped)
}

// bytesOf reads what a driver returned for a column of text.
func bytesOf(src any) ([]byte, error) {
	switch v := src.(type) {
	case []byte:
		return v, nil
	case string:
		return []byte(v), nil
	default:
		return nil, fmt.Errorf("read a column of JSON that holds %T", src)
	}
}
