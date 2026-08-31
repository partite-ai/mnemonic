# Mnemonic

A Go library for agentic memory. Module path: `github.com/partite-ai/mnemonic`.

## Layout

The design is in progress in `docs/design/`. Start at `docs/design/overview.md`,
which maps the other documents. Read the relevant one before you propose a
change to the core concepts.

## Conventions

- **The target register is Go standard library documentation.** Read `io`,
  `database/sql` and `net/http` and write like them. Those docs never
  personify a value: a `Reader` reads bytes, a `DB` is a handle, a request has
  a body. If a sentence would not fit in the doc comment of `io.Reader`,
  rewrite it. This rule outranks the ones below, and it is the one to apply
  when the others do not name the problem.
- **All documentation uses Simplified Technical English (ASD-STE100).** This
  covers `docs/`, `README.md`, this file, and godoc comments. Short sentences,
  active voice, simple tenses, one meaning for each word, no `-ing` forms
  outside of a technical name. `docs/design/overview.md` lists the technical
  names and verbs this project adds to the dictionary. Add to that list rather
  than reach for an unapproved word.

  STE is a closed vocabulary, and its point is that an approved word keeps one
  approved meaning. Terse sentences without that constraint produce the
  opposite: a relationship compressed into one vivid verb. Apply the
  vocabulary rule, not the terseness rule alone.
- **Verbs for code and data.** Use the plainest verb that is literally true.
  This set covers nearly everything: is, has, holds, contains, returns,
  writes, reads, stores, calls, removes, sets, fails, matches, indexes, links
  to, covers, states.

  Never use a verb figuratively of code or data. These are banned in that
  sense: reaches, carries, speaks, says, knows, wants, answers, stands for,
  lands on, gives way to, takes (for "is given"), sees, meets (as in "the code
  has not met a real model" — write "has not been run against"). Their literal senses
  are fine — a channel carries a value, a response answers a request, a search
  covers a set.

  | Do not write | Write |
  | --- | --- |
  | a chunk reaches no entity | a chunk links to no entity |
  | the record carries a date | the record holds a date |
  | the interface speaks at the logical level | the interface is logical |
  | a method says which records mnemonic wants | a method states which records mnemonic needs |
  | its index holds its text alone | only its text is indexed |
  | not matching is an answer | a chunk that did not match scores zero |
  | the prompt has not met a model | the prompt has not been run against a model |
- **Banned phrasings.** These apply to prose in chat as well as to files.
  - Do not use the word "seam".
  - Do not use the word "sharp" or "sharper" as praise for an idea, a
    finding, or a distinction.
  - Do not use the construction "X is a Y, not a Z", or its split-sentence
    form. State what a thing is and move on.
  - Do not use the construction "every X did Y. None did Z." Say what was
    done and what was left undone, in plain order.
  - Do not use "load-bearing". Say what depends on the thing.
  - Do not use "rides in", "rides on", or "riding" for one thing being
    carried by another. Say where the thing is put.
  - Do not use "worth naming". It is always filler. ("worth noting" is
    fine.)
  - Do not postpose "alone" or "only" as a quantifier: "its text alone",
    "the newest turn alone". That is the register of a proof. Write "only its
    text".
  - This list grows one entry at a time as I catch things, and by itself it
    has never been enough: every entry was added after I found another way to
    write the same sentence. Treat it as examples of a habit, and the two
    rules above as the actual constraint.
- **Documentation is timeless.** Comparing alternatives is welcome and often
  necessary: state the options, and state why this design takes the one it
  takes. Write that comparison as a standing fact. Never write it as a change
  over time — no "an earlier version had X", no "we moved from Y to Z", no
  account of how the design arrived where it is. Git holds the history.
- Standard Go style; `gofmt` is the formatter, no exceptions.
- Every exported name has a doc comment. This is a library, and the godoc is
  the product surface.
- Keep the dependency footprint small. Ask before adding a third-party
  dependency to the core package.

## Commands

```sh
go build ./...
go test ./...
go vet ./...
```

## Notes

- `go.mod` declares `go 1.26.5`, which is the local toolchain version. As a
  library this is a hard floor on every consumer — lower it before the first
  tagged release unless a 1.26 feature is genuinely needed.
