# Partitioning

This document gives the containers of the system: the store, the partition, the
tag, and the scope.

## Store

A **store** holds the data of the system. A store is physical: a database, or a
set of tables in one database. The store is an extension point, and
`overview.md` names PostgreSQL and SQLite as its two targets.

## Partition

A **partition** is a hard logical boundary in a store. No operation crosses a
partition boundary. Each record belongs to one partition. A partition is the
unit of multi-tenancy.

A partition is a record, and it holds the scope records that this document
defines. It holds the partition key and nothing more today. The record exists so
that a partition can carry fields later, and so that the scopes of a partition
have an owner.

The application creates the partition, and it does so before it ingests into
that partition. A create that names a partition the store already holds writes
nothing and returns an error, so the application learns which call wrote the
record. An ingest, a written fact and a new scope each need the partition, and
each one fails when the store holds none.

A new partition holds no scope. It takes documents and cuts them into chunks, so
working memory and a recall over chunks work at once. It extracts nothing until
the application declares a scope.

Mnemonic creates no partition on its own. The other option is a create on the
ingest path, where the first document of a partition writes the partition record
as well. A mistake in a partition key then writes a tenant with one document in
it, and an application gets no point at which to declare the scopes of a tenant
before content arrives. An explicit create gives the application both.

A read creates nothing. A recall against a partition that does not exist returns
nothing and writes no record.

An application reads the partitions a store holds, and removes one with
everything it holds: its scopes, its documents and the chunks they were cut
into, its facts, its observations, its entities, and the work its records were
waiting for. That is how a tenant is forgotten. A partition belongs to no
partition, so both operations sit beside the queue, and `queue.md` gives where
that is.

A removal takes what is there when it runs, and an application removes a
partition that nothing writes to. An ingest that the removal passed fails,
because mnemonic writes no partition record on its own.

## Tag

A **tag** is a key and a value. The application applies 0 to N tags to each
document that it ingests. Mnemonic copies the tags of a document to each chunk
of that document, and to each fact that extraction takes from that chunk.

Tags carry no meaning for the core. The core matches them, and it returns them
with the records that carry them.

A tag key gets a second role when a scope declares it.

No tag key is reserved. Mnemonic writes no tag of its own, so every tag on a
record is one that an application chose, on the document or on a scope.

## Scope

A **scope** is a configuration record in a partition. A scope selects content,
it applies one tag to every record it produces, and it holds the instructions
that control fact extraction and consolidation over that content.

A scope holds:

- an identity;
- a name and a description, which a person reads and a list of scopes searches;
- its kind, which is sliced or unsliced;
- the tag key it declares, which it keeps for its whole life;
- its tag value and its match prefix, which an unsliced scope holds and a
  sliced scope leaves empty;
- the instructions of each layer it controls, and the model id of each layer;
- its labels;
- whether each of its two layers is enabled;
- the state of its backfill;
- the time it was written, and the time its record last changed.

Mnemonic reads neither the name nor the description. They are what an
application shows. The key is the machine value: the facts and the observations
of the scope carry that key in their tags, so a key that moved would strand
them.

The kind of a scope states how it divides the content it selects. The two kinds
select content in different ways and produce a different count of passes, and
each kind holds the configuration that its way needs. A scope keeps its kind for
its whole life, for the reason that it keeps its key.

### A sliced scope

A **sliced scope** declares one tag key and nothing else. It selects a document
that holds a tag with that key, and mnemonic processes that document one time
for each value of the key. Each pass applies the key of the scope and the value
of that pass.

Take a chunk with the tags `(user:bob, project:localization, team:engineering,
team:ui, manager:jim, cost-center:foo)`, in a partition that declares the sliced
scopes User, Project and Team. The chunk gets four passes: `user:bob`,
`project:localization`, `team:engineering`, and `team:ui`. The keys `manager`
and `cost-center` declare no scope, so they cause no pass. The chunk keeps both
as tags.

Each pass is independent, and each pass uses the instructions of its own scope.
Two scopes with different instructions therefore extract different facts from
one chunk, because the content that matters to a team differs from the content
that matters to one person.

### An unsliced scope

An **unsliced scope** holds a **match prefix** and one fixed tag. It selects
each document that the prefix matches, and mnemonic processes that document one
time. Every pass applies the same fixed tag, so the scope produces one set of
observations over all the content it selects.

The match prefix is compared with the start of a tag. A tag is read for this as
its key, a colon, and its value. A scope selects a document when one tag of that
document starts with the prefix, and an empty prefix selects every document.

| Prefix | What the scope selects |
| --- | --- |
| empty | every document of the partition |
| `team:` | a document that holds a tag with the key `team` |
| `team:eng` | a document tagged `team:engineering`, and one tagged `team:eng` |
| `team:engineering` | a document tagged `team:engineering` |

The match is a prefix so that one form covers every case, from all content to
one key to one pair, and an application writes the case it needs.

The prefix reads the key and the value as one text, so a prefix that holds no
colon matches every key that starts with it: `team` also selects a document
tagged `teamwork:friday`. An application that wants one key writes the colon.

The fixed tag is what the scope applies to the facts, the observations and the
conclusions it produces. The application chooses its key and its value, and
neither one has a relation to the match prefix. A scope can select `env:prod`
and tag what it produces `deployment:live`.

A partition that declares one unsliced scope with an empty prefix processes all
of its content in that scope. This is the least configuration that produces
long-term memory.

### One tag for each scope

Two scopes of a partition never apply the same tag.

A sliced scope claims its key with no value, because the value comes from the
document, so a partition holds one sliced scope for each key. An unsliced scope
claims its key and its value together, so two unsliced scopes share a key when
their values differ. A sliced scope holds no value and an unsliced scope holds
one, so the rule is one constraint over the key and the value of a scope.

A sliced scope on `team` and an unsliced scope that applies `team:all` therefore
both stand. Each one produces its own records. A recall that names the tag
`team:all` reads the records of the unsliced scope, and it reads the records of
the `team:all` pass of the sliced scope when a document holds that tag.

### One writer for each partition

Consolidation and rebuild both write the observations of a scope. Two of them at
one time would write the same observations, so one runs at a time for one
partition, and the application keeps to that. It already decides when each one
runs.

Mnemonic takes no lock for this. A lock would have to sit in the store, because
the core holds no state, and the store interface must not assume a capability
that only one of its two targets has. A lock that crosses processes is such a
capability: PostgreSQL has a session advisory lock and SQLite has nothing equal
to it, so a lock in the SQLite provider would hold for one process and not for
two.

Two passes that do run together cost repeated calls and duplicate observations.
Nothing is lost: each transaction commits as a whole, and a fact is marked in
the transaction that writes what it produced.

Extraction needs no such rule. It writes facts, and a fact that arrives while
consolidation runs is absent from that batch and reaches the next one. Its work
is claimed rather than read, and `queue.md` gives the claim: the job row is the
token, so two claimants that run one job write one result.

### The instructions of a scope

Each layer that a scope controls runs on a prompt with two parts. Mnemonic
supplies the first part, which holds the instructions that the layer needs to
work. The scope supplies the second part, which is text that the application
writes.

The part that mnemonic supplies is enough on its own. A scope that supplies no
text works, and its layer behaves as the default. The application adds text to
change what a layer attends to. It removes nothing that mnemonic put there.

A scope controls two layers, so it holds two texts: one for extraction and one
for consolidation.

A scope also holds a **model id** for each layer. Mnemonic reads neither: it
gives the id to the model provider, with the partition and the usage type of
the call, and the provider answers with the model to run that work on. An
application that names no id on a scope leaves the choice to its provider.
`overview.md` gives the extension point.

The id is a scope record rather than a setting of the engine for the reason the
instructions are: a scope is written at runtime, so an application gives a new
tenant its own model with no deploy. What the engine holds is the provider,
which is code.

A scope controls no part of focus work. A focus is a record under a scope, and
it carries its own question. That question is the guidance that focus work
needs, so the scope adds none. `consolidation.md` gives the focus.

Behavior that is not prompt text belongs to the code and to the parameters that
the process sets when it builds the engine. A scope is a record in a partition,
so an application adds one at runtime for a new tenant with no deploy. The
division follows from that: a scope carries what a prompt needs, and the engine
carries what code decides.

### The labels of a scope

A scope can hold a **controlled vocabulary**: a set of labels, and the values
that each label takes. A label holds a key, the values, a description for a
model to read, and whether one fact takes more than one of the values.

Extraction puts a label on the facts of that scope. It chooses from the values
of the vocabulary, and it puts no label on a fact that none of them fits. A
scope that declares no vocabulary gets no label on anything.

A label that extraction chooses becomes an entity of the fact. A recall then
reaches a labelled fact through the graph, in the way it reaches a fact through
any other entity, and the label needs no index of its own. `entities.md` gives
the entity and the graph.

A vocabulary takes a scope out of the group that shares one extraction call, in
the way that naming a subject in the instructions does. Two scopes share a call
when they supply the same instructions, the same vocabulary and the same model
id.

### Scopes that share instructions

Extraction reads one chunk, and it runs one time for each scope that the chunk
falls in. Two scopes with the same extraction text give that chunk the same
prompt, so the two passes would make the same call.

Mnemonic makes the call one time and writes its facts for each scope in the
group. Each scope still gets its own fact rows, because a fact belongs to one
scope and carries the tags that the rule below gives it. The scopes share the
call and nothing else.

A group is the scopes of one partition that hold the same extraction
instructions, the same vocabulary and the same extraction model id. The model id
is part of it because the call is one request to one model: two scopes that ask
for different models ask for different calls, whatever their prompts say.

A chunk with four scope values, in a partition where no scope supplies
extraction text, therefore costs one extraction call rather than four. This is
what makes the fan-out affordable for an application that configures little.

The prompt holds no scope key and no scope value. If it held either, no two
scopes would share a prompt and no group would ever form. A scope that needs the
model to know its subject says so in its text, and it then groups with the
scopes that say the same thing.

Consolidation does not group. Extraction groups because the scopes share an
input: one chunk, one prompt, and one set of facts written out for each scope. A
consolidation call reads the facts that are pending in one scope and the
observations of that scope, and another scope holds different ones. Identical
instructions do not make those inputs identical. A call that carried the facts
of two scopes together would also let a claim of one scope reach an observation
of the other, and the boundary would not hold.

### The tags of a derived record

A fact that extraction produces belongs to the scope of the pass that produced
it. It holds the tags of its chunk and the tag of its pass.

A sliced scope drops what its slice leaves out: the fact keeps the tags of the
chunk, less every tag that holds the key of that scope with a different value.
On the example chunk:

- the `user:bob` pass and the `project:localization` pass each keep all six
  tags;
- the `team:engineering` pass drops `team:ui`;
- the `team:ui` pass drops `team:engineering`.

An unsliced scope drops nothing. It divides its content by no key, so every tag
of the chunk holds for the fact whatever key it carries. A fact of an unsliced
scope over the example chunk keeps all six tags and takes the tag of the scope
beside them.

An observation carries the scope tag alone. It carries no source tags, because
its facts come from many sources and their tags disagree.

A recall on `user:bob` therefore returns facts from the `team:engineering` pass,
because those facts still carry `user:bob`. It returns no observation from that
pass, because a Team observation carries `team:engineering` and nothing else.
Facts hold the detail, and they record where the detail came from. An
observation is the summary for one scope.

### Backfill

An application can add a scope to a partition that already holds content. The
chunks that came before it carry the tags, and the new scope has processed none
of them.

Backfill processes them. The application triggers it and names the scope.
Mnemonic never starts a backfill on its own. A partition can hold a large amount
of content, and a backfill is a model call for each batch of the chunks that
the scope selects. That cost belongs to the application, at the time the
application chooses.

**The watermark and the position.** Document identities are ordered, and
`ingest.md` gives the rule. A scope that needs a backfill holds two values:

- an **ingest watermark**, which mnemonic sets to the highest document identity
  in the partition when the scope is written, and sets again when a clear
  returns the scope to its start;
- a **backfill position**, which starts at zero.

Backfill puts the chunks that the scope selects, of the documents above the
position and at or below the watermark, in the pending set that `ingest.md`
gives. It sets the position to the watermark in the same commit, and it
returns. A planner packs those chunks into batches in the way that it packs the
chunks of an ingest, and the worker pool reads them. A backfill of a long
history therefore reads it in large batches, because all of it is waiting at
once.

The application can name a document identity to start from, and backfill then
leaves every document at or below it alone. This is how an application
backfills recent content and skips a long history.

The watermark divides the work. A document at or below it belongs to the
backfill. A document above it arrived after mnemonic set the watermark, so the
ingest path in `ingest.md` already processes it for that scope. Neither path
does the work of the other, and a document that arrives during a backfill needs
no special handling.

A scope selects a document in one way for both paths: a sliced scope selects a
document that holds a tag with its key, and an unsliced scope selects a document
that its match prefix matches. A scope whose extraction is off selects none, so
a backfill of it is refused and its position stays where it is.

The rows and the position are written in one commit, so a backfill queues each
document one time. A second call on that scope queues nothing, because the
position is at the watermark and a document above it arrived after the scope
existed. Reprocess is what reads the content again.

An application stops a backfill by turning the scope off. Its rows stay in the
pending set, no planner packs them, and they run when the scope is on again. A
clear removes them.

### A layer that is off

A scope controls two layers, and each one is on or off by itself. Both are on
when the scope is written, and an application turns either off and on again.
Extraction reads no scope whose extraction is off, and consolidation reads no
scope whose consolidation is off.

The two are separate because they cost differently and fail differently. An
application that wants the facts of a scope and none of its observations turns
consolidation off and keeps extraction on. One that wants to stop the model
calls of a scope for a while, and to keep consolidating the facts that are
already there, turns extraction off.

A layer that is off takes no new work. No chunk waits for the extraction of a
scope whose extraction is off, and a written fact gets no row in a scope whose
consolidation is off, because consolidation is the layer that reads a written
fact and extraction never does. A written fact that no scope consolidates is
refused.

The work that a layer already holds stays in the store: the chunks that wait for
its extraction, the conflicts of its facts, the facts that wait for
consolidation, and the observations that lost a fact. No planner plans that
work, and a job planned before the layer was turned off reads nothing for it.
The work runs when the layer is on again.

A backfill and a reprocess refuse a scope whose extraction is off, because a
backfill queues extraction. A consolidation of one scope refuses a scope whose
consolidation is off. The records the scope produced stay, and a recall returns
them.

### Clear, reprocess and remove

A change to the instructions of a scope does nothing on its own. The facts, the
observations and the conclusions that the scope produced stay as they are, and
they hold what the instructions said before the change. A fact records no
version of the instructions that made it.

Three operations let the application act on a scope.

**Clear** removes every fact, observation and conclusion of one scope. It
removes the rows. It removes the work of the scope that has not run as well: the
chunks that wait for its extraction, and the jobs that hold those chunks or the
conflicts of its facts. That work was planned against what the clear removes,
and the backfill that follows queues it again. An entity that a fact of another scope still names stays, with
the counts of the facts that remain, and an entity that no remaining fact names
goes. `entities.md` gives the rule.

**Reprocess** clears the scope and then backfills it. The position returns to
zero, and the watermark returns to the highest document identity at the time of
the call.

**Remove** deletes the scope record. The application chooses what happens to the
records that the scope produced: the removal clears them, or it leaves them.

Records that stay carry their scope tag. Recall reads no scope record, so they
come back for that tag as they did before, and `ingest.md` removes them in bulk
by that tag. What they lose is backfill and reprocess, because both need the
scope that produced them. An application that stops work for a scope and keeps
its history turns the scope off, or removes the scope and leaves the records.

The application triggers all three. Mnemonic runs none of them on its own. A
scope with new instructions therefore keeps its old records until the
application asks for the change.

### Scope and recall

A scope controls how mnemonic processes content, and a recall can narrow to what
a scope produced. A recall that names scope tags returns the facts and the
observations that those scopes produced for those values. A scope tag named as a
tag is matched like any other tag. `recall.md` gives both.

## Open questions

None.
