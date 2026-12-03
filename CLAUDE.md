# Mnemonic

A Go library for agentic memory. Module path: `github.com/partite-ai/mnemonic`.

## Layout

The design is in progress in `docs/design/`. Start at `docs/design/overview.md`,
which maps the other documents. Read the relevant one before you propose a
change to the core concepts.

## Conventions

- **Write plainly.** Simple sentences. The simplest words that carry the
  meaning exactly. Use a technical term where one is needed, and do not dress
  up a simple idea in a complicated one.

  The yardstick is Go standard library documentation. Read `io`,
  `database/sql` and `net/http` and write like them: a `Reader` reads bytes, a
  `DB` is a handle, a request has a body. If a sentence would not fit in the
  doc comment of `io.Reader`, rewrite it.

- **Comment sparingly.** Default to no comment. Write one only for something
  the reader cannot see from the name and the type: when a field is required,
  when two fields are mutually exclusive, what zero means, units, or behaviour
  that would surprise. A comment that restates the name is worse than none.

  Exported names are the exception: this is a library and the godoc is the
  product surface, so every exported name gets a doc comment. Keep it to what
  a caller needs. Design rationale belongs in `docs/design/`, not on a field.

- **Plain verbs, used literally.** Prefer the ordinary word: adds, copies,
  uses, needs, sets, returns, writes, reads, is, has. Avoid the stilted set
  that creeps in when a sentence is compressed: *states, holds, takes*.

  Never use a verb figuratively of code or data. These are wrong in that
  sense: reaches, carries, speaks, says, knows, wants, answers, stands for,
  lands on, gives way to, takes (for "is given"), sees, meets (as in "the code
  has not met a real model" — write "has not been run against"). Their literal
  senses are fine: a channel carries a value, a response answers a request.

  | Do not write | Write |
  | --- | --- |
  | a chunk reaches no entity | a chunk links to no entity |
  | the record carries a date | the record has a date |
  | the interface speaks at the logical level | the interface is logical |
  | a method says which records mnemonic wants | a method says which records mnemonic needs |
  | its index holds its text alone | only its text is indexed |
  | not matching is an answer | a chunk that did not match scores zero |
  | the prompt has not met a model | the prompt has not been run against a model |
  | an injection that states none writes the records alone | without a description, only the records are written |
  | a mapping states tags to put on a memory | a mapping tags a memory |

- **Banned phrasings.** These apply to prose in chat as well as to files.
  - Do not use the word "seam".
  - Do not use the word "sharp" or "sharper" as praise for an idea, a
    finding, or a distinction.
  - Do not use the construction "X is a Y, not a Z", or its split-sentence
    form. Say what a thing is and move on.
  - Do not use the construction "every X did Y. None did Z." Say what was
    done and what was left undone, in plain order.
  - Do not use "load-bearing". Say what depends on the thing.
  - Do not use "rides in", "rides on", or "riding" for one thing being
    carried by another. Say where the thing is put.
  - Do not use "worth naming". It is always filler. ("worth noting" is
    fine.)
  - Do not postpose "alone" or "only" as a quantifier: "its text alone",
    "the newest turn alone". Write "only its text".
  - Do not write "an X that states none" or similar. Write "without an X".
  - Put a negative on the verb. Write "does not record", not "records
    nothing". Write "the counter is not incremented", not "allocates no
    sequence". The pattern is stating a negative as a positive verb with an
    empty object; it reads as evasion.

    Two forms are fine and are not this pattern: "there is no X", and "has no
    X" ("a store has no recorder", "a chunk has no time"). Everything else
    takes the plain negative. In particular "X is no Y" is the emphatic form
    of "he is no fool" and does not belong in technical prose or in an error
    message: write "X is not a Y".
  - This list grows one entry at a time as I catch things, and by itself it
    has never been enough: every entry was added after I found another way to
    write the same sentence. Treat it as examples of a habit, and the rules
    above as the actual constraint.
- **Documentation is timeless.** Comparing alternatives is welcome and often
  necessary: state the options, and state why this design takes the one it
  takes. Write that comparison as a standing fact. Never write it as a change
  over time — no "an earlier version had X", no "we moved from Y to Z", no
  account of how the design arrived where it is. Git holds the history.
- Standard Go style; `gofmt` is the formatter, no exceptions.
- Keep the dependency footprint small. Ask before adding a third-party
  dependency to the core package.

## Commands

```sh
go build ./...
go test ./...
go vet ./...
```

## Notes

- `go.mod` declares `go 1.26.0`. That is the oldest Go a consumer can build
  mnemonic with, so raise it only when the code needs a newer feature. It
  cannot be lower than the `go` line of any dependency, modelg's included.
