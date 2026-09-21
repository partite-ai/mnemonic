# Partitioning

This document gives the containers of the system: the store, the partition, the
tag, and the scope.

The configuration of memory belongs to the application. A partition is a key, a
scope is a value the application supplies to each call that needs one, and
mnemonic keeps the memories and nothing else. `overview.md` gives why.

## Store

A **store** holds the data of the system. A store is physical: a database, or a
set of tables in one database. The store is an extension point, and
`overview.md` names PostgreSQL and SQLite as its two targets.

## Partition

A **partition** is a hard logical boundary in a store. No operation crosses a
partition boundary. Each record belongs to one partition. A partition is the
unit of multi-tenancy.

A partition is a key that the application chooses, and nothing else. No call
declares one: the first write that names a key writes it, and every record of
that partition points at the row that interns it. An application that holds its
tenants in a database of its own therefore declares nothing here, and the two
records cannot disagree.

A partition holds no scope. The application passes the scopes of a partition to
each call that reads them, and a call that passes none extracts nothing: the
partition takes documents and cuts them into chunks, so working memory and a
recall over chunks work at once.

A mistake in a partition key writes a tenant with one document in it, and
nothing reports it. That is the cost of the key. What an explicit create bought
was a point at which a mistake was caught and a point at which to declare the
scopes of a tenant, and neither is needed: the scopes come with the call, and an
application that keeps its tenants elsewhere already knows which keys are real.

A read creates nothing. A recall against a key that nothing has written returns
nothing and writes no record.

An application removes a partition with everything it holds: its documents and
the chunks they were cut into, its facts, its observations, its entities, and
the work its records were waiting for. That is how a tenant is forgotten. A
removal belongs to no partition, so it sits beside the queue, and `queue.md`
gives where that is.

A removal takes what is there when it runs. A write that names the key again
writes the key again, and the partition then holds what that write put in it and
nothing that came before.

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

A **scope** selects content, applies one tag to every record it produces, and
holds the instructions that control fact extraction and consolidation over that
content.

A scope is a value that the application supplies to each call that needs one.
The store keeps no scope. An application that already holds this configuration
would otherwise hold it twice, and every difference between the two copies is a
defect.

A scope holds:

- an identity, which the application chooses;
- its kind, which is sliced or unsliced;
- its **key**, which is the tag key that every record it produces takes;
- its **match**, which is the tag key that selects its content. A sliced scope
  holds one, and an unsliced scope may hold one;
- its tag value, which an unsliced scope holds and a sliced scope leaves empty;
- the instructions of each layer it controls, and the model id of each layer;
- its labels.

The identity is what the records of a scope point at, so it is unique and it is
never reused. The key and the kind hold for the life of an identity: the facts
and the observations of the scope carry that key in their tags, so an identity
that changed its key would strand them. Nothing enforces this. An application
that reuses an identity with another key splits a consolidation group in two,
and no call reports it.

A scope holds no name and no description. Those are what an application shows,
and the application holds them.

The kind of a scope states how it divides the content it selects. The two kinds
select content in different ways and produce a different count of passes, and
each kind holds the configuration that its way needs.

### A sliced scope

A **sliced scope** declares a match and a key. It selects a document that holds
a tag with the key of its match, and mnemonic processes that document one time
for each value of that key. Each pass applies the key of the scope with the
value of that pass.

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

An **unsliced scope** holds one fixed tag, and it may hold a match. It selects
each document that the match selects, and mnemonic processes that document one
time. Every pass applies the same fixed tag, so the scope produces one set of
observations over all the content it selects.

| Match | What the scope selects |
| --- | --- |
| empty | every document of the partition |
| `team` | a document that holds a tag with the key `team` |
| `env` | a document that holds a tag with the key `env` |

The value of the tag is not read for selection, so a match covers every document
that holds its key whatever value it holds.

The fixed tag is what the scope applies to the facts, the observations and the
conclusions it produces. The application chooses its key and its value, and
neither one has a relation to the match. A scope can select `env` and tag what
it produces `deployment:live`.

A partition that declares one unsliced scope with no match processes all of its
content in that scope. This is the least configuration that produces long-term
memory.

### One tag for each scope

Two scopes that an application passes together never apply the same tag.

A record keeps every tag of its source except the ones that hold the key of its
scope, and the tag of the pass takes their place. Each pass reads the tags of
the document rather than what another scope produced, so two scopes may share a
key: an unsliced scope keyed `scope` with the value `all` stands beside one
keyed `scope` with the value `recent`.

Two scopes that applied one tag would make the scope of a record ambiguous. A
recall on that tag would read the records of both, and a consolidation group
would hold the facts of both.

The application keeps to this. Mnemonic stores no scope, so it has nothing to
check a new one against.

A scope selects by one key and tags by another, and the two are separate. A
scope that matches `team` and is keyed `audience` selects each document that
holds a tag with the key `team`, and tags what it produces `audience:` with the
value of that pass. Nothing stops the two from being the same key, and a scope
that reads a key and writes it back is the ordinary case.

### One writer for each partition

Consolidation and rebuild both write the observations of a scope. Two of them at
one time would write the same observations, so one runs at a time for one
partition, and the application keeps to that. It already decides when each one
runs.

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

The id is on the scope rather than on the engine for the reason the instructions
are: a scope comes with the call, so an application gives a new tenant its own
model with no deploy. What the engine holds is the provider, which is code.

A scope controls no part of focus work. A focus is a record under a scope, and
it carries its own question. That question is the guidance that focus work
needs, so the scope adds none. `consolidation.md` gives the focus.

Behavior that is not prompt text belongs to the code and to the parameters that
the process sets when it builds the engine. A scope comes with the call, so an
application adds one at runtime for a new tenant with no deploy. The division
follows from that: a scope holds what a prompt needs, and the engine holds what
code decides.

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
when they hold the same instructions, the same vocabulary and the same model
id.

### Scopes that share instructions

Extraction reads one chunk, and it runs one time for each scope that the chunk
falls in. Two scopes with the same extraction text give that chunk the same
prompt, so the two passes would make the same call.

Mnemonic makes the call one time and writes its facts for each scope in the
group. Each scope still gets its own fact rows, because a fact belongs to one
scope and carries the tags that the rule below gives it. The scopes share the
call and nothing else.

A group is the scopes of one planning run that hold the same extraction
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

**What a backfill covers.** A planning run reads each document one time and
marks it, and `ingest.md` gives the flag. A scope the application declares after
a document arrived therefore never sees that document: the planning run that
read it did not hold the scope.

Backfill puts the chunks that the scope selects, of the documents a planning run
has already read, in the pending set that `ingest.md` gives. A planner packs
those chunks into batches in the way that it packs the chunks of an ingest, and
a worker reads them. A backfill of a long history therefore reads it in large
batches, because all of it is waiting at once.

The application can name a day to start from, and backfill then leaves every
document said before it alone. This is how an application backfills recent
content and skips a long history.

**The order of the two calls.** A backfill keeps no record of how far it
reached, and a planning run keeps no record for each scope: the flag is on the
document. What divides the two is therefore when each one runs, and an
application backfills a scope before it gives that scope to the planner.

Taken in that order the two sets are disjoint. The backfill covers the documents
that were already planned, none of which any later run reads again. Every
planning run after it covers the documents that were not, and no backfill reads
those. The scope sees each document one time.

Taken in the other order a planning run covers some documents for the scope, and
the backfill then reads those documents again and writes their facts twice.
Nothing reports it. This is the cost of keeping no state for a scope, and the
order of the two calls is what an application keeps to instead.

A scope selects a document in one way for both paths: a sliced scope selects a
document that holds a tag with its key, and an unsliced scope selects a document
that its match selects.

An application that stops passing a scope to the planner stops its work. The
rows already in the pending set stay, and the jobs already queued run against
the scopes the application passes at that moment, so a job of a scope it no
longer passes is dropped. A clear removes the rest.

### A layer that is off

A scope controls two layers, and an application turns either off by leaving the
scope out of the planner of that layer. Extraction reads the scopes that the
extraction planner was given, consolidation reads the scopes that the
consolidation planner was given, and a scope that neither is given does no work.

The two are separate because they cost differently and fail differently. An
application that wants the facts of a scope and none of its observations passes
it to the extraction planner alone. One that wants to stop the model calls of a
scope for a while, and to keep consolidating the facts that are already there,
passes it to the consolidation planner alone.

A scope that a planner is not given takes no new work from that planner. The
work it already holds stays in the store: the chunks that wait for its
extraction, the conflicts of its facts, the facts that wait for consolidation,
and the observations that lost a fact. That work runs when the application
passes the scope again.

A fact that an application writes is kept whatever the scopes say. A written
fact that no scope consolidates holds no scope, and a recall returns it in the
way it returns any other fact of the partition.

### Clear, reprocess and remove

A change to the instructions of a scope does nothing on its own. The facts, the
observations and the conclusions that the scope produced stay as they are, and
they hold what the instructions said before the change. A fact records no
version of the instructions that made it.

Three operations let the application act on a scope.

**Clear** removes every fact, observation and conclusion that extraction and
consolidation produced for one scope. It removes the rows. It removes the work
of the scope that has not run as well: the chunks that wait for its extraction,
and the jobs that hold those chunks or the conflicts of its facts. That work was
planned against what the clear removes, and the backfill that follows queues it
again. An entity that a fact of another scope still names stays, with the counts
of the facts that remain, and an entity that no remaining fact names goes.
`entities.md` gives the rule.

A clear keeps the facts that an application wrote in the scope. A backfill could
never write them again, because they came from no document. They keep the
identity of the scope that took them, which is unique and is never reused, so
nothing reads them by it again.

**Reprocess** is a clear and then a backfill. The application makes both calls.

**Remove** is what an application does in its own configuration. Mnemonic holds
no scope record to delete. The application chooses what happens to the records
the scope produced: it clears them, or it leaves them and stops passing the
scope.

Records that stay carry the tag their scope applied. Recall reads no scope, so
they come back for that tag as they did before, and `ingest.md` removes them in
bulk by it. What they lose is backfill, which needs a scope to name.

The application triggers all of this. Mnemonic runs none of it on its own. A
scope with new instructions therefore keeps its old records until the
application asks for the change.

### Scope and recall

A scope controls how mnemonic processes content, and a recall can narrow to what
a scope produced. It does so by the tag, not by the scope: a recall that names
the key of a scope and one value returns the facts and the observations of that
pass. It reads no scope, and the tag is written beside each record when the
record is produced, so the records of a scope come back after the application
stops declaring it. `recall.md` gives the rest.

## Open questions

None.
