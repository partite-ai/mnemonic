package chunk

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"runtime"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/partite-ai/mnemonic/store"
)

func collect(t *testing.T, text string, f store.Format, b Budgets) []string {
	t.Helper()
	var out []string
	for c, err := range Split(strings.NewReader(text), f, b) {
		if err != nil {
			t.Fatalf("Split() = %v", err)
		}
		out = append(out, c)
	}
	return out
}

func text(t *testing.T, s string, b Budgets) []string {
	t.Helper()
	return collect(t, s, store.FormatText, b)
}

func widest(chunks []string) int {
	n := 0
	for _, c := range chunks {
		n = max(n, utf8.RuneCountInString(c))
	}
	return n
}

// --- text ---

func TestWhitespaceYieldsNoChunk(t *testing.T) {
	for _, s := range []string{"", "   ", "\n\n\t "} {
		if got := text(t, s, Budgets{Chunk: 100, Structured: 100}); len(got) != 0 {
			t.Errorf("Split(%q) = %q, want no chunk", s, got)
		}
	}
}

func TestTextThatFitsStaysWhole(t *testing.T) {
	const s = "Bob moved to San Francisco in March. He works on localization."
	got := text(t, s, Budgets{Chunk: 100, Structured: 100})
	if len(got) != 1 || got[0] != s {
		t.Errorf("Split() = %q, want one chunk holding the whole text", got)
	}
}

func TestZeroBudgetsUseDefaults(t *testing.T) {
	got := text(t, strings.Repeat("a", DefaultBudget+1), Budgets{})
	if w := widest(got); w > DefaultBudget {
		t.Errorf("widest chunk = %d, want <= %d", w, DefaultBudget)
	}
}

func TestProseCutsOnTheMostPreferredSeparator(t *testing.T) {
	para := strings.Repeat("word ", 8) // 40 characters
	got := text(t, strings.Join([]string{para, para, para}, "\n\n"), Budgets{Chunk: 50, Structured: 50})
	if len(got) != 3 {
		t.Fatalf("Split() = %d chunks, want 3", len(got))
	}
	for _, c := range got {
		if strings.Count(c, "word") != 8 {
			t.Errorf("chunk %q does not hold one whole paragraph", c)
		}
	}
}

func TestProseNeverExceedsTheBudget(t *testing.T) {
	s := strings.Repeat("Bob works on localization. Jane works on billing! Who owns search? ", 200)
	for _, budget := range []int{10, 37, 100, 512} {
		got := text(t, s, Budgets{Chunk: budget, Structured: budget})
		if w := widest(got); w > budget {
			t.Errorf("budget %d: widest chunk = %d, want <= %d", budget, w, budget)
		}
	}
}

func TestTextKeepsEveryCharacterAcrossWindows(t *testing.T) {
	// Far longer than one window, so the carry between windows is exercised.
	s := strings.Repeat("Bob works on localization. Jane works on billing! Who owns search? ", 200)
	for _, budget := range []int{10, 37, 100} {
		got := strings.Join(text(t, s, Budgets{Chunk: budget, Structured: budget}), "")
		if got != s {
			t.Errorf("budget %d: chunks do not rejoin to the original text", budget)
		}
	}
}

func TestParagraphsSurviveAcrossWindowBoundaries(t *testing.T) {
	// 60 paragraphs of 40 characters against a 50 budget: the window holds
	// 200 characters, so this crosses many windows.
	para := strings.Repeat("word ", 8)
	var parts []string
	for range 60 {
		parts = append(parts, para)
	}
	got := text(t, strings.Join(parts, "\n\n"), Budgets{Chunk: 50, Structured: 50})
	if len(got) != 60 {
		t.Fatalf("Split() = %d chunks, want 60", len(got))
	}
	for _, c := range got {
		if strings.Count(c, "word") != 8 {
			t.Errorf("chunk %q does not hold one whole paragraph", c)
		}
	}
}

func TestLongWordCutsInsideItself(t *testing.T) {
	got := text(t, strings.Repeat("a", 100), Budgets{Chunk: 30, Structured: 30})
	if w := widest(got); w > 30 {
		t.Errorf("widest chunk = %d, want <= 30", w)
	}
	if strings.Join(got, "") != strings.Repeat("a", 100) {
		t.Error("chunks do not rejoin to the original text")
	}
}

func TestBudgetCountsCharactersAndNotBytes(t *testing.T) {
	got := text(t, strings.Repeat("あ", 100), Budgets{Chunk: 50, Structured: 50})
	if len(got) != 2 {
		t.Fatalf("Split() = %d chunks, want 2", len(got))
	}
	if w := widest(got); w != 50 {
		t.Errorf("widest chunk = %d characters, want 50", w)
	}
}

// --- JSON ---

func TestOneJSONValueStaysWholeUpToTheStructuredBudget(t *testing.T) {
	obj := `{"name":"` + strings.Repeat("x", 200) + `"}`
	got := collect(t, obj, store.FormatJSON, Budgets{Chunk: 50, Structured: 500})
	if len(got) != 1 || got[0] != obj {
		t.Errorf("Split() = %d chunks, want the value whole", len(got))
	}
}

func TestOneJSONValueSplitsAboveTheStructuredBudget(t *testing.T) {
	obj := `{"name":"` + strings.Repeat("x", 200) + `"}`
	got := collect(t, obj, store.FormatJSON, Budgets{Chunk: 50, Structured: 100})
	if len(got) < 2 {
		t.Fatalf("Split() = %d chunks, want the value split", len(got))
	}
	if w := widest(got); w > 50 {
		t.Errorf("widest chunk = %d, want <= 50", w)
	}
	if strings.Join(got, "") != obj {
		t.Error("chunks do not rejoin to the original value")
	}
}

func turns(n, width int) string {
	var b strings.Builder
	b.WriteString("[")
	for i := range n {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `{"role":"user","text":"%s"}`, strings.Repeat("x", width))
	}
	b.WriteString("]")
	return b.String()
}

func TestJSONArrayPacksWholeElements(t *testing.T) {
	got := collect(t, turns(6, 20), store.FormatJSON, Budgets{Chunk: 120, Structured: 500})
	if len(got) < 2 {
		t.Fatalf("Split() = %d chunks, want more than one", len(got))
	}
	seen := 0
	for _, c := range got {
		var elems []map[string]string
		if err := json.Unmarshal([]byte(c), &elems); err != nil {
			t.Fatalf("chunk %q is not a JSON array: %v", c, err)
		}
		seen += len(elems)
		for _, e := range elems {
			if e["text"] != strings.Repeat("x", 20) {
				t.Errorf("chunk %q holds a cut element", c)
			}
		}
	}
	if seen != 6 {
		t.Errorf("chunks hold %d elements, want 6", seen)
	}
}

// An array keeps its elements and nothing else, whatever whitespace is around
// them, and an empty array yields no chunk.
func TestJSONArrayReadsToItsClosingBracket(t *testing.T) {
	cases := []struct {
		content string
		want    []string
	}{
		{`[]`, nil},
		{" [ \n ] \n", nil},
		{"\n [1]", []string{`[1]`}},
		{`[1,2]`, []string{`[1,2]`}},
		{"[ 1 ,\n 2 ]\n", []string{`[1,2]`}},
		{`[{"a":1}, {"a":2}]`, []string{`[{"a":1},{"a":2}]`}},
	}
	for _, c := range cases {
		got := collect(t, c.content, store.FormatJSON, Budgets{Chunk: 50, Structured: 50})
		if !slices.Equal(got, c.want) {
			t.Errorf("Split(%q) = %q, want %q", c.content, got, c.want)
		}
	}
}

func TestJSONArrayChunksStayUnderTheBudget(t *testing.T) {
	for _, budget := range []int{60, 120, 400} {
		got := collect(t, turns(40, 20), store.FormatJSON, Budgets{Chunk: budget, Structured: 500})
		if w := widest(got); w > budget {
			t.Errorf("budget %d: widest chunk = %d, want <= %d", budget, w, budget)
		}
	}
}

func TestJSONArrayKeepsElementsVerbatim(t *testing.T) {
	got := collect(t, `[{ "a" :  1 },{"b":[2, 3]}]`, store.FormatJSON, Budgets{Chunk: 20, Structured: 500})
	joined := strings.Join(got, "")
	for _, want := range []string{`{ "a" :  1 }`, `{"b":[2, 3]}`} {
		if !strings.Contains(joined, want) {
			t.Errorf("Split() = %q, want an element written as %s", got, want)
		}
	}
}

func TestJSONArrayElementStaysWholeUpToTheStructuredBudget(t *testing.T) {
	long := `{"text":"` + strings.Repeat("x", 200) + `"}`
	got := collect(t, `[{"a":1},`+long+`,{"a":2}]`, store.FormatJSON, Budgets{Chunk: 60, Structured: 500})
	if !slices.Contains(got, "["+long+"]") {
		t.Errorf("Split() = %q, want the long element whole in its own array", got)
	}
}

func TestJSONArrayElementSplitsAboveTheStructuredBudget(t *testing.T) {
	long := `{"text":"` + strings.Repeat("x", 200) + `"}`
	got := collect(t, `[{"a":1},`+long+`,{"a":2}]`, store.FormatJSON, Budgets{Chunk: 60, Structured: 100})
	if slices.Contains(got, "["+long+"]") {
		t.Error("Split() kept an element above the structured budget whole")
	}
	if w := widest(got); w > 60 {
		t.Errorf("widest chunk = %d, want <= 60", w)
	}
}

func TestJSONArrayOfScalarsPacksElements(t *testing.T) {
	// The application declared the format, so there is nothing to reject.
	got := collect(t, `[1,2,3,4,5,6,7,8,9,10]`, store.FormatJSON, Budgets{Chunk: 12, Structured: 100})
	if len(got) < 2 {
		t.Fatalf("Split() = %q, want the elements packed", got)
	}
	seen := 0
	for _, c := range got {
		var elems []int
		if err := json.Unmarshal([]byte(c), &elems); err != nil {
			t.Fatalf("chunk %q is not a JSON array: %v", c, err)
		}
		seen += len(elems)
	}
	if seen != 10 {
		t.Errorf("chunks hold %d elements, want 10", seen)
	}
}

func TestMalformedJSONReportsAnError(t *testing.T) {
	var got error
	for _, err := range Split(strings.NewReader(`[{"a":1},{oops}]`), store.FormatJSON, Budgets{Chunk: 50, Structured: 50}) {
		if err != nil {
			got = err
		}
	}
	if got == nil {
		t.Error("Split() reported no error for malformed JSON")
	}
}

// --- JSON lines ---

func TestJSONLinesPackWholeLines(t *testing.T) {
	var b strings.Builder
	for range 10 {
		b.WriteString(`{"a":1}` + "\n") // 8 characters with the newline
	}
	got := collect(t, b.String(), store.FormatJSONLines, Budgets{Chunk: 30, Structured: 30})
	if len(got) != 4 {
		t.Fatalf("Split() = %d chunks, want 4", len(got))
	}
	for _, c := range got {
		if strings.Count(c, "\n") != strings.Count(c, "{") {
			t.Errorf("chunk %q cut a line", c)
		}
	}
}

func TestJSONLineStaysWholeUpToTheStructuredBudget(t *testing.T) {
	long := `{"a":"` + strings.Repeat("x", 100) + `"}`
	s := `{"a":1}` + "\n" + long + "\n" + `{"a":2}` + "\n"
	got := collect(t, s, store.FormatJSONLines, Budgets{Chunk: 30, Structured: 500})
	if !slices.Contains(got, long+"\n") {
		t.Errorf("Split() = %q, want the long line whole", got)
	}
}

func TestJSONLineSplitsAboveTheStructuredBudget(t *testing.T) {
	long := `{"a":"` + strings.Repeat("x", 100) + `"}`
	s := `{"a":1}` + "\n" + long + "\n" + `{"a":2}` + "\n"
	got := collect(t, s, store.FormatJSONLines, Budgets{Chunk: 30, Structured: 40})
	if slices.Contains(got, long+"\n") {
		t.Error("Split() kept a line above the structured budget whole")
	}
	if w := widest(got); w > 30 {
		t.Errorf("widest chunk = %d, want <= 30", w)
	}
}

func TestJSONLinesSkipBlankLines(t *testing.T) {
	got := collect(t, `{"a":1}`+"\n\n\n"+`{"a":2}`+"\n", store.FormatJSONLines, Budgets{Chunk: 100, Structured: 100})
	if len(got) != 1 {
		t.Fatalf("Split() = %q, want one chunk", got)
	}
	if strings.Contains(got[0], "\n\n") {
		t.Errorf("chunk %q kept a blank line", got[0])
	}
}

// --- reading ---

type failingReader struct {
	head string
	err  error
}

func (f *failingReader) Read(p []byte) (int, error) {
	if f.head != "" {
		n := copy(p, f.head)
		f.head = f.head[n:]
		return n, nil
	}
	return 0, f.err
}

func TestAReadThatFailsEndsTheSequenceWithItsError(t *testing.T) {
	want := errors.New("disk gone")
	for _, f := range []store.Format{store.FormatText, store.FormatJSONLines} {
		var got error
		for _, err := range Split(&failingReader{head: strings.Repeat("a ", 100), err: want}, f, Budgets{Chunk: 10, Structured: 10}) {
			if err != nil {
				got = err
			}
		}
		if !errors.Is(got, want) {
			t.Errorf("format %d: Split() = %v, want %v", f, got, want)
		}
	}
}

func TestSplitStopsWhenTheCallerStops(t *testing.T) {
	// A range function that keeps calling yield after the body breaks makes
	// the runtime panic, so this covers every path that propagates the stop.
	cases := []struct {
		content string
		format  store.Format
	}{
		{strings.Repeat("Bob works on localization. Jane works on billing! ", 200), store.FormatText},
		{turns(40, 20), store.FormatJSON},
		{strings.Repeat(`{"a":1}`+"\n", 40), store.FormatJSONLines},
	}
	for _, c := range cases {
		n := 0
		for range Split(strings.NewReader(c.content), c.format, Budgets{Chunk: 30, Structured: 30}) {
			n++
			if n == 2 {
				break
			}
		}
		if n != 2 {
			t.Errorf("format %d: saw %d chunks before the break, want 2", c.format, n)
		}
	}
}

var _ io.Reader = (*failingReader)(nil)

func TestInvalidJSONReportsAnError(t *testing.T) {
	cases := []struct {
		name    string
		content string
		format  store.Format
	}{
		{"array element", `[{"a":1},{oops}]`, store.FormatJSON},
		{"array with no closing bracket", `[{"a":1},{"a":2}`, store.FormatJSON},
		{"array that ends after a comma", `[{"a":1},`, store.FormatJSON},
		{"array that ends at its opening bracket", `[`, store.FormatJSON},
		{"two commas", `[1,,2]`, store.FormatJSON},
		{"comma before the first element", `[,1]`, store.FormatJSON},
		{"comma after the last element", `[1,]`, store.FormatJSON},
		{"elements with no comma", `[1 2]`, store.FormatJSON},
		{"content after the array", `[1,2] 3`, store.FormatJSON},
		{"single value", `{oops}`, store.FormatJSON},
		{"one line", `{"a":1}` + "\n" + `{oops}` + "\n", store.FormatJSONLines},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var got error
			for _, err := range Split(strings.NewReader(c.content), c.format, Budgets{Chunk: 50, Structured: 50}) {
				if err != nil {
					got = err
				}
			}
			if !errors.Is(got, ErrInvalidJSON) {
				t.Errorf("Split() = %v, want ErrInvalidJSON", got)
			}
		})
	}
}

func TestAUnitAboveTheStructuredBudgetIsNeverHeldWhole(t *testing.T) {
	// One array element far larger than any budget. Holding it whole to
	// measure it against the structured budget would show up as live heap.
	big := `{"text":"` + strings.Repeat("x", 4<<20) + `"}` // 4MB
	content := `[{"a":1},` + big + `,{"a":2}]`

	live := func() uint64 {
		var ms runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&ms)
		return ms.HeapAlloc
	}
	base := live()

	var peak uint64
	n, widestChunk := 0, 0
	for c, err := range Split(strings.NewReader(content), store.FormatJSON, Budgets{Chunk: 3000, Structured: 3000}) {
		if err != nil {
			t.Fatalf("Split() = %v", err)
		}
		n++
		widestChunk = max(widestChunk, utf8.RuneCountInString(c))
		if n%64 == 0 {
			if now := live(); now > base {
				peak = max(peak, now-base)
			}
		}
	}

	if widestChunk > 3000 {
		t.Errorf("widest chunk = %d, want <= 3000", widestChunk)
	}
	if peak > 1<<20 {
		t.Errorf("live heap grew by %d KB reading a 4MB element, want it bounded by the window", peak/1024)
	}
	t.Logf("chunks: %d, peak live heap above the 4MB input: %d KB", n, peak/1024)
}
