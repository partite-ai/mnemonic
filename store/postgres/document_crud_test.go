package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mnemonic"
	"github.com/partite-ai/mnemonic/page"
	"github.com/partite-ai/mnemonic/store"
)

func TestADocumentIsReadByIdentityAndByTheOneAnApplicationGave(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	id, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{
		ExternalID: "invoice-2026-03", MediaType: "text/markdown",
	}, strings.NewReader("the invoice of March"))
	if err != nil {
		t.Fatalf("Ingest() = %v", err)
	}

	got, err := e.Document(t.Context(), "tenant", id)
	if err != nil {
		t.Fatalf("Document() = %v", err)
	}
	if got.ID != id || got.ExternalID != "invoice-2026-03" || got.MediaType != "text/markdown" {
		t.Errorf("Document() = %+v, want the document that was ingested", got)
	}

	by, err := e.DocumentByExternalID(t.Context(), "tenant", "invoice-2026-03")
	if err != nil {
		t.Fatalf("DocumentByExternalID() = %v", err)
	}
	if by.ID != id {
		t.Errorf("DocumentByExternalID() = %d, want %d", by.ID, id)
	}

	if _, err := e.Document(t.Context(), "tenant", id+1); !errors.Is(err, mnemonic.ErrNotFound) {
		t.Errorf("reading a document that is not there = %v, want ErrNotFound", err)
	}
	if _, err := e.DocumentByExternalID(t.Context(), "tenant", "nothing"); !errors.Is(err, mnemonic.ErrNotFound) {
		t.Errorf("reading an external id that is not there = %v, want ErrNotFound", err)
	}
}

// A speaker comes back as it was written, when it holds only a name and when it
// holds only a role.
func TestADocumentReadsBackItsSpeaker(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	for _, want := range []mnemonic.Speaker{
		{Name: "Caroline", Role: mnemonic.SpeakerExternal},
		{Name: "Caroline"},
		{Role: mnemonic.SpeakerAgent},
	} {
		id, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{Speaker: &want},
			strings.NewReader("a turn"))
		if err != nil {
			t.Fatalf("Ingest() = %v", err)
		}
		got, err := e.Document(t.Context(), "tenant", id)
		if err != nil {
			t.Fatalf("Document() = %v", err)
		}
		if got.Speaker == nil || *got.Speaker != want {
			t.Errorf("Document().Speaker = %+v, want %+v", got.Speaker, want)
		}
	}
}

func TestTheChunksOfADocumentComeBackInOrderAndInPages(t *testing.T) {
	s := open(t)
	e := newEngine(t, s, mnemonic.WithChunkBudget(24))
	var content strings.Builder
	for i := range 6 {
		fmt.Fprintf(&content, "sentence %d of the document. ", i)
	}
	id, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{}, strings.NewReader(content.String()))
	if err != nil {
		t.Fatalf("Ingest() = %v", err)
	}

	whole, err := e.DocumentChunks(t.Context(), "tenant", id, mnemonic.ChunkSearch{})
	if err != nil {
		t.Fatalf("DocumentChunks() = %v", err)
	}
	if len(whole.Records) < 2 || !whole.Last {
		t.Fatalf("the document holds %d chunks, want several in one page", len(whole.Records))
	}
	for i, c := range whole.Records {
		if c.Index != i {
			t.Errorf("chunk %d holds index %d, want them in the order they were cut", i, c.Index)
		}
		if c.Document != id || c.Text == "" {
			t.Errorf("chunk %d = %+v, want its document and its text", i, c)
		}
	}

	// Two at a time reads the same chunks, once each.
	var walked []string
	q := mnemonic.ChunkSearch{Limit: 2}
	for {
		got, err := e.DocumentChunks(t.Context(), "tenant", id, q)
		if err != nil {
			t.Fatalf("DocumentChunks() = %v", err)
		}
		for _, c := range got.Records {
			walked = append(walked, c.Text)
		}
		if got.Last {
			break
		}
		q.Cursor = got.Cursor
		if len(walked) > len(whole.Records) {
			t.Fatal("the pages do not end")
		}
	}
	if len(walked) != len(whole.Records) {
		t.Errorf("the pages read %d chunks, want the %d of the document", len(walked), len(whole.Records))
	}
	for i, text := range walked {
		if text != whole.Records[i].Text {
			t.Errorf("chunk %d of the pages is %q, want %q", i, text, whole.Records[i].Text)
		}
	}

	// The other way round reads them from the end.
	down, err := e.DocumentChunks(t.Context(), "tenant", id,
		mnemonic.ChunkSearch{Order: page.Descending, Limit: 1})
	if err != nil {
		t.Fatalf("DocumentChunks() = %v", err)
	}
	if len(down.Records) != 1 || down.Records[0].Index != len(whole.Records)-1 {
		t.Errorf("the first page down is %+v, want the last chunk of the document", down.Records)
	}

	if _, err := e.DocumentChunks(t.Context(), "tenant", id+1, mnemonic.ChunkSearch{}); !errors.Is(err, mnemonic.ErrNotFound) {
		t.Errorf("the chunks of a document that is not there = %v, want ErrNotFound", err)
	}
}

func TestRemovingADocumentTakesItsChunks(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	id, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{},
		strings.NewReader("the elephant sat down"))
	if err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM chunks`); got == 0 {
		t.Fatal("the ingest wrote no chunk")
	}

	if err := e.DeleteDocument(t.Context(), "tenant", id); err != nil {
		t.Fatalf("DeleteDocument() = %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM documents`); got != 0 {
		t.Errorf("%d documents after a removal, want none", got)
	}
	if got := count(t, s, `SELECT count(*) FROM chunks`); got != 0 {
		t.Errorf("%d chunks after a removal, want the document to have taken them", got)
	}
	if err := e.DeleteDocument(t.Context(), "tenant", id); !errors.Is(err, mnemonic.ErrNotFound) {
		t.Errorf("removing it again = %v, want ErrNotFound", err)
	}
}

// A list that asks for a preview reads the start of the text of each document,
// and one that does not reads none.
func TestAListOfDocumentsReadsAPreviewOfTheText(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	const text = "héllo, the elephant sat down on the small blue chair"
	if _, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{},
		strings.NewReader(text)); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	preview := func(t *testing.T, chars int) mnemonic.Document {
		t.Helper()
		got, err := e.Documents(t.Context(), "tenant", mnemonic.DocumentSearch{Preview: chars})
		if err != nil {
			t.Fatalf("Documents() = %v", err)
		}
		if len(got.Records) != 1 {
			t.Fatalf("Documents() returned %d, want the one that was ingested", len(got.Records))
		}
		return got.Records[0]
	}

	// The count is characters, so a cut never splits a rune.
	short := preview(t, 5)
	if short.Preview != "héllo" {
		t.Errorf("a preview of 5 characters = %q, want %q", short.Preview, "héllo")
	}
	if !short.PreviewTruncated {
		t.Error("a preview of 5 characters does not say that the document has more")
	}
	if got := preview(t, 0); got.Preview != "" || got.PreviewTruncated {
		t.Errorf("a list that asked for no preview read %q, truncated = %v",
			got.Preview, got.PreviewTruncated)
	}
	whole := preview(t, 500)
	if whole.Preview != text {
		t.Errorf("a preview longer than the document = %q, want the whole of it", whole.Preview)
	}
	if whole.PreviewTruncated {
		t.Error("a preview of the whole document says that it has more")
	}
}

// A document cut into several chunks has more text than a preview of its first
// one shows, however long the preview is.
func TestAPreviewOfADocumentOfManyChunksSaysThereIsMore(t *testing.T) {
	s := open(t)
	e := newEngine(t, s, mnemonic.WithChunkBudget(30))
	if _, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{},
		strings.NewReader(strings.Repeat("the elephant sat down. ", 8))); err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	chunks, err := e.Documents(t.Context(), "tenant", mnemonic.DocumentSearch{Preview: 500})
	if err != nil {
		t.Fatalf("Documents() = %v", err)
	}
	if len(chunks.Records) != 1 {
		t.Fatalf("Documents() returned %d, want the one that was ingested", len(chunks.Records))
	}
	got := chunks.Records[0]
	if len(got.Preview) >= 500 {
		t.Fatalf("the preview is %d characters, want the first chunk alone", len(got.Preview))
	}
	if !got.PreviewTruncated {
		t.Error("a preview of the first of several chunks does not say that the document has more")
	}
}

func TestAListOfDocumentsPagesFiltersAndSearches(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	ingest := func(d mnemonic.DocumentInput, text string) mnemonic.DocumentID {
		t.Helper()
		id, err := e.Ingest(t.Context(), "tenant", d, strings.NewReader(text))
		if err != nil {
			t.Fatalf("Ingest() = %v", err)
		}
		return id
	}
	first := ingest(mnemonic.DocumentInput{
		Conversation: "conv-1", Sequence: 1,
		Tags: []mnemonic.Tag{{Key: "user", Value: "bob"}},
	}, "the elephant sat down")
	ingest(mnemonic.DocumentInput{
		Conversation: "conv-1", Sequence: 2,
		Tags: []mnemonic.Tag{{Key: "user", Value: "jane"}},
	}, "the giraffe stood up")
	ingest(mnemonic.DocumentInput{}, "a document of no conversation about an elephant")

	all, err := e.Documents(t.Context(), "tenant", mnemonic.DocumentSearch{})
	if err != nil {
		t.Fatalf("Documents() = %v", err)
	}
	if len(all.Records) != 3 || !all.Last {
		t.Fatalf("Documents() returned %d, want the three that were ingested", len(all.Records))
	}
	if n, err := e.CountDocuments(t.Context(), "tenant", mnemonic.DocumentSearch{}); err != nil || n != 3 {
		t.Errorf("CountDocuments() = %d, %v, want 3", n, err)
	}

	// One page at a time reads each document once.
	var walked []mnemonic.DocumentID
	var q mnemonic.DocumentSearch
	q.Limit = 1
	for {
		got, err := e.Documents(t.Context(), "tenant", q)
		if err != nil {
			t.Fatalf("Documents() = %v", err)
		}
		for _, d := range got.Records {
			walked = append(walked, d.ID)
		}
		if got.Last {
			break
		}
		q.Cursor = got.Cursor
		if len(walked) > 3 {
			t.Fatal("the pages do not end")
		}
	}
	if len(walked) != 3 {
		t.Errorf("the pages read %d documents, want 3", len(walked))
	}

	// The search reads the text of the chunks of a document.
	var find mnemonic.DocumentSearch
	find.Search = "elephant"
	found, err := e.Documents(t.Context(), "tenant", find)
	if err != nil {
		t.Fatalf("Documents() = %v", err)
	}
	if len(found.Records) != 2 {
		t.Errorf("a search for elephant returned %d documents, want the two that say it",
			len(found.Records))
	}
	if n, err := e.CountDocuments(t.Context(), "tenant", find); err != nil || n != 2 {
		t.Errorf("CountDocuments() = %d, %v, want 2", n, err)
	}

	// A conversation and a tag each narrow it.
	var inConv mnemonic.DocumentSearch
	inConv.Conversation = optional.Of(mnemonic.ConversationID("conv-1"))
	if got, err := e.Documents(t.Context(), "tenant", inConv); err != nil || len(got.Records) != 2 {
		t.Errorf("the documents of conv-1 = %d, %v, want 2", len(got.Records), err)
	}
	var tagged mnemonic.DocumentSearch
	tagged.Tag = optional.Of(mnemonic.Tag{Key: "user", Value: "bob"})
	got, err := e.Documents(t.Context(), "tenant", tagged)
	if err != nil {
		t.Fatalf("Documents() = %v", err)
	}
	if len(got.Records) != 1 || got.Records[0].ID != first {
		t.Errorf("the documents tagged user:bob = %v, want the first", got.Records)
	}
	if len(got.Records) == 1 && len(got.Records[0].Tags) != 1 {
		t.Errorf("the document came back with %d tags, want the one it carries", len(got.Records[0].Tags))
	}
}

// writtenFact writes one fact of the first chunk of a document, the way
// extraction writes one.
func writtenFact(t *testing.T, s *Store, doc mnemonic.DocumentID, text string) store.FactID {
	t.Helper()
	var id store.FactID
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		chunks, err := tx.Chunks(ctx, store.DocumentID(doc), store.ChunkSearch{Limit: 1})
		if err != nil {
			return err
		}
		if len(chunks.Records) == 0 {
			return errors.New("the document holds no chunk")
		}
		made, err := putFacts(ctx, tx, chunks.Records[0].ID, store.ScopeID(scopesOf("tenant")[0].ID), []store.FactInput{{
			Text: text, Class: store.ClassWorld, Origin: store.OriginInferred, Tokens: 4,
		}})
		if err != nil {
			return err
		}
		id = made[0]
		return nil
	}); err != nil {
		t.Fatalf("write a fact: %v", err)
	}
	return id
}

// merged marks one fact as replaced by another, the way the merge job does.
func markMerged(t *testing.T, s *Store, fact, into store.FactID) {
	t.Helper()
	if err := s.Write(t.Context(), "tenant", func(ctx context.Context, tx store.WriteTx) error {
		return tx.MarkMerged(ctx, []store.FactMerge{{Fact: fact, Into: into, Reason: "the fuller one"}})
	}); err != nil {
		t.Fatalf("MarkMerged() = %v", err)
	}
}

// factState reads what a fact is, and what replaced it.
func factState(t *testing.T, s *Store, id store.FactID) (store.FactState, store.FactID) {
	t.Helper()
	var held []store.Fact
	if err := s.Read(t.Context(), "tenant", func(ctx context.Context, tx store.ReadTx) error {
		var err error
		held, err = tx.Facts(ctx, []store.FactID{id})
		return err
	}); err != nil {
		t.Fatalf("Facts() = %v", err)
	}
	if len(held) != 1 {
		t.Fatalf("fact %d is not there", id)
	}
	return held[0].State, held[0].MergedInto
}

func TestRemovingADocumentKeepsTheChainOfMergedFactsWhole(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)

	// Three documents, one fact each. The fact of the first was replaced by the
	// fact of the second, and that one by the fact of the third.
	var ids []mnemonic.DocumentID
	var facts []store.FactID
	for i := range 3 {
		id, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{},
			strings.NewReader(fmt.Sprintf("turn %d about the elephant", i)))
		if err != nil {
			t.Fatalf("Ingest() = %v", err)
		}
		ids = append(ids, id)
		facts = append(facts, writtenFact(t, s, id, fmt.Sprintf("the elephant, take %d", i)))
	}
	markMerged(t, s, facts[0], facts[1])
	markMerged(t, s, facts[1], facts[2])

	// The middle document goes. The fact that named its fact now names what
	// replaced that one.
	if err := e.DeleteDocument(t.Context(), "tenant", ids[1]); err != nil {
		t.Fatalf("DeleteDocument() = %v", err)
	}
	if state, into := factState(t, s, facts[0]); state != store.FactMerged || into != facts[2] {
		t.Errorf("the first fact is %q and names %d, want it merged into %d",
			state, into, facts[2])
	}

	// The last document goes. Nothing replaces the first fact any more, so it
	// is a fact of its own again.
	if err := e.DeleteDocument(t.Context(), "tenant", ids[2]); err != nil {
		t.Fatalf("DeleteDocument() = %v", err)
	}
	if state, into := factState(t, s, facts[0]); state != store.FactActive || into != 0 {
		t.Errorf("the first fact is %q and names %d, want it active and naming nothing",
			state, into)
	}
}

func TestRemovingAConversationTakesEveryDocumentOfIt(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)
	for i := range 3 {
		if _, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{
			Conversation: "conv-1", Sequence: int64(i),
		}, strings.NewReader(fmt.Sprintf("turn %d", i))); err != nil {
			t.Fatalf("Ingest() = %v", err)
		}
	}
	other, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{Conversation: "conv-2"},
		strings.NewReader("a turn of another conversation"))
	if err != nil {
		t.Fatalf("Ingest() = %v", err)
	}

	n, err := e.DeleteConversation(t.Context(), "tenant", "conv-1")
	if err != nil {
		t.Fatalf("DeleteConversation() = %v", err)
	}
	if n != 3 {
		t.Errorf("DeleteConversation() removed %d documents, want the three of it", n)
	}
	if got := count(t, s, `SELECT count(*) FROM documents`); got != 1 {
		t.Errorf("%d documents remain, want the one of the other conversation", got)
	}
	if _, err := e.Document(t.Context(), "tenant", other); err != nil {
		t.Errorf("the other conversation lost its document: %v", err)
	}

	// An empty conversation is not an error.
	if n, err := e.DeleteConversation(t.Context(), "tenant", "conv-9"); err != nil || n != 0 {
		t.Errorf("DeleteConversation() of nothing = %d, %v, want 0 and no error", n, err)
	}
}

func TestRemovingAConversationKeepsTheChainOfMergedFactsWhole(t *testing.T) {
	s := open(t)
	e := newEngine(t, s)

	// A fact of a conversation replaced a fact of a document that stands on
	// its own.
	alone, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{},
		strings.NewReader("the elephant, once"))
	if err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	turn, err := e.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{Conversation: "conv-1"},
		strings.NewReader("the elephant, in detail"))
	if err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	first := writtenFact(t, s, alone, "the elephant")
	fuller := writtenFact(t, s, turn, "the elephant, grey")
	markMerged(t, s, first, fuller)

	if n, err := e.DeleteConversation(t.Context(), "tenant", "conv-1"); err != nil || n != 1 {
		t.Fatalf("DeleteConversation() = %d, %v, want the one document of it", n, err)
	}
	// Nothing replaces the fact that stayed, so it is a fact of its own again.
	if state, into := factState(t, s, first); state != store.FactActive || into != 0 {
		t.Errorf("the fact that stayed is %q and names %d, want it active and naming nothing",
			state, into)
	}
	if got := count(t, s, `SELECT count(*) FROM documents`); got != 1 {
		t.Errorf("%d documents remain, want the one that stands alone", got)
	}
}
