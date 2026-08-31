package models

import (
	"fmt"
	"strconv"
	"strings"
)

// The text form of a vector, which is how pgvector writes one and reads one:
// the dimensions inside brackets, separated by commas.
//
// The store writes and reads that form rather than the binary one, so it needs
// no driver that handles the type. A search compares the vectors in the
// database, so the only vectors that cross the connection are the one a search
// asks about and the ones a caller reads back.

// FormatVector writes a vector as pgvector reads one.
func FormatVector(v []float32) string {
	var b strings.Builder
	b.Grow(len(v)*12 + 2)
	b.WriteByte('[')
	for i, f := range v {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.FormatFloat(float64(f), 'g', -1, 32))
	}
	b.WriteByte(']')
	return b.String()
}

// ParseVector reads back what [FormatVector] wrote. An empty text holds no
// vector and gives none.
func ParseVector(s string) ([]float32, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	if len(s) < 2 || s[0] != '[' || s[len(s)-1] != ']' {
		return nil, fmt.Errorf("read a vector that is not bracketed: %q", s)
	}
	s = s[1 : len(s)-1]
	if s == "" {
		return nil, nil
	}
	parts := strings.Split(s, ",")
	out := make([]float32, len(parts))
	for i, p := range parts {
		f, err := strconv.ParseFloat(strings.TrimSpace(p), 32)
		if err != nil {
			return nil, fmt.Errorf("read dimension %d of a vector: %w", i, err)
		}
		out[i] = float32(f)
	}
	return out, nil
}
