package modelmessages

import (
	"regexp"
	"strings"

	"github.com/partite-ai/mnemonic/provider/jsonschema"
	"github.com/partite-ai/mnemonic/provider/model"
)

// The names of the schemas, for services that ask for one.
const (
	consolidationName = "consolidation"
	mergeName         = "merge"
	splitName         = "split"
)

// consolidationSchema returns the JSON schema of a consolidation answer. Every
// field is
// required and no other field is allowed, which is what a service needs to hold a
// model to the shape exactly.
//
// The answer is one entry for each new fact, holding the actions to take for
// it. The shape follows the instructions, which work through the facts one at a
// time, so a model writes its answer in the order it decides it.
//
// The fields that a kind of action does not use come back empty: an amend
// writes no topic, and an ignore writes no text.
func consolidationSchema() jsonschema.Object {
	disposition := jsonschema.Object{
		{Name: "fact_id", Value: str("The id of the new fact.")},
		{Name: "actions", Value: map[string]any{
			"type":        "array",
			"description": "What to do for this fact. At least one.",
			"items":       actionSchema(),
		}},
	}
	properties := jsonschema.Object{
		{Name: "fact_dispositions", Value: map[string]any{
			"type":        "array",
			"description": "One entry for each new fact, in the order the facts were given.",
			"items": map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"properties":           disposition,
				"required":             disposition.Names(),
			},
		}},
	}
	return properties
}

// actionSchema returns the schema of one action: one shape for each kind, so
// that an action holds the fields of its kind and no others.
//
// One shape with a kind and every field of every kind would let a model write
// a topic on an amendment, and would cost an empty value for each field the
// kind does not use on every action it writes.
func actionSchema() map[string]any {
	return map[string]any{"anyOf": []map[string]any{
		kind(ActionEdit,
			"Changes the text of an observation in place and leaves the rest of it.",
			jsonschema.Object{
				{Name: "observation_id", Value: str("The observation to change.")},
				{Name: "edits", Value: map[string]any{
					"type": "array",
					"description": "The changes to make, in order. Leave it empty " +
						"where the observation already says what the fact says: the " +
						"observation then holds the fact and its text does not change.",
					"items": editSchema(),
				}},
			}),
		kind(ActionCreate,
			"Opens an observation for a thing that no observation collects the facts about.",
			jsonschema.Object{
				{Name: "observation_id", Value: str("An id of your own, beginning with CREATED.")},
				{Name: "topic", Value: str("The one thing it is about. It can never change.")},
				{Name: "text", Value: str("The claim.")},
			}),
		kind(ActionMerge,
			"Joins observations that collect the facts about one thing.",
			jsonschema.Object{
				{Name: "observation_id", Value: str("The observation to keep.")},
				{Name: "merged_observation_ids", Value: map[string]any{
					"type":        "array",
					"items":       map[string]any{"type": "string"},
					"description": "The observations to fold into it. Their facts come with them.",
				}},
				{Name: "text", Value: str("A text that says everything they all said.")},
			}),
	}}
}

// editSchema returns the shape of one change to the text of an observation:
// one shape for each operation, so that a change holds the fields it uses and
// no others.
func editSchema() map[string]any {
	return map[string]any{"anyOf": []map[string]any{
		operation(EditAppend, "Adds text to the end.",
			jsonschema.Object{{Name: "text", Value: str("The text to add.")}}),
		operation(EditInsert,
			"Writes text at an anchor, in front of before or behind after.",
			jsonschema.Object{
				{Name: "before", Value: str("The text to write in front of. Empty when after is filled.")},
				{Name: "after", Value: str("The text to write behind. Empty when before is filled.")},
				{Name: "text", Value: str("The text to write.")},
			}),
		operation(EditSubstitute, "Writes over the text of old, and leaves the rest.",
			jsonschema.Object{
				{Name: "old", Value: str("The text to write over, copied exactly as the observation writes it.")},
				{Name: "new", Value: str("What to write in its place.")},
			}),
		operation(EditCut, "Removes text.",
			jsonschema.Object{
				{Name: "match_text", Value: str("The text to remove, copied exactly as the observation writes it.")},
			}),
		operation(EditRewrite,
			"Writes the whole text again, where so much of it is wrong that changing "+
				"it in place would take more changes than writing it out.",
			jsonschema.Object{
				{Name: "text", Value: str("The whole new text. It must still say everything the " +
					"facts under the observation say.")},
			}),
	}}
}

// operation returns the shape of one edit operation. The operation names
// itself before it writes its fields, so that a model states what it is doing
// and then does it.
func operation(op EditOp, what string, fields jsonschema.Object) map[string]any {
	properties := jsonschema.Object{
		{Name: "op", Value: map[string]any{
			"type":        "string",
			"enum":        []string{string(op)},
			"description": what,
		}},
	}
	properties = append(properties, fields...)
	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties":           properties,
		"required":             properties.Names(),
	}
}

// kind returns the shape of one kind of action: the name of the kind, the
// reason every action carries, and the fields this kind uses.
//
// The kind and the reason come before the fields, so that a model settles what
// it is doing and why before it writes the text that does it.
func kind(name ActionKind, what string, fields jsonschema.Object) map[string]any {
	properties := jsonschema.Object{
		{Name: "type", Value: map[string]any{
			"type":        "string",
			"enum":        []string{string(name)},
			"description": what,
		}},
		{Name: "reason", Value: str("One sentence saying why this fact leads to this action.")},
	}
	properties = append(properties, fields...)
	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties":           properties,
		"required":             properties.Names(),
	}
}

// splitSchema returns the JSON schema of an answer to a split call.
func splitSchema() jsonschema.Object {
	observation := jsonschema.Object{
		{Name: "topic", Value: str("The one thing it is about.")},
		{Name: "text", Value: str("Everything the observation said about that thing, word for word.")},
		{Name: "source_facts", Value: map[string]any{
			"type":        "array",
			"items":       map[string]any{"type": "string"},
			"description": "The ids of the facts it holds.",
		}},
	}
	properties := jsonschema.Object{
		{Name: "split", Value: map[string]any{
			"type": "boolean",
			"description": "True when the observation covers topics that can each " +
				"stand on their own.",
		}},
		{Name: "reason", Value: str("Why it can be split, or why it cannot.")},
		{Name: "observations", Value: map[string]any{
			"type": "array",
			"description": "The observations that take its place. Empty when split " +
				"is false.",
			"items": map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"properties":           observation,
				"required":             observation.Names(),
			},
		}},
	}
	return properties
}

// mergeSchema returns the JSON schema of an answer to a merge call.
func mergeSchema() jsonschema.Object {
	properties := jsonschema.Object{
		{Name: "merge", Value: map[string]any{
			"type":        "boolean",
			"description": "True when one text can carry everything both say.",
		}},
		{Name: "text", Value: str("The merged text. Empty when merge is false.")},
		{Name: "reason", Value: str("Why they are one claim, or why they are two.")},
	}
	return properties
}

func str(description string) map[string]any {
	return map[string]any{"type": "string", "description": description}
}

// A ConsolidationAnswer is the shape a model returns for a consolidation call.
type ConsolidationAnswer struct {
	Dispositions []disposition `json:"fact_dispositions"`
}

// A disposition is what one new fact leads to.
type disposition struct {
	Fact    string   `json:"fact_id"`
	Actions []action `json:"actions"`
}

// An action is one thing to do for one fact. The fields its kind does not use
// come back empty.
type action struct {
	Type        string   `json:"type"`
	Reason      string   `json:"reason"`
	Observation string   `json:"observation_id"`
	Topic       string   `json:"topic"`
	Text        string   `json:"text"`
	Edits       []edit   `json:"edits"`
	Merged      []string `json:"merged_observation_ids"`
}

// An edit is one change to the text of an observation.
type edit struct {
	Op     string `json:"op"`
	Match  string `json:"match_text"`
	Old    string `json:"old"`
	New    string `json:"new"`
	Before string `json:"before"`
	After  string `json:"after"`
	Text   string `json:"text"`
}

// A MergeAnswer is the shape a model returns for a merge call.
type MergeAnswer struct {
	Merge  bool   `json:"merge"`
	Text   string `json:"text"`
	Reason string `json:"reason"`
}

// Read returns the answer as the disposition of each fact.
//
// An action that does not hold what its kind needs is dropped: an amend with no
// text writes nothing, and a merge that folds in no observation joins nothing.
// A disposition that is left with no action is dropped with them, which leaves
// its fact pending for a later batch. Mnemonic checks every id that an action
// names against the records it was given, so an id that names nothing costs one
// dropped action and nothing else.
func (a ConsolidationAnswer) Read() Response {
	var out Response
	for _, d := range a.Dispositions {
		fact := strings.TrimSpace(d.Fact)
		if fact == "" {
			continue
		}
		held := Disposition{Fact: fact}
		for _, act := range d.Actions {
			if read, ok := readActionJSON(act); ok {
				held.Actions = append(held.Actions, read)
			}
		}
		if len(held.Actions) == 0 {
			continue
		}
		out.Dispositions = append(out.Dispositions, held)
	}
	return out
}

// readConsolidationAction turns one action of an answer into one mnemonic runs, and reports
// whether it holds what its kind needs.
func readActionJSON(act action) (Action, bool) {
	out := Action{
		Kind:        ActionKind(strings.ToLower(strings.TrimSpace(act.Type))),
		Reason:      strings.TrimSpace(act.Reason),
		Observation: strings.TrimSpace(act.Observation),
		Topic:       strings.TrimSpace(act.Topic),
		Text:        strings.TrimSpace(act.Text),
		Merged:      keptIDs(act.Merged),
	}
	switch out.Kind {
	case ActionEdit:
		for _, e := range act.Edits {
			if read, ok := readEdit(e); ok {
				out.Edits = append(out.Edits, read)
			}
		}
		return out, out.Observation != ""
	case ActionCreate:
		return out, out.Text != ""
	case ActionMerge:
		return out, out.Observation != "" && len(out.Merged) > 0 && out.Text != ""
	}
	return out, false
}

// readEdit turns one change of an answer into one mnemonic makes, and reports
// whether it holds what its operation needs.
func readEdit(e edit) (Edit, bool) {
	out := Edit{
		Op:     EditOp(strings.ToLower(strings.TrimSpace(e.Op))),
		Match:  strings.TrimSpace(e.Match),
		Old:    strings.TrimSpace(e.Old),
		New:    strings.TrimSpace(e.New),
		Before: strings.TrimSpace(e.Before),
		After:  strings.TrimSpace(e.After),
		Text:   strings.TrimSpace(e.Text),
	}
	switch out.Op {
	case EditAppend, EditRewrite:
		return out, out.Text != ""
	case EditInsert:
		return out, out.Text != "" && (out.Before != "" || out.After != "")
	case EditSubstitute:
		return out, out.Old != "" && out.New != ""
	case EditCut:
		return out, out.Match != ""
	}
	return out, false
}

// ids returns the ids given, without the empty ones.
func keptIDs(in []string) []string {
	out := make([]string, 0, len(in))
	for _, id := range in {
		if id = strings.TrimSpace(id); id != "" {
			out = append(out, id)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// A SplitAnswer is the shape a model returns for a split call.
type SplitAnswer struct {
	Split        bool   `json:"split"`
	Reason       string `json:"reason"`
	Observations []struct {
		Topic       string   `json:"topic"`
		Text        string   `json:"text"`
		SourceFacts []string `json:"source_facts"`
	} `json:"observations"`
}

// Read returns the answer of a split call.
//
// An answer that splits and writes fewer than two observations keeps the
// observation whole: one observation in the place of one observation moves
// nothing and would cost the text a rewrite.
func (a SplitAnswer) Read() Split {
	out := Split{Reason: a.Reason}
	for _, o := range a.Observations {
		text := strings.TrimSpace(o.Text)
		if text == "" {
			continue
		}
		out.Observations = append(out.Observations, NewObservation{
			Topic: strings.TrimSpace(o.Topic),
			Text:  text,
			Facts: keptIDs(o.SourceFacts),
		})
	}
	out.Split = a.Split && len(out.Observations) > 1
	if !out.Split {
		out.Observations = nil
	}
	return out
}

// splitInput returns the observation a split call reads, with the facts under
// it.
func splitInput(req SplitRequest) string {
	var b strings.Builder
	if req.Guidance != "" {
		b.WriteString(req.Guidance)
		b.WriteString("\n\n")
	}
	b.WriteString("<" + tagObservation + ` topic="`)
	b.WriteString(attribute(req.Observation.Topic))
	b.WriteString(`" source_facts="`)
	b.WriteString(attribute(strings.Join(req.Observation.Facts, ", ")))
	b.WriteString(`">`)
	b.WriteString(escapeTags(req.Observation.Text))
	b.WriteString("</" + tagObservation + ">\n\n")
	for _, f := range req.Facts {
		writeFact(&b, tagExistingFact, f)
	}
	return strings.TrimRight(b.String(), "\n")
}

// Read returns the answer of a merge call. An answer that merges and writes
// no text keeps both observations, because a merge with no text would lose what
// both of them said.
func (a MergeAnswer) Read() Merge {
	out := Merge{
		Merge:  a.Merge && strings.TrimSpace(a.Text) != "",
		Text:   strings.TrimSpace(a.Text),
		Reason: a.Reason,
	}
	return out
}

// consolidationInput returns the part of a consolidation prompt that changes with each
// call: what the scope asks for, the observations the new facts belong to, the
// facts those observations were built from, and the new facts themselves.
//
// It is separate from the instructions, which are the same for every call of
// one shape. A service that caches a prompt caches those and pays for these
// each time.
//
// An observation is written with its topic and its text. The facts under it are
// not written: a call reads one fact against what the observations say, and
// the facts they were built from are two thirds of a prompt that decides
// nothing.
func consolidationInput(req Request) string {
	var b strings.Builder
	if req.Guidance != "" {
		b.WriteString("What this scope attends to, which takes precedence over the\n")
		b.WriteString("general rules above:\n\n")
		b.WriteString(req.Guidance)
		b.WriteString("\n\n")
	}

	for _, o := range req.Observations {
		b.WriteString("<" + tagObservation + ` id="`)
		b.WriteString(attribute(o.Key))
		b.WriteString(`" topic="`)
		b.WriteString(attribute(o.Topic))
		b.WriteString(`">`)
		b.WriteString(escapeTags(o.Text))
		b.WriteString("</" + tagObservation + ">\n")
	}
	if len(req.Observations) > 0 {
		b.WriteString("\n")
	}

	for _, f := range req.Facts {
		writeFact(&b, tagNewFact, f)
	}
	return strings.TrimRight(b.String(), "\n")
}

// mergeInput returns the two texts that a merge call compares, each in a tag
// of its own. The message holds the two texts and nothing else.
func mergeInput(req MergeRequest) string {
	var b strings.Builder
	for _, o := range []Observation{req.A, req.B} {
		b.WriteString("<" + tagMergeObservation + ` id="`)
		b.WriteString(attribute(o.Key))
		b.WriteString(`">`)
		b.WriteString(escapeTags(o.Text))
		b.WriteString("</" + tagMergeObservation + ">\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// writeFact writes one fact as the call reads it: its id, the day the content
// that states it was said, and the claim.
//
// The period of a fact is not written. A fact states its own time in its words,
// with the day those words were said against added to them — "yesterday, as of
// Monday, 8 May 2023" — so the text carries the time and the dates beside it
// only repeated it in another form. Three date fields on one line asked a model
// to tell them apart before it could use any of them.
//
// A fact that a participant stated carries a stated attribute, and a fact that
// extraction concluded carries none.
func writeFact(b *strings.Builder, tag string, f Fact) {
	b.WriteString("<")
	b.WriteString(tag)
	b.WriteString(` id="`)
	b.WriteString(attribute(f.Key))
	b.WriteString(`"`)
	if !f.Observed.IsZero() {
		b.WriteString(` observed="`)
		b.WriteString(f.Observed.Format("Monday, January 2 2006"))
		b.WriteString(`"`)
	}
	if f.Origin == OriginStated {
		b.WriteString(` stated="true"`)
	}
	b.WriteString(">")
	b.WriteString(escapeTags(f.Text))
	b.WriteString("</")
	b.WriteString(tag)
	b.WriteString(">\n")
}

// The tags that the messages of the calls are built from. A message writes a
// tag by one of these names and by no other, and ourTags is built from the
// same list, so every tag a message writes is a tag that escapeTags covers.
const (
	tagObservation      = "existing_observation"
	tagExistingFact     = "existing_fact"
	tagNewFact          = "new_fact"
	tagMergeObservation = "observation"
)

// ourTags matches a tag that a message is built from, opening or closing. It
// reads any case, because a model reads a tag by its name and not by the case a
// text wrote it in.
var ourTags = regexp.MustCompile(`(?i)<(/?)(` +
	strings.Join([]string{tagObservation, tagExistingFact, tagNewFact, tagMergeObservation}, "|") + `)`)

// escapeTags takes the bite out of a tag of ours that appears in text.
//
// The text of a fact is what a model wrote from content, and an observation is
// written from facts, so either can hold the tags this message is made of. A
// closing tag inside one would end it early and leave the rest reading as
// something mnemonic never wrote. The shape of the message is mnemonic's,
// whatever the content says.
func escapeTags(text string) string {
	return ourTags.ReplaceAllString(text, "&lt;${1}${2}")
}

// attribute makes a value safe to put in an attribute of a tag.
func attribute(value string) string {
	return strings.NewReplacer(`"`, "'", "\n", " ", "<", "(", ">", ")").Replace(value)
}

// ConsolidationMessage returns the request that asks a model to consolidate the
// facts of one batch into observations.
func ConsolidationMessage(req Request) *model.Request {
	return &model.Request{
		Instructions: req.Instructions,
		Input:        consolidationInput(req),
		AnswerSchema: model.Schema{Name: consolidationName, Fields: consolidationSchema()},
	}
}

// SplitMessage returns the request that asks a model whether one observation
// holds more than one thing.
func SplitMessage(req SplitRequest) *model.Request {
	return &model.Request{
		Instructions: req.Instructions,
		Input:        splitInput(req),
		AnswerSchema: model.Schema{Name: splitName, Fields: splitSchema()},
	}
}

// MergeMessage returns the request that asks a model whether two observations
// say one thing.
func MergeMessage(req MergeRequest) *model.Request {
	return &model.Request{
		Instructions: req.Instructions,
		Input:        mergeInput(req),
		AnswerSchema: model.Schema{Name: mergeName, Fields: mergeSchema()},
	}
}
