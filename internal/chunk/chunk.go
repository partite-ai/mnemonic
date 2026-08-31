// Package chunk divides the content of a document into chunks.
//
// The application declares the format, so the chunker commits to one strategy
// and never guesses from the bytes. Each strategy reads no further ahead than
// its budgets need, so the content of a document is never held whole.
package chunk

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"iter"
	"strings"
	"unicode/utf8"

	"github.com/partite-ai/mnemonic/store"
)

// Default budgets, in characters.
const (
	DefaultBudget           = 3000
	DefaultStructuredBudget = 3000
)

// ErrInvalidJSON reports content that does not hold the JSON the application
// declared.
//
// A unit above the structured budget is not checked. Mnemonic never holds one
// whole, and it splits as text either way.
var ErrInvalidJSON = errors.New("mnemonic: content is not valid JSON")

// windowFactor sets how much text the prose splitter holds while it chooses a
// separator. It reads this many budgets, emits the chunks it can, and keeps the
// rest for the next window. More than one budget is needed for the packer to
// have anything to pack.
const windowFactor = 4

// Budgets bound the size of a chunk, in characters.
//
// Chunk is the size a packed chunk stays under. Structured is the largest
// single JSON unit that may be kept whole, so a unit between the two budgets
// stays intact at the cost of one chunk exceeding Chunk. A unit above
// Structured is split as text, within the smaller of the two.
type Budgets struct {
	Chunk      int
	Structured int
}

func (b Budgets) withDefaults() Budgets {
	if b.Chunk <= 0 {
		b.Chunk = DefaultBudget
	}
	if b.Structured <= 0 {
		b.Structured = DefaultStructuredBudget
	}
	return b
}

// separators, most preferred first. The empty separator cuts inside a word, so
// no chunk is ever above its budget, whatever the input.
var separators = []string{"\n\n", "\n", ". ", "! ", "? ", "; ", ", ", " ", ""}

// Split returns the chunks of the content, in order.
//
// Chunks are produced one at a time, and the caller never holds them all. A
// read that fails ends the sequence with the error.
func Split(r io.Reader, f store.Format, b Budgets) iter.Seq2[string, error] {
	b = b.withDefaults()
	return func(yield func(string, error) bool) {
		br := bufio.NewReader(r)
		switch f {
		case store.FormatJSON:
			splitJSON(br, b, yield)
		case store.FormatJSONLines:
			splitJSONLines(br, b, yield)
		default:
			splitText(br, b.Chunk, yield)
		}
	}
}

// splitText emits prose one window at a time. It holds the last chunk of a
// window back, because the text that follows may belong with it.
func splitText(br *bufio.Reader, budget int, yield func(string, error) bool) bool {
	window := budget * windowFactor
	var buf []byte
	carry := ""
	emitted := false
	for {
		buf = append(buf[:0], carry...)
		filled, _, eof, err := fill(br, buf, size(carry), window)
		if err != nil {
			return yield("", err)
		}
		buf = filled
		cs := pieces(string(buf), budget)
		if eof {
			// A document of only whitespace produces no chunk.
			if !emitted && strings.TrimSpace(string(buf)) == "" {
				return true
			}
			for _, c := range cs {
				if !yield(c, nil) {
					return false
				}
			}
			return true
		}
		for _, c := range cs[:len(cs)-1] {
			emitted = true
			if !yield(c, nil) {
				return false
			}
		}
		carry = cs[len(cs)-1]
	}
}

// splitJSON emits one JSON value. An array yields whole elements, and any
// other value stays whole up to the structured budget.
func splitJSON(br *bufio.Reader, b Budgets, yield func(string, error) bool) {
	c, err := peekNonSpace(br)
	if err != nil {
		if err != io.EOF {
			yield("", err)
		}
		return
	}
	if c == '[' {
		splitJSONArray(br, b, yield)
		return
	}
	// One value. Reading the structured budget and one character more is
	// enough to know whether it can be kept whole.
	text, rest, whole, err := take(br, b.Structured+1)
	if err != nil {
		yield("", err)
		return
	}
	if whole {
		if strings.TrimSpace(text) == "" {
			return
		}
		if !json.Valid([]byte(text)) {
			yield("", ErrInvalidJSON)
			return
		}
		yield(text, nil)
		return
	}
	splitText(bufio.NewReader(rest), min(b.Chunk, b.Structured), yield)
}

// splitJSONArray packs whole elements up to the chunk budget. Each chunk is a
// JSON array holding the elements it took, so a chunk stays valid JSON. The
// elements keep the bytes they had, and the brackets and the commas that join
// them are the only text the chunker writes.
//
// The chunker writes its own closing bracket, so it reads the one the content
// holds before it writes the last chunk. Content that ends before that bracket,
// a comma out of place, and content after the bracket are all ErrInvalidJSON.
func splitJSONArray(br *bufio.Reader, b Budgets, yield func(string, error) bool) {
	// The opening bracket, after any whitespace before it.
	if _, err := significant(br); err != nil {
		yield("", err)
		return
	}
	if _, err := br.ReadByte(); err != nil {
		yield("", err)
		return
	}
	p := packer{budget: b.Chunk, open: "[", close: "]", sep: ","}
	for first := true; ; first = false {
		c, err := significant(br)
		if err != nil {
			yield("", invalidAtEnd(err))
			return
		}
		if c == ']' && first {
			br.ReadByte()
			break
		}
		if !first {
			// An element is followed by a comma or by the closing bracket.
			br.ReadByte()
			if c == ']' {
				break
			}
			if c != ',' {
				yield("", ErrInvalidJSON)
				return
			}
			if c, err = significant(br); err != nil {
				yield("", invalidAtEnd(err))
				return
			}
		}
		// An element follows the opening bracket and each comma.
		if c == ',' || c == ']' {
			yield("", ErrInvalidJSON)
			return
		}
		elem, rest, whole, err := take(&jsonValue{br: br}, b.Structured+1)
		if err != nil {
			yield("", err)
			return
		}
		switch {
		case !whole:
			// Above the structured budget, so it splits as text however it is
			// read. The rest of it streams from where the reading stopped.
			if !p.flush(yield) || !splitText(bufio.NewReader(rest), min(b.Chunk, b.Structured), yield) {
				return
			}
		case !json.Valid([]byte(elem)):
			yield("", ErrInvalidJSON)
			return
		case size(elem)+2 > b.Chunk:
			// It shares a chunk with nothing, brackets included.
			if !p.flush(yield) || !yield("["+elem+"]", nil) {
				return
			}
		default:
			if !p.add(elem, yield) {
				return
			}
		}
	}
	// Only whitespace follows the closing bracket.
	if _, err := significant(br); err != io.EOF {
		if err == nil {
			err = ErrInvalidJSON
		}
		yield("", err)
		return
	}
	p.flush(yield)
}

// splitJSONLines packs whole lines up to the chunk budget. No line is cut
// unless it is above the structured budget on its own.
func splitJSONLines(br *bufio.Reader, b Budgets, yield func(string, error) bool) {
	p := packer{budget: b.Chunk}
	for {
		if _, err := br.Peek(1); err != nil {
			if err != io.EOF {
				yield("", err)
				return
			}
			break
		}
		line, rest, whole, err := take(&jsonLine{br: br}, b.Structured+1)
		if err != nil {
			yield("", err)
			return
		}
		switch {
		case !whole:
			if !p.flush(yield) || !splitText(bufio.NewReader(rest), min(b.Chunk, b.Structured), yield) {
				return
			}
		case strings.TrimSpace(line) == "":
		case !json.Valid([]byte(line)):
			yield("", ErrInvalidJSON)
			return
		case size(line) > b.Chunk:
			if !p.flush(yield) || !yield(line, nil) {
				return
			}
		default:
			if !p.add(line, yield) {
				return
			}
		}
	}
	p.flush(yield)
}

// take reads up to limit characters from r. It reports whether r ended within
// the limit: when it did, text holds all of it. When it did not, rest streams
// what was read and what remains, and text is unset.
//
// This is what bounds a JSON unit. Above the structured budget a unit is split
// as text however it was read, so nothing has to hold a whole unit to decide.
func take(r io.Reader, limit int) (text string, rest io.Reader, whole bool, err error) {
	br := bufio.NewReader(r)
	var buf []byte
	for n := 0; n < limit; n++ {
		c, _, err := br.ReadRune()
		if err == io.EOF {
			return string(buf), nil, true, nil
		}
		if err != nil {
			return "", nil, false, err
		}
		buf = utf8.AppendRune(buf, c)
	}
	return "", io.MultiReader(bytes.NewReader(buf), br), false, nil
}

// significant skips whitespace, and returns the next byte without taking it
// from the reader.
func significant(br *bufio.Reader) (byte, error) {
	for {
		c, err := br.ReadByte()
		if err != nil {
			return 0, err
		}
		if isSpace(c) {
			continue
		}
		return c, br.UnreadByte()
	}
}

// invalidAtEnd returns ErrInvalidJSON for content that ended where the JSON it
// declares needs more, and any other error of the read as it is.
func invalidAtEnd(err error) error {
	if err == io.EOF {
		return ErrInvalidJSON
	}
	return err
}

func isSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r'
}

// A jsonValue reads the bytes of one JSON value and reports EOF at its end. It
// leaves the reader on the first byte after the value, so a caller reads a
// long value without holding it.
type jsonValue struct {
	br    *bufio.Reader
	kind  byte // the byte the value opened with
	depth int
	open  bool
	inStr bool
	esc   bool
	done  bool
}

func (v *jsonValue) Read(p []byte) (int, error) {
	if v.done {
		return 0, io.EOF
	}
	n := 0
	for n < len(p) {
		c, err := v.br.ReadByte()
		if err != nil {
			v.done = true
			if err == io.EOF && n > 0 {
				return n, nil
			}
			return n, err
		}
		if !v.open {
			v.open, v.kind = true, c
			switch c {
			case '{', '[':
				v.depth = 1
			case '"':
				v.inStr = true
			}
			p[n], n = c, n+1
			continue
		}
		switch v.kind {
		case '{', '[':
			v.step(c)
			p[n], n = c, n+1
			if v.depth == 0 {
				v.done = true
				return n, nil
			}
		case '"':
			v.step(c)
			p[n], n = c, n+1
			if !v.inStr {
				v.done = true
				return n, nil
			}
		default: // a number, or true, false or null
			if c == ',' || c == ']' || c == '}' || isSpace(c) {
				v.done = true
				return n, v.br.UnreadByte()
			}
			p[n], n = c, n+1
		}
	}
	return n, nil
}

// step advances the string and nesting state by one byte.
func (v *jsonValue) step(c byte) {
	switch {
	case v.esc:
		v.esc = false
	case c == '\\' && v.inStr:
		v.esc = true
	case c == '"':
		v.inStr = !v.inStr
	case v.inStr:
	case c == '{' || c == '[':
		v.depth++
	case c == '}' || c == ']':
		v.depth--
	}
}

// A jsonLine reads one line, its newline included, and reports EOF at its end.
type jsonLine struct {
	br   *bufio.Reader
	done bool
}

func (l *jsonLine) Read(p []byte) (int, error) {
	if l.done {
		return 0, io.EOF
	}
	n := 0
	for n < len(p) {
		c, err := l.br.ReadByte()
		if err != nil {
			l.done = true
			if err == io.EOF && n > 0 {
				return n, nil
			}
			return n, err
		}
		p[n], n = c, n+1
		if c == '\n' {
			l.done = true
			return n, nil
		}
	}
	return n, nil
}

// A packer joins whole units into chunks that stay under a budget.
type packer struct {
	budget           int
	open, close, sep string
	held             []string
	n                int // characters of the held units and the separators
}

func (p *packer) add(s string, yield func(string, error) bool) bool {
	ln := size(s)
	next := ln
	if len(p.held) > 0 {
		next = p.n + size(p.sep) + ln
	}
	if next+size(p.open)+size(p.close) > p.budget {
		if !p.flush(yield) {
			return false
		}
		next = ln
	}
	p.held = append(p.held, s)
	p.n = next
	return true
}

func (p *packer) flush(yield func(string, error) bool) bool {
	if len(p.held) == 0 {
		return true
	}
	out := p.open + strings.Join(p.held, p.sep) + p.close
	p.held, p.n = nil, 0
	return yield(out, nil)
}

// split cuts text on the most preferred separator it holds, packs the pieces
// greedily up to the budget, and recurses into any piece still above it with
// the separators that remain.
//
// A chunk is a part of text rather than a copy of one, so packing costs no
// allocation whatever the size of the input.
func split(text string, budget int, seps []string, yield func(string) bool) bool {
	if size(text) <= budget {
		return yield(text)
	}
	sep, rest := choose(text, seps)
	if sep == "" {
		return cut(text, budget, yield)
	}
	held, start, pos := 0, 0, 0 // characters held, and the run holding them
	for pos < len(text) {
		piece := text[pos:]
		if i := strings.Index(piece, sep); i >= 0 {
			piece = piece[:i+len(sep)]
		}
		switch n := size(piece); {
		case n > budget:
			if held > 0 && !yield(text[start:pos]) {
				return false
			}
			if !split(piece, budget, rest, yield) {
				return false
			}
			pos += len(piece)
			start, held = pos, 0
		default:
			if held+n > budget && held > 0 {
				if !yield(text[start:pos]) {
					return false
				}
				start, held = pos, 0
			}
			pos += len(piece)
			held += n
		}
	}
	if held > 0 {
		return yield(text[start:pos])
	}
	return true
}

// cut divides text at budget-sized boundaries, inside a word where it has to.
// This is what the empty separator means. It keeps nothing back.
func cut(text string, budget int, yield func(string) bool) bool {
	for len(text) > 0 {
		i, n := 0, 0
		for i < len(text) && n < budget {
			_, w := utf8.DecodeRuneInString(text[i:])
			i += w
			n++
		}
		if !yield(text[:i]) {
			return false
		}
		text = text[i:]
	}
	return true
}

// pieces is split, collected. The caller holds one window at a time, so the
// result is bounded by the window.
func pieces(s string, budget int) []string {
	if s == "" {
		return []string{""}
	}
	var out []string
	split(s, budget, separators, func(c string) bool {
		out = append(out, c)
		return true
	})
	return out
}

// choose returns the most preferred separator that text holds, with the
// separators that follow it. The empty separator always matches, so this
// always returns one.
func choose(text string, seps []string) (sep string, rest []string) {
	for i, s := range seps {
		if s == "" || strings.Contains(text, s) {
			return s, seps[i+1:]
		}
	}
	return "", nil
}

// fill reads runes onto buf until it holds want of them, and reports how many
// it then holds and whether the content ended.
//
// It counts characters and stores bytes, so a window costs what its text
// costs rather than four bytes for each character of it.
func fill(br *bufio.Reader, buf []byte, have, want int) ([]byte, int, bool, error) {
	for have < want {
		r, _, err := br.ReadRune()
		if err == io.EOF {
			return buf, have, true, nil
		}
		if err != nil {
			return buf, have, false, err
		}
		buf = utf8.AppendRune(buf, r)
		have++
	}
	return buf, have, false, nil
}

// peekNonSpace returns the first character that is not whitespace, without
// taking it from the reader.
func peekNonSpace(br *bufio.Reader) (byte, error) {
	buf, err := br.Peek(512)
	if len(buf) == 0 {
		if err != nil {
			return 0, err
		}
		return 0, io.EOF
	}
	for _, c := range buf {
		if c != ' ' && c != '\t' && c != '\n' && c != '\r' {
			return c, nil
		}
	}
	return 0, io.EOF
}

// size is the length of s in characters.
func size(s string) int { return utf8.RuneCountInString(s) }
