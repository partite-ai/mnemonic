# Ingest

This document gives the path from content to facts: the document, the
conversation, the chunk, the fact, and the work that produces them.

## The path

Most content reaches mnemonic as a conversation. An agent talks with one or more
people, and each turn becomes a document. The application can also attach a
document to that conversation, such as a PDF that it asks the agent to read. The
working memory tier is the view of that conversation.

An application can also ingest a document that belongs to no conversation. This
is how it puts a corpus into memory with no conversation around it.

Both write the same records. A document makes chunks, and extraction makes facts
from chunks. What differs is the indexing that the application asks for, and
nothing else.

## Document

A **document** is the unit of ingest. All content enters mnemonic as a document.

A document holds:

- an identity, which mnemonic assigns;
- an optional external identity, which the application supplies;
- a format, which says how mnemonic reads the content;
- a media type;
- an indexing, which says how the chunks of the document can be found;
- a time, which is when the content was said;
- 0 to N tags;
- an optional conversation id and sequence number;
- an optional speaker, with the label agent or external.

The content is not a field of the document. It reaches mnemonic as a stream, and
mnemonic keeps it as chunks. A read of the content therefore reads the chunks of
the document, in order.

The application converts a PDF, an image or a web page to text before it ingests
the document. Mnemonic has no extension point for that work, because the
conversion depends on the source format and the application already knows the
format that it holds.

The media type describes the content more exactly than the format does, such as
text/markdown. Mnemonic stores it and returns it, and nothing in the design
reads it.

### Format

The application declares the format of the content: text, JSON, or JSON lines.
Mnemonic reads no bytes to work it out.

A declared format lets the chunker commit to one strategy and read no further
than its budgets need. A chunker that guessed would first have to read enough to
be sure, and the amount that makes it sure has no bound.

### Indexing

The indexing of a document says whether its chunks go in the lexical index and
whether they take an embedding. The default does both, which is what a turn
needs for a recall that searches its conversation. `recall.md` gives that
recall.

A document that an application ingests for the facts it holds asks for neither.
Its chunks feed extraction, and they cost no index entry and no embedding call.
No search returns such a chunk. A recall that names a conversation and no query
returns it like any other, because that read searches nothing and takes the
turns of the conversation in order. `recall.md` gives both.

This is one choice on one call. It takes the place of a division between the
document of a conversation and the document that stands alone, because the two
differ in what the application wants to find later and in nothing else.

### The three times

Mnemonic keeps three times apart, and each answers a different question.

**When it was said** is the time on the document. The application supplies it,
and mnemonic uses now when the application supplies none. A document taken from
a system of record therefore carries the time it was written there, and not the
time it reached mnemonic.

**When it happened** is the temporality of a fact. Extraction reads it from the
content, and most facts have none.

**When mnemonic stored it** is the ingest time. Nothing in the design reads it,
and mnemonic keeps it for an operator alone.

The recency of a record counts from when it was said. An ingest of a two-year-old
corpus therefore produces facts that are two years old, and it does not make
every one of them new. `recall.md` gives the boost that reads this.

### A document never changes

An application adds a document or removes one. No operation edits the content of
a document that exists.

A conversation grows by new documents, so nothing needs to append to one. A
correction is a new turn. A new version of an attached file is a new document,
and an application that wants the old one gone removes it. The conversation is
what holds the sequence together, so the document does not have to.

A document is therefore chunked one time and extracted one time.

### The identity of a document

Mnemonic assigns the identity of a document. The identities are ordered within a
partition: a document that arrives later holds a higher identity than one that
arrived before it. The order has gaps, and mnemonic depends on the order alone.
`partitioning.md` uses this order to divide the work of a scope between ingest
and backfill.

The application can also supply an external identity, such as the key of the
document in the system that the application took it from. Mnemonic stores it,
returns it with the document, and finds a document by it.

An external identity is unique in its partition, so it names one document. An
application that holds a key of its own therefore reaches the document it
ingested without a table of its own to map the two.

An ingest that names an external identity a document already holds fails.
Documents never change, so there is nothing for a second ingest of one key to
mean: two documents under one key is a fault in the application, and mnemonic
reports it rather than choosing which one the key names. An application that
lost the answer to an ingest and wants to know whether it landed reads the
document by its external identity.

## Conversation

A **conversation** is the set of documents that share one conversation id. A
conversation is a group. It holds no fields, and mnemonic stores no record for
it. The sequence number of each document sets the order of the conversation, and
the application supplies that number.

A conversation holds more than a transcript of one agent and one person. It can
hold several speakers. It can also hold documents that no speaker wrote.

A conversation turn is a document. A document that an application attaches to a
conversation is also a document, and its sequence number puts it at the point
where it entered the conversation. A recall of the conversation therefore
returns an attached PDF in the position where the agent first saw it.

A document with no conversation id stands alone.

The application labels each speaker as agent or external. The label covers the
main agent and each sub-agent.

## Chunk

A **chunk** is one part of the content of one document. Mnemonic divides
each document into chunks with the algorithm below. A chunk holds the
text, the position of the chunk in its document, a link to its document, and the
tags, the time and the speaker of its document.

The speaker is on the chunk because both readers of a chunk need it. Extraction
reads it with the text: a turn away from its speaker says less, and "I made this
bowl" states who made it only when the name is beside it. A recall returns it,
so an application that reads a conversation back states who said each turn.

The chunk is the unit that both later stages work on. `recall.md` selects chunks
when a conversation does not fit in a budget. Extraction reads one chunk at a
time, so one chunk is one extraction call.

### The order

The format of the document picks the strategy.

**Text** splits on the most preferred separator that the text offers.

**JSON** is one value. An array packs whole elements up to the chunk budget, and
each chunk is a JSON array holding the elements it took, so a chunk stays valid
JSON. Any other value stays whole up to the structured budget.

**JSON lines** packs whole lines up to the chunk budget. Several short lines
share a chunk, and no line is cut.

Content at or under the chunk budget yields whole, whatever the format.

A JSON unit above the structured budget splits as text. Mnemonic reads the
structured budget and one character more, which is enough to know whether a unit
can be kept whole, and it holds no unit that cannot be.

Mnemonic checks a unit that it holds whole, and it reports content that does not
hold the declared format. It checks no unit above the structured budget, because
it holds none of those whole and each one splits as text either way.

The chunker writes no content of its own. Every chunk is a part of the text of
the document, and the brackets and the commas that hold an array chunk together
are the one exception. The elements inside it keep the bytes they had.

### Two budgets

The **chunk budget** is what a packed chunk stays under. The **structured
budget** is the largest single JSON unit that may be kept whole. A JSON unit is
one value: the whole content when the format is JSON and the value is not an
array, one element of a JSON array, or one line of JSON lines.

Both default to 3000 characters. At those values a JSON unit above the chunk
budget is split rather than kept whole, and an application that wants a large
unit intact raises the structured budget alone.

Raising the structured budget lets one oversized unit stay intact as one chunk
rather than be cut up, at the cost of that chunk going above the chunk budget.
The overflow is bounded to one unit at a time.

A unit larger than the structured budget is split as text, within the smaller of
the two budgets. The allowance above the chunk budget is for a unit that stays
whole. A set of fragments has already lost that, so no fragment takes it.

The chunk budget also has to leave the model room to write the facts of the
largest chunk it can be handed.

### The text split

Nine separators, most preferred first: a paragraph break, a line break, `". "`,
`"! "`, `"? "`, `"; "`, `", "`, a space, and the empty string.

The splitter takes the most preferred separator that appears in the text, cuts
on it, packs the pieces greedily up to the budget, and recurses into any piece
still above the budget with the separators that remain. The empty separator lets
a cut fall inside a word, so no chunk is ever above the budget, whatever the
input.

The list is shaped for prose. Markdown breaks on its paragraph and line
boundaries first, which is close to right. Code is split as prose, and a cut can
fall inside an expression.

The splitter works on a window, which is a small multiple of the chunk budget.
It fills the window, chooses the separator from it, emits the chunks it can, and
carries the last one into the next window, because the text that follows may
belong with it. A window holds more than one budget so that the packer has
something to pack.

The choice of separator is therefore local to a window. This changes little,
because the splitter already drops to the separators that remain when it
recurses into a piece above the budget, so one document already splits
differently in the regions that differ.

### Streaming

Chunks are produced one at a time, and the content is read as they are produced.
Mnemonic never holds the content of a document, and it never holds the list of
its chunks. The memory that an ingest costs follows the budgets rather than the
size of the document.

The strategies hold to that bound in different ways. Text holds one window. A
JSON array reads one element at a time, and a unit above the structured budget
streams into the text split rather than be gathered to be measured. JSON lines
reads one line at a time.

Both budgets are counts of characters. A count of tokens would match what
extraction costs, and it would measure the text again at every boundary
decision. Characters are cheap, and a character budget compared against a token
limit errs toward a chunk that is too small.

## Fact

A **fact** is one claim in a distilled form. Extraction reads a chunk and writes
the claims that it finds. Extraction also resolves what the text refers to, and
it states each claim so that the claim stands on its own. A fact therefore reads
correctly away from its chunk.

A fact holds:

- an identity;
- the text of the claim;
- a class, which is world or experience;
- an origin, which is stated or inferred;
- the time of observation, which is the time of its document;
- an optional period, and the expression that states what it holds;
- an optional link to the source chunk;
- tags;
- the scope that the fact belongs to;
- links to entities.

### Class

The class of a fact follows the entity that the claim applies to. A claim about
the agent is an experience fact. Every other claim is a world fact.

The application labels each speaker in a conversation as agent or external, and
extraction uses the label to know which entity is the agent. The label covers
the main agent and each sub-agent, so a claim about a sub-agent is also an
experience fact.

The class splits the two questions that an agent asks of its memory. "What have
I done" reads experience facts. "What is true of Bob" reads world facts.
`consolidation.md` keeps the two apart in an observation, and `recall.md` lets a
caller filter on the class.

### Origin

Extraction always writes an inferred fact. It never marks a fact stated, because
it cannot separate a claim that a speaker asserted from a claim that extraction
concluded. The application writes a stated fact through the operation below.

A stated fact outranks an inferred fact when the two disagree. Consolidation
applies this rule, and recall scoring gives a stated fact a boost.

### Temporality

A fact can hold for a period: "Bob was in Rome last week". A fact can start at a
time and continue: "Bob moved to San Francisco in March". A fact can have no
temporality: "Bob speaks Portuguese". Every fact carries the time of
observation, whatever its temporality.

A fact stays as extraction wrote it. Nothing about one changes after it is
written, its range included.

### Source and scope

A fact that extraction produces links to the chunk it came from. Through the
chunk it reaches the document, and through the document it reaches the
conversation. The fact belongs to the scope of the pass that produced it, and
`partitioning.md` gives the rule for its tags.

### Graph

A fact links to the entities that its claim names. `entities.md` gives them, and
it gives the connections between facts that mnemonic computes at recall rather
than stores.

## The written fact

The application can write a fact directly. This serves the participant who says
"remember that I prefer meetings in the morning". It also serves an application
that seeds memory with what it knows before the first conversation.

A written fact holds the text that the application supplies. It has no source
link, and its origin is stated.

The application supplies the tags. Mnemonic stores the fact one time for each
pass that those tags select, which is the rule that `partitioning.md` gives for a
chunk. A written fact with the tags `(user:bob, team:engineering)`, in a
partition that declares the sliced scopes User and Team and one unsliced scope
that takes everything, becomes three rows. Each row belongs to one scope, so
consolidation tracks each row on its own and each row feeds the observations of
its own scope.

A written fact that no pass selects is stored one time, under no scope, with the
tags the application supplied. A recall returns it like any other fact.
Consolidation never reads it, because an observation is written from the facts
of one scope and this fact belongs to none. A partition whose scopes select none
of what a fact holds keeps every written fact this way, and so does a call that
passes no scope at all.

This is what the application asked for. It said to remember something, and
whether any scope distills what it said is a question for the configuration of
the partition. A refusal would lose the statement over a question the
application did not ask.

A written fact that a pass selects enters consolidation in the way that an
extracted fact does.

### The tier of a written statement

A written statement has one origin, one time of observation, a class, a
temporality, and direct entity links. Those are the properties of a fact.

An observation has facts under it and a chronology across them, and it reaches
its entities through those facts. A written statement has none of the three. A
written observation would also have no place in the graph, because an
observation reaches every entity through its facts and this one would have no
facts to reach through.

The durability that a participant asks for when they say "remember this" comes
from the origin field. A stated fact outranks an inferred one, so consolidation
carries the statement into the observation that it builds. Authority is needed
at the fact tier for other reasons as well, so a field there serves more than
this one case.

### Why the application writes a fact

A participant who says "remember this" in a conversation has already produced a
document, and extraction reads that document. A second way to mark a span inside
a turn would reach the same fact through a second path.

The write operation covers what extraction cannot reach: a claim that the
application composes, in the words that it chooses, with no LLM call and with no
document behind it.

## Extraction

Extraction reads a run of chunks, and the chunks before that run with it. It
runs one time for each set of extraction instructions among the scopes that the
chunks fall in, and each call writes the facts of every scope that shares those
instructions. Two scopes with different instructions write different facts from
one chunk, because the content that matters to a team differs from the content
that matters to one person.

Two scopes with the same instructions would make the same call, so mnemonic
makes it one time and writes the facts for each of them. A partition where no
scope supplies text costs one call for each run of chunks, whatever the number
of scopes.

`partitioning.md` gives the fan-out rule, the example, and the group.

`entities.md` gives the connections between facts that mnemonic computes at
recall instead of storing.

### The batch and the window

Extraction reads a **batch**: a run of chunks that one call covers. A batch
holds the chunks of one conversation, in the order they were said, or the
chunks of one document that belongs to no conversation. Unrelated text never
shares a call: a claim of one conversation says nothing about another, and a
document on its own is reference material that says nothing about the rest.

The call also reads a **window** of chunks before the batch, as background. The
window is the overlap between one batch and the batch before it. A claim that
runs across the head of a batch is therefore whole in that call, because the
text it needs is there.

Every span of chunks up to the size of the window is whole in at least one
call. Reading one chunk in each call gives the same guarantee and pays for the
window again for every chunk: with a window of three, the text of each chunk
goes to a model three times. A batch pays for the window at its head alone, so
a run of fifty chunks costs the text of fifty-two rather than of a hundred and
fifty.

Each chunk of a call carries a label, and a fact names the labels of the chunks
it came from. A fact is written against the last chunk of the batch that it
names, which is where the claim is complete, and a fact that names none of them
is written against the first chunk of the batch.

A chunk carries the speaker of its document, and a document that names none
carries no speaker. A document of one turn names the person who spoke it, and
every word of the chunk is theirs. A document of a whole conversation names no
one, and who said what is stated inside the text. The label of a chunk states
the speaker only in the first case, so nothing tells a model that the words of
several people belong to one.

The size of the window is the longest span that a claim can cover and still be
whole in one call when it runs across a cut. A window of one chunk reads each
batch with nothing before it.

### The pending set and the batch that is packed

A chunk waits for extraction in the store, one row for each scope that reads it.
A planning run writes those rows, from the scopes the application gave it, and a
backfill writes them for the content that came before a scope.

A document is planned one time. It holds a flag that a planning run sets when it
queues the work, and a run reads only the documents that hold the flag clear. A
planning run therefore takes every scope of the partition: a run that took some
of them would close the documents it read against the rest, and those scopes
would see that content again only through a backfill. Nothing enforces this.

The flag is set when the work is queued and not when it runs. Work that is
discarded rather than run leaves the document planned and its content
unextracted. A job is expected to run, or to be put back in the queue once
whatever made it fail is fixed. `partitioning.md` gives the backfill.

A planning run takes the scopes it was given as one encoded value, and the
statement expands them and matches each document against them. Matching is
set-based: one statement covers every document and every scope, whatever either
comes to. The rule that decides which scopes select a document therefore lives
twice, in Go and in the statements of each store, and the two agree by
inspection rather than by construction.

What a batch holds is decided when a planner packs it, from everything that is
waiting at that moment. It cannot be decided when the content arrives, because
the chunks that follow a chunk are what a batch is made of.

One process packs at a time, because packing reads the whole set and is cheap,
and every process runs the batches it produces. The planner writes one job for
each batch, and holds the rows of that batch against that job, so two planners
pack different batches. `queue.md` gives the job.

A run is cut where the content is cut, where the scopes that wait for a chunk
differ, and where the budget of a batch is met. A batch that meets neither
budget waits a short time for the chunks that follow it. A bulk ingest fills a
batch at once and waits for nothing; a conversation that arrives one turn at a
time waits that time and then reads the turn on its own.

The answer of a call grows with the batch, so a batch can be too large for a
model. A call that is refused fails the work, and the policy decides what
becomes of it. The batch is not taken apart: a call reads the window of chunks
before the batch as background, and a refusal of that background stands however
the batch is divided. The chunks of a refused batch leave the pending set, so
no planner writes the same call again, and the failed job is what still names
them. A batch that failed writes no fact. `queue.md` gives which failed jobs
are kept to be put back in the queue.

Each unit of this work records what it did when it ends: the chunks it read,
the facts it wrote, the calls it made and what they cost in tokens. One record
covers one batch, and it holds the reason where the work failed. A merge over a
boundary records the same way. `consolidation.md` gives the records that a pass
writes, which are the same idea for the other half of the work.

### The facts that another batch replaces

A batch reads the chunks before it as background, so a claim that runs across
the head of a batch is written by that batch and by the batch that read those
chunks as its own source. Both calls write a fact, and the two say one thing
with different amounts of it.

A fact that names a chunk before its batch records a **conflict**: the fact,
and the chunk it drew on. The scope of the comparison is the scope of the fact.

One call reads the facts a conflict names and the facts of the chunk it names,
and states which of them another fact replaces. Mnemonic keeps the fuller fact
and marks the other one merged. A merged fact stays where it is: no arm of a
recall returns it, its links are unchanged, and it records the fact that
replaced it. A fact that replaces one can be replaced in its turn, so the marks
form a chain, and the end of a chain is the fact that a recall returns.

A conflict waits while the chunk it names is still waiting for extraction,
because the facts it is to be compared with are not written yet. The batch that
holds the other half is what it waits for.

The call reads one boundary and no more, and it decides between two versions of
one claim. That is the same question whatever a scope attends to, so a scope
adds no text to it and the facts of each scope are decided among themselves.

Inside a batch there is no conflict. One call reads the whole run one time, so
a claim of that run is written one time.

### Temporality

Extraction reads the time of a fact from the content. For each fact it returns
a start, an end, an expression, and the time in words. Each one is optional.

The prompt carries the time of the document, which is when the content was said.
A relative expression resolves against that time, so "last week" in a document
from March resolves in March, whatever day the extraction ran.

Mnemonic checks a returned date against the time of the document and drops one
that falls far outside any plausible distance from it. A model that writes the
year 0219 from a typo would otherwise put a fact eighteen centuries from the
content it came from, where no window that covers that content reaches it.

**The range is approximate on purpose.** "I moved in March of 2015" is written
that way because the speaker does not know the day, although the move happened
on one day. Mnemonic stores a start and an end, and it stores no granularity, no
timezone, and no mark for a range that is still open. Each of those would ask
the content to be more exact than it is.

The range serves the window of a recall, which overlaps one range with another
and needs nothing finer.

**The expression states what the range holds, in words.** A range of one month
reads the same whether the content said "April" or something vaguer, and the
range does not say which. The expression does, as precisely as the content
allowed. It is empty whenever the range is.

**The time in words covers what no range holds.** "Soon", "after the retro" and
"every Tuesday" place a fact in time and resolve to no dates. Extraction returns
them resolved against the time of the document where that helps, such as "soon
after 14 March 2025". Mnemonic writes them into the text of the fact, so a
search over words and meaning finds them. A fact that the content places in time
always holds one, whatever its range.

A range is as exact as the chunk that the fact came from allows. Extraction
reads one chunk, so a fact that opens a period and a later fact that ends it are
two facts with two ranges, and an observation is where the two are read
together: its text gives the order and its span covers both. `consolidation.md`
gives the observation.

## Embeddings and the lexical index

Both arms of a recall read something that a write put there in advance.
`recall.md` gives them.

### What is embedded

A chunk, a fact, an observation and a conclusion each carry an embedding.

A chunk waits in the embedding set until it is embedded. The store holds that
set. A unit of work on the pool reads a group of records from it, embeds their
text, and writes the embeddings back.

Extraction embeds a fact as it writes it, and consolidation embeds an
observation before the write. Focus work does the same for a conclusion. Each of
the three already runs on the pool and already waits on a model, so one more
call adds no delay that matters. A written fact is embedded in the call that
writes it.

A fact is written with a vector in every format the engine writes, or it is not
written. Extraction work whose facts the embedder does not take fails, and the
work runs again. Consolidation searches by meaning with the vector a pending
fact holds and embeds no fact.

A chunk takes the other path. The ingest call chunks the document and writes the
document and the chunks together, and it computes no embedding. An embedding is
a call that leaves the process, and the ingest call holds a write transaction.
The chunks enter the embedding set, and the work that drains it reaches them
soon after.

### What a record costs

Every record holds what it costs against a budget, in tokens, and a recall reads
that number rather than the text. A recall can therefore choose what to return
before it reads anything.

The ingest call writes the token estimate of each chunk. Extraction,
consolidation and focus work each write the token estimate of what they write,
inside the call that writes it. One estimate measures every record, so the costs
that one budget adds up are in one unit. `recall.md` gives the estimate.

### The embedding format

An embedding is stored with the format that produced it, which is the model and
the number of dimensions. A comparison runs between two embeddings of one format
alone, so a partition that holds two formats answers correctly from each and
mixes neither.

An embedder states its format, and mnemonic reads that before it calls one. The
format is what selects the records that hold no embedding in it, and a format
that is known only after a call would leave that question unanswerable until
something was embedded.

Each provider holds its vectors in the way its database does best, and each way
is a hard requirement of that provider. The SQLite provider requires the
sqlite-vec extension, and a PostgreSQL provider requires pgvector. Mnemonic
supplies no path that searches meaning without one. `entities.md` states the
same for the index that resolution reads.

### Which embedder a partition uses

An application supplies an **embedding provider**, which states the embedders of
one partition. Mnemonic states the partition, and the provider answers with the
active embedder and the pending one. An application that runs one embedding
model for everything supplies a provider that answers the same way for every
partition, and mnemonic holds the option that builds one.

A provider rather than one embedder for the engine, for the reason that a model
provider gives in `overview.md`: which model a piece of work runs on is the
configuration of the application. A product whose tenant configures its own
embedding model has one embedder for each partition, and a store that takes one
claimant at a time gives that product one engine, so an engine with one embedder
would leave it no place to put the second.

An engine reads the set of a partition one time and holds it, with a batcher for
each embedder in it. A change to which embedder a partition uses therefore
applies when a new engine opens. The format of a partition holds while its
records do in any case, because the move below is what changes a format.

### The move to a new embedding model

A partition has two embedders: the **active** one and, while it moves to a new
model, a **pending** one.

A query embeds with the active embedder, and a search over meaning reads the
vectors of that format. A process that holds both embedders embeds each record
it writes with both, so the record holds a vector in each format.

The move takes four steps.

1. Every process takes the new model as its pending embedder. The processes are
   replaced one at a time, so for a while some of them write only the old
   format.
2. Once every process holds the pending embedder, the application runs the
   **re-embed** with the new model. It reads the records of every partition
   that take an embedding and hold none in the new format, a batch at a time.
   It embeds each batch and writes its vectors, until no such record is left.
   It runs in the call and not on the queue, so the application runs it from a
   process of its own.

   Which records take an embedding is read from the store rather than guessed
   from the vectors they hold. A chunk takes one where the indexing of its
   document asks for one, and a chunk of a document that asked for none stays
   without one. Every fact and every observation takes one. A record that lacks
   the format therefore takes it whether it holds another format or no vector
   at all, so a chunk whose embedding work was lost, and a record written while
   the store had no embedder, are made good by the next re-embed rather than
   left out for ever.
3. Every process takes the new model as its active embedder, and a search over
   meaning reads the new format.
4. The application calls **cleanup** with the formats to keep, once every
   process holds the new one. Cleanup removes every embedding of every other
   format. The formats are stated rather than read from the engine, because an
   engine holds the set of each partition it has read and answers for no
   partition it has not. A cleanup that names no format is refused.

A text that the new model refuses stays without a vector in the new format, and
the re-embed reports how many it left. Once cleanup removes the old vector of
such a record, a search finds it only by its words.

A re-embed that stops takes up where it stopped when it runs again, because it
reads only the records that still lack the format.

A re-embed computes its vectors outside a transaction, so a record can change
while a batch is embedded. Each vector is written only while the record holds
the text it was computed from and no vector in the new format. A record that
another process gave the new format keeps that vector, and an observation whose
text was written again takes no vector of the text it held before.

The re-embed and the cleanup read no partition: each of them covers every
partition the store holds. A re-embed writes one format, so an application whose
partitions hold more than one format runs it one time for each of them, with the
embedder of that format.

### What goes into the lexical index

The index holds more than the text of a record.

For a fact, an observation and a conclusion it also holds the names of the
entities the record links to. A fact whose text reads "he" is then found by a
search for Bob. The cost is one string at write time.

A chunk links to no entity, so only its text is indexed.

The index holds no date. A record is placed in time by its period and by the
day its content was said, and a recall narrows to a stretch of time with a
window over those dates. `recall.md` gives the window.

## The work

Extraction is an LLM call for each run of chunks, and for more than one when
the scopes of those chunks hold different instructions. Mnemonic therefore does
not run it inside the ingest call.

The application runs the work. It takes pieces of work off the queue, runs each
one, and asks again, on the goroutines and at the rate it chooses. Mnemonic
starts no goroutine of its own. `queue.md` gives the queue and the claim.

The store holds the set of work that is pending. A process that stops with work
in flight therefore resumes that work on the next run. Mnemonic commits its work
in units, so a cancelled task loses at most the unit in flight and the store
still holds the rest as pending.

The ingest call writes the document and its chunks in one write transaction, and
it fans out nothing: it reads no scope and queues no work. A planning run is
what reads the documents an ingest wrote, matches each one against the scopes
the application gave it, and queues the work that distills them.

Consolidation runs later, on the triggers that `consolidation.md` gives.

### What is readable when a call returns

The ingest call writes the document and its chunks, so a recall of that
conversation returns the new turn as soon as the call returns. Working memory is
what an agent needs inside a conversation, and it waits for nothing.

The embedding of a chunk arrives later. A recall that must select scores a new
chunk on its match on words, and the search by meaning could not have reached
it, so an estimate stands in for what that search would have said. `recall.md`
gives the estimate. A recall with no query reads no index and no embedding at
all, so a new turn is in it whatever the work has reached.

A document that asks for no indexing is absent from both. Its chunks feed
extraction, and a recall that names its conversation and no query is what
returns them.

The facts of that document arrive later, and the observations later still.
Mnemonic hands back no token to wait on, and the application needs none: the
long-term tiers are how memory improves between conversations, and no agent
turn depends on a fact that was extracted a moment ago.

The written fact is the exception. The application composes it, so there is
nothing to extract, and mnemonic embeds it and writes it inside the call. A participant who
says "remember that I prefer morning meetings" therefore has a fact the moment
the application writes one.

## Removal

An application can remove a document. Mnemonic removes the document and its
chunks.

The removal cascades. Each fact that extraction took from a chunk of that
document goes with it. Each observation that holds one of those facts is marked
dirty, and the next consolidation pass of its group writes it again from the
facts that remain. `consolidation.md` gives that pass.

The mark commits with the removal, and no work is queued with it: the marks of a
group are a set, and the pass of that group drains them. The planning of
consolidation queues a pass for every group that holds a mark, so no observation
is left stale with nothing coming for it. An observation keeps its text until
that pass runs. A removal is therefore complete at the document, the chunk and
the fact at once, and it reaches the observation when that pass has run. A
rebuild is an LLM call, so nothing makes it immediate.

A document removal reaches no written fact, because a written fact has no
document. The application removes a written fact directly, and that removal
marks the observations that hold it in the way that a document removal does.

### Removal in bulk

An application can remove records in bulk. The operation takes one tag and one
record type.

**Document.** Mnemonic removes each document that carries the tag. The cascade
above takes its chunks and its facts, and it marks the observations dirty.

**Fact.** Mnemonic removes each fact that carries the tag, and the observations
that hold those facts go dirty. This reaches a written fact.

**Observation.** Mnemonic removes each observation that carries the tag. An
observation carries its scope tag alone, so this takes the observations of one
scope tag value. Their facts stay.

**Conclusion.** Mnemonic removes each conclusion that carries the tag. The
history of that focus and that scope tag value goes with them.

A fact keeps the tags of its source, so a removal of the facts tagged `user:bob`
reaches every fact that came from Bob's content, whatever scope extracted it.
`partitioning.md` gives the tag rule.

This is how an application forgets a person: it removes the documents tagged for
that person, and then the facts, the observations and the conclusions that carry
the same tag. An application that must forget by some property therefore applies
a tag for that property when it ingests the document.

## Open questions

None.
