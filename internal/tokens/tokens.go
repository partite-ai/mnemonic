// Package tokens estimates how many tokens a text comes to.
//
// Mnemonic states its budgets in tokens, and every record holds what it costs
// against one. One estimate measures every record, so the costs that one budget
// adds up are in one unit.
package tokens

import "unicode/utf8"

// Estimate returns how many tokens text comes to, counted high.
//
// A count that is too low overruns the budget that a caller stated, and a count
// that is too high returns a little less than the budget could hold. The first
// breaks something the caller depends on and the second costs a little
// quality, so the estimate errs high.
//
// A tokenizer of a model splits text into pieces that it learned, and those
// pieces differ by script. The estimate counts by the kind of each character:
//
//   - A word of ASCII letters is one token up to six letters, and one more for
//     each three letters past that. A tokenizer holds most short words whole
//     and splits a long one.
//   - A run of ASCII digits is one token for each three digits, and a run that
//     mixes letters and digits, such as an identifier or a hash, is two tokens
//     for each three characters.
//   - Each ASCII punctuation mark or symbol is one token, and each run of line
//     breaks is one. A space or a tab joins the word after it and counts
//     nothing.
//   - A Latin letter outside ASCII, such as ł or é, is two and a half tokens,
//     because a tokenizer splits the word around it.
//   - A Cyrillic letter is seven tenths of a token.
//   - Any other character of two bytes in UTF-8, such as Greek, Hebrew or
//     Arabic, is one and one fifth tokens.
//   - A character of three bytes, such as Chinese, Japanese, Korean, Thai or
//     Devanagari, is one and a half tokens.
//   - A character of four bytes, such as an emoji, is three tokens.
//
// Against the cl100k byte-pair tokenizer, this comes to between one and two
// times the true count over English prose, Go, SQL, JSON, CSV, URLs, hashes,
// emoji, and text in fifteen other languages, and to about one and a fifth
// times for English prose. A tokenizer that holds more pieces of a script
// splits that script into fewer tokens, so the estimate is higher against it.
func Estimate(text string) int {
	var e estimate
	for i := 0; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		i += size
		e.add(r)
	}
	e.endRun()
	return (e.tenths + 9) / 10
}

// The weights of the estimate, in tenths of a token. Integers keep the sum
// exact, so one text always gives one count.
const (
	punctuationTenths  = 10
	lineBreakTenths    = 10
	latinTenths        = 25
	cyrillicTenths     = 7
	twoByteTenths      = 12
	threeByteTenths    = 15
	fourByteTenths     = 30
	wordLettersWhole   = 6
	wordLettersPerMore = 3
	digitsPerToken     = 3
)

// An estimate is the count of one text so far.
type estimate struct {
	tenths int

	// letters and digits count the run of ASCII letters and digits that is
	// open, and lineBreak is set while the last character was a line break.
	letters, digits int
	lineBreak       bool
}

func (e *estimate) add(r rune) {
	if r < utf8.RuneSelf {
		switch {
		case 'a' <= r && r <= 'z', 'A' <= r && r <= 'Z':
			e.letters++
			e.lineBreak = false
			return
		case '0' <= r && r <= '9':
			e.digits++
			e.lineBreak = false
			return
		}
		e.endRun()
		switch r {
		case ' ', '\t':
			e.lineBreak = false
		case '\n', '\r':
			if !e.lineBreak {
				e.tenths += lineBreakTenths
			}
			e.lineBreak = true
		default:
			e.lineBreak = false
			e.tenths += punctuationTenths
		}
		return
	}
	e.endRun()
	e.lineBreak = false
	switch {
	case r < 0x250:
		e.tenths += latinTenths
	case 0x400 <= r && r < 0x530:
		e.tenths += cyrillicTenths
	case r < 0x800:
		e.tenths += twoByteTenths
	case r < 0x10000:
		// A byte that is not UTF-8 decodes as U+FFFD, and counts here.
		e.tenths += threeByteTenths
	default:
		e.tenths += fourByteTenths
	}
}

// endRun counts the run of ASCII letters and digits that is open, and closes it.
func (e *estimate) endRun() {
	n := e.letters + e.digits
	switch {
	case n == 0:
		return
	case e.digits == 0:
		tokens := 1
		if e.letters > wordLettersWhole {
			tokens += (e.letters - wordLettersWhole + wordLettersPerMore - 1) / wordLettersPerMore
		}
		e.tenths += tokens * 10
	case e.letters == 0:
		e.tenths += (e.digits + digitsPerToken - 1) / digitsPerToken * 10
	default:
		e.tenths += (2*n + 2) / 3 * 10
	}
	e.letters, e.digits = 0, 0
}
