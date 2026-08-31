package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/partite-ai/mnemonic/internal/extract"
	"github.com/partite-ai/mnemonic/internal/extract/modelmessages"
)

// An extractArg is one trial of the extraction prompt.
type extractArg struct {
	// Unit is the partition to read from, and Chunk the chunk whose batch to
	// build. The batch is the run of chunks that a planner would pack around
	// that chunk, so what this sends is what an ingest would send.
	Unit  string
	Chunk int64

	// Chunks and Tokens are the budget the batch is packed to.
	Chunks int
	Tokens int

	// Window and WindowTokens are the chunks before the batch that go with it
	// as background, and what they may cost.
	Window       int
	WindowTokens int

	// Prompt writes the whole prompt, and Raw the answer as it arrived.
	Prompt bool
	Raw    bool

	// Dry writes the request that would have been sent and sends nothing.
	Dry bool

	// Text writes the text of each fact and nothing else, one to a line.
	Text bool

	// Width is how wide the tables are written.
	Width int
}

// A turn is one chunk of the store as this command reads it.
type turn struct {
	id     int64
	text   string
	tokens int
	name   string
	role   string
	said   time.Time
}

// errShown stops a dry run once it has written the request. Nothing left the
// process, so there is no answer to read and no failure to report.
var errShown = errors.New("the request was written")

// A shownRequest keeps the request a call would have made, and makes none.
type shownRequest struct {
	method string
	url    string
	body   []byte
}

func (s *shownRequest) RoundTrip(r *http.Request) (*http.Response, error) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, err
	}
	s.method, s.url, s.body = r.Method, r.URL.String(), body
	return nil, errShown
}

// write writes the request that was kept: the JSON of it when raw is set, and
// the prompt as a person reads it otherwise.
//
// The readable form is rendered from the request that was built and not from a
// second copy of the prompt, so what it shows is what would have been sent.
func (s *shownRequest) write(raw bool) error {
	fmt.Printf("%s %s\n", s.method, s.url)
	if raw {
		var pretty bytes.Buffer
		if json.Indent(&pretty, s.body, "", "  ") != nil {
			pretty.Write(s.body)
		}
		fmt.Println(pretty.String())
		return nil
	}

	var held struct {
		Model     string `json:"model"`
		Effort    string `json:"reasoning_effort"`
		Verbosity string `json:"verbosity"`
		CacheKey  string `json:"prompt_cache_key"`
		Cache     any    `json:"prompt_cache_options"`
		Messages  []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
		Format struct {
			Schema struct {
				Name   string          `json:"name"`
				Strict bool            `json:"strict"`
				Schema json.RawMessage `json:"schema"`
			} `json:"json_schema"`
		} `json:"response_format"`
	}
	if err := json.Unmarshal(s.body, &held); err != nil {
		return fmt.Errorf("read the request that was built: %w", err)
	}

	fmt.Printf("model %s", held.Model)
	if held.Effort != "" {
		fmt.Printf("  reasoning_effort %s", held.Effort)
	}
	if held.Verbosity != "" {
		fmt.Printf("  verbosity %s", held.Verbosity)
	}
	if held.Cache != nil {
		fmt.Printf("  prompt_cache_key %s", held.CacheKey)
	}
	fmt.Println()

	for i, m := range held.Messages {
		var text string
		if json.Unmarshal(m.Content, &text) == nil {
			fmt.Printf("\n──── message %d of %d: %s, %d chars ────\n\n%s\n",
				i+1, len(held.Messages), m.Role, utf8.RuneCountInString(text), text)
			continue
		}
		var parts []map[string]any
		if err := json.Unmarshal(m.Content, &parts); err != nil {
			return fmt.Errorf("read the content of a message: %w", err)
		}
		for j, part := range parts {
			text, _ := part["text"].(string)
			var marks []string
			for name, value := range part {
				if name == "text" || name == "type" {
					continue
				}
				held, _ := json.Marshal(value)
				marks = append(marks, name+" "+string(held))
			}
			sort.Strings(marks)
			mark := ""
			if len(marks) > 0 {
				mark = ", " + strings.Join(marks, ", ")
			}
			fmt.Printf("\n──── message %d of %d: %s, part %d of %d, %d chars%s ────\n\n%s\n",
				i+1, len(held.Messages), m.Role, j+1, len(parts),
				utf8.RuneCountInString(text), mark, text)
		}
	}

	fmt.Printf("\n──── answer schema: %s, strict %v ────\n\n", held.Format.Schema.Name, held.Format.Schema.Strict)
	var pretty bytes.Buffer
	if json.Indent(&pretty, held.Format.Schema.Schema, "", "  ") != nil {
		pretty.Write(held.Format.Schema.Schema)
	}
	fmt.Println(pretty.String())
	return nil
}

// tryExtraction opens the store and reads one batch of it into facts.
func tryExtraction(ctx context.Context, o options, arg extractArg) error {
	// The trial calls the model itself and writes nothing, so its engine takes
	// no work.
	o.withoutWork = true
	s := &server{o: o, out: json.NewEncoder(os.Stdout), stop: make(chan struct{})}
	defer s.shut()
	if err := s.open(ctx, openArg{DB: o.db}); err != nil {
		return err
	}
	return s.extractOnce(ctx, arg)
}

// extractOnce builds the batch that holds one chunk, sends it to the
// extraction model, and writes what came back.
//
// It is the tool for working on the prompt: a run reads real content out of a
// store, sends the request an ingest would send, and writes the facts the
// model answered with. It writes nothing to the store.
func (s *server) extractOnce(ctx context.Context, arg extractArg) error {
	if _, err := s.ready(); err != nil {
		return err
	}
	conversation, err := s.conversationOf(arg.Unit, arg.Chunk)
	if err != nil {
		return err
	}
	held, err := s.turnsOf(arg.Unit, conversation, arg.Chunk)
	if err != nil {
		return err
	}
	if len(held) == 0 {
		return fmt.Errorf("no chunk %d in %s", arg.Chunk, arg.Unit)
	}

	batch, before := packAround(held, arg.Chunk, arg.Chunks, arg.Tokens, arg.Window, arg.WindowTokens)
	req := modelmessages.Request{Instructions: extract.Instructions(), Agent: s.o.agent}
	for i, c := range before {
		req.Background = append(req.Background, callChunk(fmt.Sprintf("c%d", i+1), c))
	}
	for i, c := range batch {
		req.Source = append(req.Source, callChunk(fmt.Sprintf("c%d", len(before)+i+1), c))
	}

	spent := 0
	for _, c := range batch {
		spent += c.tokens
	}
	if !arg.Text {
		fmt.Printf("batch: %d chunks (%d..%d), %d tokens, %d background, model %s effort %q\n\n",
			len(batch), batch[0].id, batch[len(batch)-1].id, spent, len(before),
			s.o.extractModel, s.o.effort)
	}

	shown := &shownRequest{}
	if arg.Dry {
		s.o.recorder = shown
	}
	model, err := extractionModel(s.o)
	if err != nil {
		return err
	}
	if model == nil {
		return fmt.Errorf("no extraction model: set -extract-model")
	}
	answer, err := extract.AskFacts(ctx, model, req)
	if arg.Dry {
		if !errors.Is(err, errShown) {
			return err
		}
		return shown.write(arg.Raw)
	}
	if arg.Prompt {
		fmt.Println("=== instructions")
		fmt.Println(req.Instructions)
		fmt.Println("=== input")
		fmt.Println(answer.Input)
		fmt.Println()
	}
	if err != nil {
		return err
	}
	if arg.Raw {
		var pretty bytes.Buffer
		if err := json.Indent(&pretty, answer.Raw, "", "  "); err != nil {
			return err
		}
		fmt.Println(pretty.String())
	} else if arg.Text {
		for _, f := range answer.Facts {
			fmt.Println(f.Text)
		}
		return nil
	} else {
		writeClaims(answer.Claims, answer.Facts, arg.Width)
		if len(answer.Claims) > 0 {
			fmt.Println()
		}
		writeFacts(answer.Facts, arg.Width)
	}
	fmt.Printf("\n%d claims, %d of them in no fact. %d facts, %d temporal. %d tokens in (%d cached), %d out.\n",
		len(answer.Claims), dropped(answer.Claims, answer.Facts),
		len(answer.Facts), temporalCount(answer.Facts),
		answer.Usage.Input, answer.Usage.Cached, answer.Usage.Output)
	return nil
}

// conversationOf returns the conversation of one chunk of a unit, which is
// empty for a document that belongs to none. A chunk of another unit is not
// found: units share one database, and a chunk identity names a chunk of any
// of them.
func (s *server) conversationOf(unit string, chunk int64) (string, error) {
	if s.counts == nil {
		return "", fmt.Errorf("no store is open")
	}
	var conversation string
	err := s.counts.QueryRow(`
        SELECT d.conversation FROM chunks c
        JOIN documents d ON d.id = c.document_id
        JOIN partitions p ON p.id = d.partition_id
        WHERE c.id = ? AND p.key = ?`, chunk, string(partitionOf(unit))).Scan(&conversation)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("no chunk %d in %s", chunk, unit)
	}
	if err != nil {
		return "", fmt.Errorf("read the conversation of chunk %d: %w", chunk, err)
	}
	return conversation, nil
}

// turnsOf returns the chunks of one conversation of a unit in the order they
// were said, and the chunks of one document for a document that belongs to no
// conversation.
//
// A conversation is named by the application and two units can use one name,
// so the conversation is read within its unit. The document of a chunk that
// belongs to no conversation needs no such narrowing: conversationOf already
// found that chunk within the unit.
func (s *server) turnsOf(unit, conversation string, chunk int64) ([]turn, error) {
	query := `
        SELECT c.id, c.text, c.tokens, ifnull(d.speaker_name, ''),
               ifnull(d.speaker_role, ''), d.said_at
        FROM chunks c JOIN documents d ON d.id = c.document_id
        WHERE d.conversation = ? AND d.conversation <> ''
          AND d.partition_id = (SELECT id FROM partitions WHERE key = ?)
        ORDER BY d.sequence, c.idx`
	args := []any{conversation, string(partitionOf(unit))}
	if conversation == "" {
		query = `
        SELECT c.id, c.text, c.tokens, ifnull(d.speaker_name, ''),
               ifnull(d.speaker_role, ''), d.said_at
        FROM chunks c JOIN documents d ON d.id = c.document_id
        WHERE c.document_id = (SELECT document_id FROM chunks WHERE id = ?)
        ORDER BY c.idx`
		args = []any{chunk}
	}
	rows, err := s.counts.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("read the chunks of a conversation: %w", err)
	}
	defer rows.Close()

	var out []turn
	for rows.Next() {
		var t turn
		var said string
		if err := rows.Scan(&t.id, &t.text, &t.tokens, &t.name, &t.role, &said); err != nil {
			return nil, err
		}
		t.said, _ = time.Parse("2006-01-02 15:04:05.999999999-07:00", said)
		out = append(out, t)
	}
	return out, rows.Err()
}

// packAround returns the batch that holds one chunk and the chunks before it
// that go with it as background.
//
// It packs the way a planner does: a batch takes the chunks of one
// conversation in the order they were said, and the chunk that meets a budget
// is the last of its batch.
func packAround(held []turn, chunk int64, chunks, tokens, window, windowTokens int) (batch, before []turn) {
	var open []turn
	spent := 0
	for _, c := range held {
		open = append(open, c)
		spent += c.tokens
		if inBatch(open, chunk) && (len(open) >= chunks || spent >= tokens) {
			break
		}
		if len(open) >= chunks || spent >= tokens {
			open, spent = nil, 0
		}
	}
	if len(open) == 0 {
		return nil, nil
	}
	// The window is the chunks before the batch, nearest first as the store
	// returns them, and it stops at the budget it is given.
	at := 0
	for i, c := range held {
		if c.id == open[0].id {
			at = i
			break
		}
	}
	spent = 0
	for i := at - 1; i >= 0 && len(before) < max(window-1, 0); i-- {
		if windowTokens > 0 && spent+held[i].tokens > windowTokens {
			break
		}
		spent += held[i].tokens
		before = append([]turn{held[i]}, before...)
	}
	return open, before
}

// inBatch reports whether a run of chunks holds one chunk.
func inBatch(open []turn, chunk int64) bool {
	for _, c := range open {
		if c.id == chunk {
			return true
		}
	}
	return false
}

// callChunk turns one chunk of the store into one chunk of a call.
func callChunk(id string, c turn) modelmessages.Chunk {
	role := modelmessages.RoleExternal
	if c.role == "agent" {
		role = modelmessages.RoleAgent
	}
	return modelmessages.Chunk{
		ID:       id,
		Text:     c.text,
		Speaker:  modelmessages.Speaker{Name: c.name, Role: role},
		Observed: c.said,
	}
}

// dropped is how many claims of the inventory no fact names.
func dropped(claims []modelmessages.Claim, facts []modelmessages.Fact) int {
	held := make(map[string]bool, len(claims))
	for _, f := range facts {
		for _, id := range f.Claims {
			held[id] = true
		}
	}
	n := 0
	for _, c := range claims {
		if !held[c.ID] {
			n++
		}
	}
	return n
}

// temporalCount is how many of the facts hold a span.
func temporalCount(facts []modelmessages.Fact) int {
	n := 0
	for _, f := range facts {
		if !f.Start.IsZero() || !f.End.IsZero() {
			n++
		}
	}
	return n
}

// writeClaims writes the inventory the model wrote before it wrote any fact,
// with the facts that each claim reached.
//
// A claim that no fact names is what the answer left behind, so the column
// that names the facts is the one to read: the prompt asks for every claim to
// be placed, and this is where a claim that was not shows.
func writeClaims(claims []modelmessages.Claim, facts []modelmessages.Fact, width int) {
	if len(claims) == 0 {
		return
	}
	in := make(map[string][]string, len(claims))
	for i, f := range facts {
		for _, id := range f.Claims {
			in[id] = append(in[id], fmt.Sprint(i+1))
		}
	}
	rows := make([][]string, 0, len(claims))
	for _, c := range claims {
		held := strings.Join(in[c.ID], ", ")
		if held == "" {
			held = "—"
		}
		rows = append(rows, []string{c.ID, c.Chunk, held, c.Text})
	}
	writeTable([]string{"claim", "chunk", "facts", "text"}, rows, width)
}

// writeFacts writes the facts as a table, one row for each, with the claims it
// holds, the chunks it came from and how it sits in time.
func writeFacts(facts []modelmessages.Fact, width int) {
	rows := make([][]string, 0, len(facts))
	for i, f := range facts {
		rows = append(rows, []string{
			fmt.Sprint(i + 1),
			strings.Join(f.Claims, ", "),
			strings.Join(f.Sources, ", "),
			f.Text + " " + span(f),
		})
	}
	writeTable([]string{"#", "claims", "sources", "fact"}, rows, width)
}

// writeTable writes rows under a head. Every column but the last is as wide as
// what it holds, and the last takes the width that is left, wrapped over as
// many lines as it needs.
func writeTable(head []string, rows [][]string, width int) {
	n := len(head)
	w := make([]int, n)
	for c := range w {
		w[c] = utf8.RuneCountInString(head[c])
		if c == n-1 {
			continue
		}
		for _, r := range rows {
			w[c] = max(w[c], utf8.RuneCountInString(r[c]))
		}
	}
	// Each column costs its width and the two spaces beside it, and each of
	// the n+1 borders costs one.
	spent := n + 1
	for c := 0; c < n-1; c++ {
		spent += w[c] + 2
	}
	w[n-1] = max(width-spent-2, 20)

	line := func(l, m, r string) string {
		parts := make([]string, n)
		for c := range parts {
			parts[c] = strings.Repeat("─", w[c]+2)
		}
		return l + strings.Join(parts, m) + r
	}
	cells := func(r []string) string {
		parts := make([]string, n)
		for c := range parts {
			pad := w[c] - utf8.RuneCountInString(r[c])
			parts[c] = " " + r[c] + strings.Repeat(" ", max(pad, 0)) + " "
		}
		return "│" + strings.Join(parts, "│") + "│"
	}

	out := os.Stdout
	fmt.Fprintln(out, line("┌", "┬", "┐"))
	fmt.Fprintln(out, cells(head))
	for _, r := range rows {
		fmt.Fprintln(out, line("├", "┼", "┤"))
		for i, held := range wrap(r[n-1], w[n-1]) {
			held := append(append([]string{}, r[:n-1]...), held)
			if i > 0 {
				for c := range held[:n-1] {
					held[c] = ""
				}
			}
			fmt.Fprintln(out, cells(held))
		}
	}
	fmt.Fprintln(out, line("└", "┴", "┘"))
}

// wrap breaks a text into lines of at most width, on the spaces between words.
// A word longer than the width takes a line of its own rather than being cut.
func wrap(s string, width int) []string {
	var out []string
	var held []string
	spent := 0
	for _, word := range strings.Fields(s) {
		n := utf8.RuneCountInString(word)
		if len(held) > 0 && spent+1+n > width {
			out = append(out, strings.Join(held, " "))
			held, spent = nil, 0
		}
		if len(held) > 0 {
			spent++
		}
		held = append(held, word)
		spent += n
	}
	if len(held) > 0 {
		out = append(out, strings.Join(held, " "))
	}
	if len(out) == 0 {
		return []string{""}
	}
	return out
}

// span says how a fact sits in time, as the table writes it.
func span(f modelmessages.Fact) string {
	const day = "2006-01-02"
	switch {
	case f.Start.IsZero() && f.End.IsZero():
		return "(timeless)"
	case f.End.IsZero():
		return "(temporal, " + f.Start.Format(day) + ")"
	case f.Start.Equal(f.End):
		return "(temporal, " + f.Start.Format(day) + ")"
	default:
		return "(temporal, " + f.Start.Format(day) + " → " + f.End.Format(day) + ")"
	}
}
