# Recall

**Recall** finds the records that answer a query, within a token budget. It is
the one read operation, and it returns records of any tier: the chunks of a
conversation, and the facts, the observations and the conclusions of a
partition.

## Working memory

**Working memory** names a tier of the model. It has no record type and no
operation of its own. It is the view of one conversation through the chunks of
its documents, and a recall that names that conversation returns it.

Such a recall names the conversation, the chunk type, the turn boost, and the
order the turns were said in. The budget then holds the turns that answer the
query, and the lift on the newest turns settles which of two matches to keep.
*A recall with no query* below gives what happens when there is nothing to
search for.

## Recall

A recall names:

- the partition;
- the query, which can be empty;
- an optional conversation, which narrows the chunks to the ones it holds;
- the types to search: chunk, fact, observation, and conclusion once that tier
  is built;
- zero or more tag matches, each a key and the values of it to take;
- an optional class: world or experience;
- an optional window of time;
- the boosts, which lift a record by what no search read;
- the order to return the records in;
- the token budget.

A record matches when it meets every match, and it meets one when it carries
that key with any one of its values. The values of a match are alternatives and
the matches are requirements, so more matches narrow the result and more values
of one match widen it. A recall that names no match takes every record of the
partition, and a match that names no value takes none.

This is the shape a caller needs. A request tagged `team:engineering` and
`team:ui` reads the records of either team, under one match of the key `team`. A
request tagged `company:acme` and `user:bob` reads the records that carry both,
under two matches. A caller that wants a union of two keys makes two recalls and
reads the two results, which is what lets it weigh them against each other: one
recall that merged them would fill one budget from one order, and the caller
could not tell which match each record answered.

A record holds one row for each tag it carries, and it carries as many values of
a key as its source did, so a match of one key over several values reads them
all. The key that a scope writes is the exception: the tag of a pass replaced
what the source held under it, so a record holds one value of that key.

The tag that a scope applies is matched like any other tag, and it is how a
recall narrows to what one scope produced. A scope states the key it writes, and
that key is its own: it need not be a key the content carries, and a record
holds one tag under it, because the tag of its pass replaced what its source
held under that key. A recall of that key and one value therefore reads the
records of that pass and no others.

A recall of a key that the content carries reads more widely, which is what it
is for. A scope that matches `user` and is keyed `audience` produces facts
tagged `audience:bob`, and those facts keep the `user:bob` they came with, so a
recall of `user:bob` reads them beside the facts of every other scope that came
from that document.

An observation carries its scope tag and no other, so a recall of two tags
matches no observation. Consolidation reads the observations of one scope tag
value, which is one tag, so it is unaffected.

A partition that declares one unsliced scope holds all of its content under the
tag of that scope, so a recall for that tag reaches it and a recall with no tag
reaches it as well. `partitioning.md` gives the two kinds of scope.

Mnemonic returns one ranked list and fills one budget from the top. Each record
carries its text, its time, and its provenance. The application decides what to
do with them. `overview.md` keeps mnemonic out of the prompt.

### A recall with no query

A recall with no query answers from the conversation it names. It takes the
chunks of that conversation that its tags and its time window allow, from the
newest turn back, while the budget holds them, and it returns them in the order
they were said. The walk stops at the first chunk that does not fit rather than
passing over it, so what comes back is the end of the conversation with no gaps
in it.

Nothing here searches. The lexical index and the embedding of a chunk are not
read, so the chunks of a document that asked for no indexing come back like any
other, and `ingest.md` gives that indexing. This is what an application reads
when it keeps the turns of a conversation and pays for nothing else: no index,
no embedding call, and no model.

A recall with no query and no conversation returns nothing. Nothing was asked.

### A recall with a query

A recall that names a query searches, however little the store holds: it
embeds the query, runs both arms, and fuses what they found. It returns the
records the arms found that the budget holds, and no record that neither arm
found. A chunk that asked for no indexing is absent from both arms, so an
application that searches its turns indexes them.

### The arms

Two arms find records: the search over words and the search over meaning.

Both arms produce candidates. Neither one takes what the other found and puts
it in a new order.

Each arm returns identities and its own order. It returns no content. Each arm
is also capped on its own, so one arm that expands widely cannot fill the pool
by itself.

**The depth is a ceiling, and an application sets it.** Each arm is asked for
that many records, whatever the budget of the recall. That number bounds the
answer as well as the search: each arm returns that many records at most, and
the merge of the arms returns that many at most, so a recall over a larger
store returns no more than the ceiling however large its budget is. Asking for
the ceiling costs the searches little more than asking for fewer: the search
over meaning computes the distance of every vector it allows, and the search
over words scores every record that matches, whatever the limit. What grows
with the depth is the merge and the rank attributes read for the records a
recall weighs.

A store above the ceiling loses no record to every query. Each query weighs the
records that its own arms ranked highest, so a different query weighs a
different set, and what a store above the ceiling loses is the chance for one
query to weigh a record that its own arms ranked below it. Those are the
records those arms ranked worst, and reading further to reach them costs the
search, the merge, and one row of each record that is weighed.

**The search over meaning** compares the embedding of the query with the
embedding of each record, and it returns the nearest. It compares two
embeddings of one format, and `ingest.md` gives the format. A record under a
minimum similarity is left out. The nearest records of a store that holds
nothing about the query are still the nearest, and a recall that returned them
would spend the budget on them.

**The search over words** reads the lexical index, which holds the text of a
record and the names of the entities that record links to. `ingest.md` gives
what a write puts in that index.

The graph is part of the search over words. The search over meaning runs first,
and the records it returns first are the seeds. The entities of the seeds go in
the same query as the words, and one score holds both. The entities weigh less
than the words, so a record that shares an entity with a seed and holds none of
the words is returned, low.

The seeds come from the search over meaning and not from the search over words.
Each seed reaches every record that shares an entity with it, so the graph
multiplies whatever it starts from. A match on words can be incidental, and one
word that two facts share is a thin reason to reach everything that either of
them names. A match on meaning is about the subject of the query, so what it
reaches is about that subject as well.

The graph adds no order of its own. A record that shares an entity with a seed
takes its place in the order of the search over words, under the records that
hold the words as well.

Both arms reach every type. A chunk links to no entity, so a seed reaches no
chunk and the search over words finds a chunk by its text. A fact, an
observation and a conclusion all link to entities. A fact stores its own entity
links, and `entities.md` gives the join that reaches the other two.

Time is not an arm. It is a window that narrows both arms, and a recall that
names none searches the whole store.

A record is in the window when it was said in it, or when the period it covers
overlaps it. Those are two different questions, and a caller asking about a
stretch of time means either: "what did I work on last week" is answered by what
was said last week, and by a claim of any date that says it holds over last
week. An observation is in the window when any fact under it is, because an
observation collects the facts about one topic over all the time they cover.

A window holds the moment it starts from and stops short of the moment it runs
to, so two windows that meet hold a record on the join one time. A window with
one end set is open at the other, which is how "before" and "after" are asked. A
record with no period of its own is still in the window when it was said in it,
and a chunk holds no time of its own, so a chunk takes the day the document it
came from was said.

The window narrows the searches and not what they returned. The number of
records it allows is what sets how deep each arm searches, so the budget is
filled from the records of that stretch rather than from whatever part of the
whole store happens to fall in it.

An arm for time would be the other design. Every record carries a time — a fact
the day it was said, an observation the days its facts were said, a chunk the
day of its document — so an arm over time returns nearly the whole store and
narrows nothing. What such an arm produces is an order, and distance from a
named moment is a poor one. Many records share a time: a document with no time
supplied takes the time of its ingest, so a corpus taken in one pass carries one
time throughout. A record near the time is not thereby about the query either,
so the arms that read the query settle the order whatever this one returned.

Time therefore says which records are in scope, and the arms say which of those
answer the query.

Mnemonic stores no edge for nearness in time. The window is a range query over
the times that the records already carry.

### Fusion

Mnemonic merges the arms with reciprocal rank fusion. Each arm contributes by
the place it put a record in, and the contributions are added:

```
score(d) = Σ over arms  weight × (K + 1) / (K + place of d in that arm)
```

This works on the order inside each arm and not on the number each arm produced.
Nothing has to bring a cosine distance and a text score onto one scale.

It also settles how the types compare. One ranked list across chunks, facts,
observations and conclusions needs no score that puts a chunk beside an
observation, because a place is a place in every arm.

**K comes from the depth.** The depth is how many records the recall asked each
arm for, which is the ceiling. K is half of it. A place means something
only against the number of records that were asked for, and K decides how much
of that shape the fusion reads: at half the depth, the top of a full list is
worth about three times its bottom, whatever the depth. The 60 that reciprocal
rank fusion is usually written with suits lists of thousands. Against a recall
that asked for twenty it leaves the top worth a third more than the bottom, and
the fusion then reads how many arms found a record and little about where they
put it.

One K covers both arms, because a recall asks both of them for the same number.
An arm that comes back short returned what it had: the fourth of four records
that reached a similarity scores as the fourth of what the recall asked for, and
not as the bottom of a list.

The `(K + 1)` puts the top of each arm at one. The weights then decide what one
arm is worth against the other, and a record at the top of every arm that ran
scores one. A score compares two records of one recall, and it does not compare
two recalls.

**An arm answers in three ways.** An arm that ran and did not return a record
put it below everything it did return, which is an answer and is worth nothing.
An arm that did not run gives its weight to the arm that did. An arm that ran
and could not reach a record says nothing about it, and an estimate stands in:
how often that arm returned a record that the other arm found, times what a
place in its list is worth on average. Both halves are measured for the query at
hand, so two arms that agree often give a generous estimate and two that agree
on nothing give none.

Only the arm that searches by meaning has a record it cannot reach, and only a
chunk is such a record. A fact, an observation and a conclusion take their
embedding in the call that writes them, so that arm covers them as soon as they
exist. A chunk takes its embedding from work that runs after the ingest call
returns, so a chunk exists for a time with no vector of it. `ingest.md` gives
that work.

**The rows are read once, for the records a recall keeps.** Before the merge,
mnemonic reads the rank attributes of every record the arms found: what it
costs, the day its content was said, its origin, and for a chunk whether it
holds an embedding. The merge reads the last of them, and the packing of the
budget reads the rest. Mnemonic then reads the full rows of only the records
the budget kept. Up to that point the recall has moved identities, orders and
attributes, and no text. This is what makes two wide arms affordable, and the
store interface must allow it.

### The boosts

The fused score is a number between zero and one, and the boosts multiply it.
The application names them, and a boost it does not name is not applied.

| Boost | Reads | Default range |
| --- | --- | --- |
| recency | the day the content was said | ±10% |
| origin | stated, or inferred | ±5% |
| turn | how far back a record sits in its conversation | up to +50% |

Recency answers "what is the latest information on this", which is why it counts
from the day the content was said and not from the period the claim covers. A
claim written last week about a decision of ten years ago is the newest word on
that decision, and it comes back ahead of what was said at the time. A record
with no date takes 0.5, which makes the multiplier exactly 1.0.

A stated fact takes the top of the origin range and an inferred fact the bottom,
so a claim a participant asked mnemonic to remember comes back ahead of an equal
claim that extraction concluded. A record of no origin takes 0.5.

The turn boost reads a conversation, so a recall that names none applies it to
nothing. The lift falls away as one over the distance back: the newest turn
takes all of it, the turn before takes half, and a turn five back takes a fifth.
It takes the place of a region of the budget held for the recent turns. An agent
normally needs what was said last, and the lift gives it that with no second
budget to divide. It multiplies what the arms said, so a record that no arm
returned scores nothing however recent it is.

None of the boosts is anything an arm searched for, so each says something the
fusion could not. A boost that read an arm's own output would count that arm
twice: once in the vote that decided the record's place, and again as a
multiplier on the score that place produced.

The count of facts under an observation is no boost. That count states how much
material one observation collects and not how well it answers a query, and the
observations that collect the most are the broad ones that a recall of any
subject reaches. A boost for it ranks an observation by its size.

The boosts multiply, and they do not add. Each one therefore changes a score in
proportion to its relevance. An added bonus would let a recent record of low
relevance pass an old record of high relevance. At their extremes the two
together reach about +16% and −13%, which reorders records of similar relevance
and cannot lift a weak match above a strong one.

A window of time and the recency boost read the same dates and answer different
questions. The window states which records are in scope. Recency orders what is
in scope by how current it is, so a window that reaches far back leaves every
record in it equally old and the boost decides nothing there.

Mnemonic supplies a second fusion beside this one: it takes the first result of
each arm, then the second of each, and so on. `consolidation.md` uses that one,
because the observation it looks for stands at the top of one arm and is absent
from the others, which is the case reciprocal rank fusion scores low.

### Filling the budget

A recall that asks for the timeline of each observation drops the facts that a
timeline states, and fills the places that frees from further down the list.
Without this a caller that asks for both gets the same content twice, once as a
fact and once as an entry of the timeline built from it. A recall that asks for
no timeline reads no entry, so every fact competes on its score: the text of an
observation is what a model wrote about its facts rather than the words of them.
Consolidation asks for observations alone and for no timeline, so it never meets
this rule.

Mnemonic then packs the list into the token budget. A record that does not fit
in what remains is skipped, and packing continues, so one long record does not
cost the shorter ones ranked behind it.

When nothing fits at all, mnemonic returns the first record whole. An empty
answer and "no such memory" must not look the same to the caller.

### The order of the result

The budget is filled from the records that score highest. The order that a
recall returns them in is a separate choice: best first, in the order they were
said in their conversation, or oldest first by the day the content was said. It
changes which record a caller reads first and never which records come back.

### Rules on the result

One conclusion is live for each pair of a focus and a scope tag value, and
recall returns that one. An observation or a conclusion that consolidation
archived is gone from the live tables, so no recall reaches it.
`consolidation.md` gives the two archives.

## The token budget

Mnemonic measures a budget with the token estimate. Every record holds its
estimate from the moment it is written, and a recall adds those numbers up. The
estimate runs in the process and calls no service.

An application supplies no tokenizer. Every path that writes a record writes
its cost, so a count that called a service would put a call on each of those
writes. A tokenizer that measured some records and not others would also put two
units in one budget: a chunk measured exactly beside a fact that was estimated.

A tokenizer of a model splits text into pieces that it learned, and a script
that it holds few pieces of splits into many tokens. The estimate therefore
counts by the kind of each character, and not by a count of characters alone. A
short word of ASCII letters is one token and a long one is more. A run of digits
is one token for each three digits, and a mark of punctuation is one token. A
character outside ASCII counts by its script: a Cyrillic letter is less than one
token, a Chinese, Japanese or Korean character is one and a half, and an emoji
is three. The package `internal/tokens` states the whole table.

The estimate errs high on purpose. An estimate below the true count overflows
the budget that the caller stated, which breaks something the caller depends on.
An estimate above it returns less content than the budget could hold, which
costs some quality and nothing else. Against a byte-pair tokenizer of a large
model, the estimate comes to between one and two times the true count over
prose, code, JSON and text in many languages, and to about one and a fifth times
for English prose.

## Open questions

None.
