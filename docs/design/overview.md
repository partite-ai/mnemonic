# Mnemonic design

## Status

This design is not complete. These documents hold the decisions that we make
while we design the library. They change frequently. Each document ends with the
questions that stay open in it.

The design comes first. Where a document and the code disagree, the document is
the one to fix.

Parts of this design are not built yet. Each document gives the design whole,
and `TODO.txt` holds what is still to build, so a reader of one document does
not have to work out which half of it runs today.

## The documents

- `overview.md` — this document: the language, the goals, and the principles.
- `partitioning.md` — the store, the partition, the tag, and the scope.
- `ingest.md` — the document, the chunk, the fact, and the work that produces
  facts.
- `consolidation.md` — the observation, the focus, and the conclusion.
- `entities.md` — the entity, the relation, and the graph.
- `recall.md` — the two read operations, and the token budget.
- `queue.md` — the job, the claim, and the work that is still to do.

## Language

Write plainly: short sentences, active voice, simple tenses, and the simplest
words that carry the meaning exactly. Use a technical term where one is needed,
and do not dress up a simple idea in a complicated one. One word keeps one
meaning throughout.

These are the technical names the project uses, and what each one means:

- **agent** — a program that calls an LLM in a loop and keeps memory between
  turns.
- **archive** — the table that holds the state of an observation or a
  conclusion before a change, with no foreign key of its own.
- **arm** — one of the two searches that a recall runs to find candidate
  records.
- **boost** — a multiplier that a recall applies to a score, from something that
  no search read.
- **chunk** — one part of the text of a document.
- **chunk budget** — the number of characters that a packed chunk stays under.
- **claimant** — the owner of a set of claims, whose life a store follows.
- **class** — the division of a fact into world or experience.
- **conclusion** — the answer that focus work writes.
- **conversation** — the set of documents that share one conversation id.
- **co-occurrence** — the count of times that two entities appeared on one
  fact.
- **core** — the part of mnemonic that holds logic and no state.
- **degree** — the count of distinct entities that one entity has appeared
  beside.
- **dirty** — the state of an observation that lost a fact and needs a rebuild.
- **document** — the unit of ingest.
- **embedding** (plural **embeddings**) — a vector that stands for the meaning
  of a text.
- **embedding format** — the model and the number of dimensions that produced an
  embedding.
- **embedding set** — the set of records that wait for an embedding.
- **active embedder** — the embedder that a query embeds with.
- **pending embedder** — a second embedder, in the format an application is
  building out.
- **embedding provider** — the extension point that states the embedders of one
  partition.
- **entity** — a thing that a fact, an observation or a conclusion is about.
- **experience** — the class of a fact about the agent.
- **extraction batch** — the run of chunks that one extraction call reads.
- **extraction window** — the chunks before a batch, which one call reads as
  background so that a claim across the cut is whole.
- **pending set** — the chunks that wait for the extraction of a scope.
- **conflict** — one fact that may be a second version of a claim that a call
  over another chunk wrote.
- **extension point** — an interface that the core depends on and that a
  provider implements.
- **fact** — one claim in a distilled form.
- **focus** — a configuration record that holds a question.
- **format** — the shape of the content of a document, which the application
  declares: text, JSON, or JSON lines.
- **fusion** — the step that merges the candidates of the arms into one order.
- **index** — a structure that finds records fast by some property.
- **label** — one attribute that extraction puts on the facts of a scope, from
  the values that the scope declares.
- **indexing** — the rule that says whether the chunks of a document go in the
  lexical index and take an embedding.
- **job** — one unit of work in the queue.
- **job type** — the virtual queue that a job belongs to.
- **layer** — one of the two parts of mnemonic that call a model: extraction
  and consolidation. A scope controls both and configures each one.
- **LLM** — a large language model.
- **match** — the tag key that selects the content of a scope. A document falls
  in the scope when it holds a tag with that key. A sliced scope states one, and
  an unsliced scope that states none selects every document of the partition.
- **model id** — the name that an application knows a model by, which a scope
  holds and a model provider reads.
- **model provider** — the extension point that returns the model for one call,
  from the partition, the usage type, and the model id.
- **observation** — a claim that consolidation builds from facts.
- **origin** — the division of a fact into stated or inferred.
- **partition** — a hard logical boundary in a store.
- **policy** — the rule that decides what to do with a job that failed: run it
  again, or take it out of the queue.
- **provider** — an implementation of an extension point.
- **queue** — the extension point that holds the work that mnemonic has still
  to do.
- **read transaction** — a unit of store work that reads and writes nothing.
- **scope** — a configuration record that selects content and applies one tag
  to the records that content produces.
- **seed** — one of the records that the search over meaning returned first,
  and whose entities the search over words reads.
- **sliced scope** — a scope that selects a document by one tag key, and
  processes that document one time for each value of the key.
- **splitter window** — the amount of text that the prose splitter holds while
  it chooses a separator.
- **store** — the extension point that holds memory records.
- **structured budget** — the number of characters that one JSON unit may reach
  and still be kept whole as one chunk.
- **tag** — a key and a value that the application applies to a document.
- **token estimate** — the count of tokens that mnemonic computes for a text from
  the kind of each character in it.
- **topic** — the one thing that an observation is about.
- **trigram** — one three-character window of a name, taken after mnemonic pads
  each word of that name.
- **unsliced scope** — a scope that selects a document by its match, and
  applies one fixed tag to what it produces.
- **usage type** — what a model call is for, which names the layer that makes
  it. A model provider reads it to choose a model.
- **wave** — the batches of one consolidation group that run at one time.
- **working memory** — the view of one conversation through the chunks of its
  documents.
- **world** — the class of a fact about anything but the agent.
- **write transaction** — a unit of store work that writes, and that commits as
  a whole or not at all.

The project adds these technical verbs:

- **abandon** — to take a job out of the queue for good, with the reason that
  it cannot run.
- **archive** — to write the state of a record to the archive, before a change
  replaces or ends it.
- **backfill** — to process, for one scope, the content that came before that
  scope.
- **chunk** — to divide a document into chunks.
- **claim** — to take a job from the queue, so that no other claimant takes
  it.
- **clear** — to remove every record that one scope produced.
- **consolidate** — to build observations from facts.
- **extract** — to read a chunk and write facts.
- **index** — to add a record to an index.
- **pack** — to turn the chunks that wait for extraction into batches.
- **run** — the record of what one piece of work did and what it cost.
- **plan** — to read what is waiting in a partition and write the jobs that
  read it.
- **merge** — to mark one record as replaced by another that says what it says.
- **normalize** — to put a name in the form that comparison uses.
- **rebuild** — to write the text of a dirty observation again, from the facts
  that remain under it.
- **recall** — to find the records that answer a query.
- **re-embed** — to write a vector in a new format for every record that takes
  an embedding and holds none in that format.
- **clean up** — to remove every embedding whose format is not one of the ones
  an application keeps.
- **remove** — to delete a record and cascade to what came from it.
- **reprocess** — to clear a scope and then backfill it, which is two calls.
- **resolve** — to turn the name of an entity into an entity id.
- **slice** — to divide the content of a scope by the values of its tag key.
- **split** — to take one observation apart into an observation for each topic
  that it has come to cover.
- **tag** — to apply a tag to a document.

This list grows with the design.

## Goals

These goals say where mnemonic sits and what it is for. The principles say what
shape the design may take to reach them.

### An engine for agentic memory

Mnemonic gives an agent a place to put what it learns, and a way to get it back
when it matters. It takes content in, distills it, keeps it, and returns what a
query needs within a budget.

### Short-term and long-term memory, in one library

Working memory holds the conversation in progress. Facts, observations and
conclusions hold what survives it. An application gets both from one store and
one set of concepts, and it joins no second library at the line between them.

### Storage and models are pluggable

Two groups of extension point carry the parts that differ for each product.
Storage holds the records and the indexes. Models supply the embeddings and the
LLM calls. An application replaces either group with its own code and keeps the
rest.

What mnemonic keeps, changes, removes and returns is code with parameters, and
the application sets the parameters. The defaults produce a reasonable result.

### The 80% sweet spot

Mnemonic aims at a reasonably simple implementation that performs reasonably
well. It does not aim at the best score on a memory benchmark.

This goal decides arguments. A design that adds a large amount of complexity for
a small gain in quality is refused, and the size of the gain does not save it. A
design that gives most of the quality for a small part of the complexity is
preferred, and the quality it leaves behind does not condemn it.

### Simple to operate

An application that runs PostgreSQL or SQLite runs mnemonic. There is no service
to deploy beside it, no separate vector database, and no daemon. Mnemonic runs
in the process that calls it, on the goroutines that the application supplies.

### Little configuration for reasonable behavior

Mnemonic works when the application supplies a store and little else. The
defaults produce a reasonable result. An application creates a partition and one
unsliced scope, and long-term memory works from there. More scopes, focuses and
the parameters of a recall each add capability, and an application needs none of
them to start.

### Focused on memory

Mnemonic holds memory and returns it. It does not put the memory in a prompt,
and it does not replace the reasoning that an agent does over its own memory.
The application owns both.

Mnemonic does use reasoning, in advance and on its own records. Extraction
distills a chunk into claims. Consolidation builds an observation from facts.
For a topic that the application declares, focus work reads across a scope and
writes what it finds. Each of these is legwork, and the product of each is a
memory record.

The agent reads those records when it needs them, and it reasons from them.
Recall returns records for a query. It writes no answer to the query.

### Mnemonic is a library

The application owns its agent loop, its lifecycle, its configuration and its
schedule. Mnemonic supplies types and functions that the application calls, at
the time the application chooses. The principle of the same name gives the
reason.

### Non-goals

**Mnemonic does not put memory into a prompt.** Recall takes a query and a token
budget, and it returns the content that fits. What happens next belongs to the
application. It can add the result to a system prompt, hold it until an agent
asks for it through a tool, show it to a person, or discard it.

The application owns its context window, because the principle *Mnemonic is a
library* gives it the agent loop. With the loop comes the prompt layout, the
schedule, and the position of every part. A library that also placed tokens
would need to know the prompt, the model, and the loop, and it knows none of the
three.

This rules out a design where memory tiers map onto regions of the context
window.

The token budget stays, because the caller needs a way to say how much content
it can afford. Mnemonic measures what it returns. It does not decide where the
content goes.

## Principles

These principles control the shape of the design. Every decision in these
documents must agree with them. A decision that does not agree with them is
wrong, or the principle is wrong. Change one or the other.

### Mnemonic is a library

The application owns its agent loop, its lifecycle, its configuration and its
schedule. Mnemonic supplies types and functions that the application calls, at
the time the application chooses.

A library composes with the code that is already there. A framework asks that
code to move into a structure that the framework controls. Mnemonic takes the
first position, because an agent loop is the part of an application that the
author most wants to keep control of.

The configuration of memory follows from this. A partition is a key the
application chose, a scope is a value it passes to each call, and mnemonic
stores neither. An application that keeps this configuration of its own would
otherwise keep it twice and reconcile the two, and every difference between them
is a defect.

Mnemonic runs no work of its own for the same reason. It plans work when the
application asks, and the application takes that work off the queue and runs it,
on its own schedule and with its own bound on how much runs at a time. An
application that never drains the queue ingests content that nothing distills,
and its recall falls back to a search over words.

### The core holds no state

The core takes data as input, applies its rules, and returns a result. It keeps
nothing between calls.

This means that the core does not *implement* state. It does not mean that the
core has no concept of state. The core knows which state a decision needs, and
it calls an extension point at each point where that state must be read or
written. A provider holds the state. The core holds the knowledge of when to
reach for it.

A stateless core is safe for concurrent use, needs no lifecycle, and needs no
database to test.

### Each resource outside the process is an extension point

Storage, index, embeddings and LLM access all sit behind interfaces. The core
depends on the interfaces. The core depends on no implementation of them.

An application supplies one model provider, and the provider chooses the model
for each call. Mnemonic states the partition, the usage type and the model id
that the scope of the work holds, and the provider answers with a model.
Extraction reads a chunk and writes claims, and consolidation decides what to
merge; the two want different models, and a tenant may want different models
again.

A provider rather than a model for each layer, because the choice is the
application's configuration and not the engine's. An engine that held one model
for each layer would make every partition and every scope share it, and an
application that wanted more would have to build a second engine. A provider
reads what mnemonic states and answers from whatever it holds.

Each call that can fail, block, or cost money crosses one of these interfaces.
The set of interfaces therefore also serves as the list of what mnemonic can do
to the world.

### The store is an extension point, with two targets in view

PostgreSQL and SQLite are the two databases that the store interface must serve
well. This code base holds a reference SQLite provider. PostgreSQL support lives
in separate code that uses the same extension points, but the design keeps its
needs in view.

The store interface must let each provider use what its database does well. It
must not force a provider to imitate a capability that its database already has.
It must not assume a capability that only one of the two has. The interface must
also stay small enough that a third database is a reasonable amount of work.

The interface speaks at the logical level. A method says which records mnemonic
wants. It does not say how to reach them. An observation takes its entities from
the facts under it, so the method asks for the records that name an entity, and
it describes no join of one table to another. A provider then answers with a
join, a view, a recursive query, or whatever its database does best.

**Mnemonic controls the transaction.** The store supplies a read transaction and
a write transaction, and mnemonic decides what goes in each one. The store
applies the calls it is given, in the order it is given them, so the rules that
set that order stay in the core, where one set of them serves every provider.

The two kinds are separate because SQLite holds one write transaction at a time.
A write that waited on a model or on an embedding would stop every other write
in the store. Mnemonic therefore does that work first and opens the transaction
with the result in hand. A read transaction has no such limit.

### The core stays simple

The core prefers simplicity to capability. Simplicity here has three meanings.
Each one is a separate test, and a design must pass all three.

**No heavy dependency.** A feature that needs a specialized database to work
stays out of the core. The store principle names PostgreSQL and SQLite as the
targets. A feature that neither one can serve does not belong in the core,
whatever it would add.

**No extensive configuration.** Mnemonic works when the application supplies a
store and little else. A design that asks the developer to write an ontology, a
type hierarchy, or a page of settings before the first memory goes in has failed
this test. An application that wants to configure such things can. No
application must.

**Few concepts, and few interactions between them.** This test governs the shape
of the design rather than the difficulty of the code. A complex algorithm is
welcome. A score that combines several signals, a fusion step, or a
consolidation pass can each be intricate inside, because the caller sees one
function and one result. What this test refuses is a large set of concepts that
each change the meaning of the others, because a reader must then hold all of
them at once to understand any of them.

A feature that only some applications need belongs behind an extension point, or
in a package beside the core. A concept in the core is a concept that every user
must learn, and that every provider must support.

### Idiomatic Go

The standard library comes first. Interfaces stay small. Each call that can
block takes a `context.Context` as its first parameter. Errors are values, and
they carry context through the wrap. Zero values work where a zero value can
have a sensible meaning. Mnemonic starts no goroutine that the caller did not
ask for.

The godoc is the product surface, so the exported API must read well on its own
page. A new third-party dependency in the core needs a decision from the
maintainers.

## The tiers

Mnemonic holds four tiers of content.

**Working memory** is the content of one conversation. `ingest.md` gives the
document and the chunk that hold it. `recall.md` gives the read.

**Facts** are single claims that extraction distills from chunks. `ingest.md`
gives them.

**Observations** are claims that consolidation builds from facts. They are the
long-term memory of the system, and most recalls return them.
`consolidation.md` gives them.

**Conclusions** are the answers to the questions that a focus holds.
`consolidation.md` gives them.

The first three are built from the bottom up. A document makes chunks, a chunk
makes facts, and facts make observations. A focus works in the other direction.
It starts from a question and looks for the material that answers it.

## Open questions

None.
