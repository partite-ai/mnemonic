package tokens

import "testing"

func TestEstimateCountsByTheKindOfEachCharacter(t *testing.T) {
	for _, tt := range []struct {
		name string
		text string
		want int
	}{
		{"nothing", "", 0},
		{"a space", " ", 0},
		{"two short words", "the cat", 2},
		{"a long word", "information", 3},
		{"digits", "12345", 2},
		{"letters and digits", "a1b2c3", 4},
		{"punctuation", "Hi, there.", 4},
		{"a run of line breaks", "a\n\n\nb", 3},
		{"a line break on each side of a word", "\na\n", 3},
		{"Japanese", "日本語", 5},
		{"Cyrillic", "привет", 5},
		{"a Latin letter outside ASCII", "é", 3},
		{"an emoji", "😀", 3},
		{"a byte that is not UTF-8", "\xff", 2},
	} {
		if got := Estimate(tt.text); got != tt.want {
			t.Errorf("%s: Estimate(%q) = %d, want %d", tt.name, tt.text, got, tt.want)
		}
	}
}

// A text in a script that a tokenizer splits finely counts high. The old
// estimate divided characters by three, which counted Chinese at a third of
// what a tokenizer writes.
func TestEstimateCountsAScriptOutsideASCIIHigh(t *testing.T) {
	text := "本文件规定了公司内部信息管理系统的操作流程。"
	if got, runes := Estimate(text), len([]rune(text)); got < runes {
		t.Errorf("Estimate() = %d for %d characters of Chinese, want at least one for each", got, runes)
	}
}
