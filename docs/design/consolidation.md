# Consolidation

This document gives the two tiers that background work produces: the observation
and the conclusion.

## Observation

An **observation** is a claim that consolidation builds from facts. Observations
are the long-term memory of the system, and most recalls return them.

An observation holds:

- an identity;
- a topic, which is the one thing it is about;
- the text of the claim;
- a class, which is world or experience;
- the scope that the observation belongs to, and the scope tag;
- links to the facts under it;
- a start time and an end time;
- a time of last change.

An observation carries the scope tag alone. It carries no source tags, because
its facts come from many sources and their tags disagree.

### Topic

The **topic** of an observation is the one thing it is about: a person, a place,
an object, a decision, a count, or another such thing. Consolidation writes it
when it opens the observation and never writes it again.

A topic that would have to change is the sign that one observation covers two
things, or that two cover one. The answer to either is a split or a merge, and
both are below, so nothing needs a topic to move.

### Class

An observation holds world facts only, or experience facts only. Consolidation
never mixes the two classes in one observation. "What the agent did" and "what
is true of Bob" answer different questions, and a recall can ask for one alone.

### The batch

Consolidation reads the facts that are pending in one group, oldest first: the
facts of one scope that hold one scope tag value and one class, because an
observation holds one of each. It makes batches from them.

A batch holds up to eight facts, and it holds fewer when what the call carries
reaches a budget of tokens first.

The facts of a batch are chosen from a pool, which is a page of the oldest
pending facts of the group, and consolidation tops the pool back up as it spends
it. The oldest facts of a group are a stretch of one conversation rather than a
sample of the whole store, so a batch covers facts that are near each other in
time as well as in meaning, which is what an observation is about.

A pass reads the group from the start again when an observation has taken every
fact it read, and it stops on a round where no observation takes one.

A fact is consolidated one time, and it gives its content once. It goes back to
the pending set only when no observation states it any more: after a merge, a
split, or a rebuild that puts it in no text. Nothing about a fact changes after
it is written.

The batches of one group run in waves, and *The wave* below gives what a wave
does. Groups run together, because they write the observations of different
scope tag values or of different classes.

### One batch

For each fact of the batch, mnemonic recalls the observations of that fact's
scope, with the text of the fact as the query and a budget of 2000 tokens,
which holds several observations rather than one. It keeps a record of which
observations came back for which fact.

It then makes one call with every fact of the batch and every observation that
came back. The call returns actions, and mnemonic runs them in one order:
deletes, then updates, then creates. Deletes run before creates so that they
free room before the creates take it.

### The wave

A **wave** is the batches of one group that run at one time. The application
sets how many, and a wave of one runs the batches of a group one after another.

Nothing a wave decides reaches the store until every batch of it has answered.
The batches of a wave read the same observations and none of them reads what
another decided, so two of them can ask to change one observation. The wave
settles that before it writes.

**An observation that more than one batch asked to change is decided again.**
One call reads those observations as they now stand, and the facts whose actions
asked for them, and it answers for all of them together. A merge holds its
observations in one set, because an answer that folds one into another has read
both.

**Every create is held back.** Two batches that read no writes of each other
would each open an observation for one thing. The facts of every create of the
wave therefore go to one call that opens observations between them, and that
call reads what it has opened as it goes.

A wave of one batch has neither step to run, and it costs neither call.

### The split

An observation grows as facts arrive. When its text has grown past a budget
since the last time this was asked, one call reads the observation and the facts
under it, and it decides whether the text covers topics that can each stand on
their own.

Where it does, the observation gives way to one observation for each of those
topics, and each takes the text of its topic and the facts that state it. The
call moves text and writes none of its own, so what an observation said is what
its parts say. A call that finds one topic changes nothing.

This is the answer to an observation that has come to cover two things. *Topic*
above gives the other half of the rule: a topic never moves, so an observation
that would need a new one is split instead.

### The write

Mnemonic computes the embedding of each new and rewritten observation before it
opens a write transaction. Every call that leaves the process therefore happens
outside the transaction: the recall, the model, and the embeddings. A store
holds one write transaction at a time, so a transaction that waited on a model
would stop every other write in the store.

An observation is written with a vector in every format the engine writes, or
it is not written. The later waves of a pass find it by meaning, and the check
against a near duplicate reads its vector. An embedder that fails for the text
of a wave or of a rebuild fails the pass: nothing of that wave is written, and a
rebuild leaves the observation dirty with the text it held.

One write transaction then applies the deletes, the updates and the creates,
and it marks the facts consolidated. Mnemonic sets that order, and
the store applies each call as it arrives. A crash before the transaction leaves
every fact pending and costs one repeated call. A crash inside it rolls back to
the same place. Nothing writes an observation without marking the facts that
produced it, and nothing marks a fact without writing what it produced.

The mark is a field of its own. Consolidation writes no general "last changed"
time on a fact, because the staleness of a focus reads changes to the material
under a scope, and a mark that looked like a change would make every pass mark
every conclusion stale and run focus work over material that did not move. Work
is scheduled from fields that exist for scheduling.

### What the call is asked to do

- **Prefer an update to a create** when an observation matches. One observation
  with many facts under it is better than many observations with one fact each.
  A create is correct for a distinct claim that no observation covers.
- **Write one observation for each distinct facet.** A count, a named entity, a
  relationship and a decision are four observations. Consolidation never puts
  them in one.
- **Match on the entity or the facet, and not on the subject area.** A fact
  about item X updates the observation about X.
- **Change every observation that the fact affects.** A fact that takes C out of
  a group changes the observation about C and the observation that lists the
  group.
- **Keep what happened.** Delete an observation only when a later one restates
  it exactly, or when it means nothing.
- **Compute nothing.** "I have two dogs", and later "I have a dog named Rex", do
  not make three dogs, because Rex can be one of the two.
- **Change one observation one time in a response.** Two changes to one
  observation would overwrite each other.
- **Give a reason for every action.** The reason for a create must say which
  observations were considered and why none of them matched.

Write each observation in the language of its own facts. When the facts of one
observation are in several languages, the language of the majority wins. When an
observation is in a different language from the facts that update it, write the
text again from the start rather than edit it in place.

### What the model writes, and what mnemonic computes

The model returns text. Mnemonic computes everything else.

A create takes the scope tag of the pass and the time bounds of its facts. An
update adds the new facts to the observation, widens its time bounds, and takes
the new text. The model is not asked for a scope tag, so an observation can
never take a scope that its facts do not have.

When a pending fact disagrees with an observation, the origin of the fact
decides the outcome. A stated fact outranks an inferred one, so consolidation
prefers a statement that a participant made to a claim that extraction
concluded. `ingest.md` gives the origin field.

### Three checks against a duplicate observation

The model writes a near duplicate even when the observation that matches is in
front of it. Three checks catch them, and the cheapest runs first.

1. **Equal text.** A create whose text equals an observation that the model was
   shown, or equals the text of an update in the same response, is dropped. The
   comparison is against text that is already in memory and costs nothing.
2. **Near text.** A new or rewritten observation within 0.97 cosine of a
   different observation goes to a second call that compares those two alone and
   decides to merge them or keep both. This runs on an update as well as a
   create, because a rewrite can move an observation next to one that the first
   check cannot see.
3. **Collapse.** Several updates to one observation in one response become one
   update, which keeps the last text and joins the source facts.

Before all three, an update is refused unless its target is one of the
observations the call was shown, which is every observation that the recall of
any fact of the batch returned.

### The recall inside this pass

This recall looks for the observation that is nearly the same as a fact, and
that is not what a recall for an application looks for.

An observation like that stands at the top of one arm and is absent from the
others, so a fusion that rewards agreement between arms scores it low and can
push it out of the budget. The fusion here gives the top result of each arm a
place instead. `recall.md` gives the arms and the default fusion.

A recall that fails fails the whole batch. An empty result would hide the
matching observation from the model, which would then write a duplicate.

### When a batch fails

A batch fails for two kinds of reason, and each needs a different answer.

**A technical failure** is a timeout, a rate limit, a connection that closed, or
any other fault in the system that ran the call. The facts stay pending, nothing
is marked, and the next pass reads them again. A fault that repeats is a fault
to fix, and mnemonic records nothing about the facts for it.

The LLM extension point reports which kind a failure is. A provider knows
whether it refused the content or failed to answer, so the interface carries
that answer through and the core reads no error text to work it out.

**A refusal** is the model or its provider that will not take the content.
Those facts cannot be consolidated however many times mnemonic runs them, so
they have to leave the pending set. Without this, one refused fact holds up its
scope for as long as the partition exists.

A refusal is about the content of the call, and a call reads the observations a
fact belongs to and the facts under them. The material a half would be built
from is therefore not the material of that half, so a refusal stands however the
batch is divided. Mnemonic takes every fact of the batch out of the pending set,
with the reason recorded on each one, and the pass goes on to the batches that
follow.

A fact that leaves the pending set this way is still a fact. Recall returns it,
its links are unchanged, and it reaches no observation. The application can
return it to the pending set.

The batch budget is what keeps a call within the model. A fact goes in a batch
only where its material fits the budget, except the first, which always goes in.
So a batch above the budget holds one fact, the budget cannot make it smaller,
and a model that refuses it refuses it the way it refuses any other content.

### The dirty observation

An observation goes dirty when a fact under it is removed. `ingest.md` gives the
removal that causes this.

A rebuild reads the facts that remain under a dirty observation and writes its
text again. The observation keeps its identity, so a conclusion that links to it
still resolves. An observation whose last fact is removed is archived.

The call can put a fact in no text. That fact is unlinked from the observation
and goes back to the pending set in the same commit, so a later batch of the same
pass reads it again. The observation then holds only the facts its text comes
from, and its period is the union of the periods of those facts. A fact that the
call puts in a text stays consolidated.

**Removing a fact marks every observation that held it.** The mark commits with
the removal, and nothing else is written: the marks of a scope are a set, and
the pass of that scope is what drains it. The application asks for no rebuild
and waits for none: a removal is complete for a recall of facts at once, and for
a recall of observations when the next pass has run.

**A pass writes again what lost a fact before it reads anything else.** A wave
reads the observations that a fact matches, so a wave that ran first would read
text that says what its facts no longer say, and would write its own text over
the rebuild. Draining the marks first is what keeps the two in order, and it is
why a rebuild needs nothing of its own to keep it apart from a pass: it is part
of one.

The observations that lost a fact are independent of each other, because no two
hold one fact, so a pass writes them again as many at a time as the width of a
wave allows.

An observation that a model will not write again keeps its mark. The pass counts
it and moves on, and the next pass reads it, so one refusal holds up nothing
else. A page that writes none of its observations again ends the drain rather
than reading the same page for ever.

### The archive

Every change to an observation writes the state before that change to an
archive. A merge archives each observation that does not survive. An update and
a rebuild archive the text that they replaced.

The archive holds no foreign key. Its rows name facts and observations by
identity, and those rows can be gone. This is what lets the live tables keep
their referential integrity while the archive keeps a record of what was there.

An archived observation is invisible. No recall returns it, no rebuild reaches
it, and no consolidation pass considers it. A merge therefore ends the life of
an observation at the moment it commits, and an identity that an application
still holds stops resolving.

The archive of one observation is capped at 50 rows. Each write removes the
oldest rows of that observation above the cap, so the archive needs no pass of
its own to stay bounded and no partition grows without limit through it. The cap
counts the rows of one observation, so an observation that changes often keeps
its recent history and loses its first states.

Nothing in mnemonic reads the archive. It is there for a person who asks why an
observation says what it says, or where one went, and the operation that reads
it takes one observation and returns its states, newest first. The observation
does not have to exist: the last state of one that a merge ended is in the
archive, which is what says where it went.

### What takes the place of forgetting

Mnemonic removes nothing because it got old. Memory changes when new facts
arrive. A fact that says a claim stopped holding updates the observation that
carries that claim, and the observation records the change in its text and in
its span. "John moved to California in March 2015" therefore replaces "John
lives in Texas" through the ordinary pass, and no timer and no decay rule are
needed to reach that result.

An application that wants a record gone removes it. `ingest.md` gives removal by
document and by tag. The application can also delete a fact, an observation or a
conclusion directly.

A deleted observation stays deleted. Its facts remain, and each of them was
consolidated one time, so no later pass builds the observation again.

### Time

The start time and the end time of an observation are the union of the start
times and the end times of its facts, taken at the time the observation is
written. A fact with no temporality contributes nothing to that union. An
observation whose facts all carry no temporality therefore has no start and no
end, and a window of a recall reaches it through the days its facts were said
on and not through a period of its own.

A fact never changes, so the union stands until the facts under the observation
do: an update that adds a fact widens the span, and a rebuild after a removal
narrows it.

### The timeline

The text of an observation is timeless. It says what is known about the topic
over all the time its facts cover, and it holds no date of its own.

The dates are on the facts, so the events under an observation are the facts of
it that hold over a period, oldest first by the day each period starts. Each one
carries the day the content that states it was said, because a claim about last
week can be said at any time after it. A recall asks for these events with the
observation, and `recall.md` gives what they cost against the budget.

The start time and the end time of the observation give the span. The events
give the steps inside it, and the text says what is known.

### Graph

An observation stores no entity link. Its entities are the entities of the facts
under it, and a recall computes them when it needs them. An observation has no
link to another observation. `entities.md` gives the entity records and the
relation records.

### Triggers

Consolidation runs on a schedule, and when the application asks for it.
`ingest.md` gives the work that produces the facts it reads.

A pass covers one group of a scope: the facts and observations of that scope
that hold one scope tag value and one class. An observation holds one of each,
so no observation holds the facts of two groups, and the groups of a scope and
the scopes of a partition consolidate beside each other. A pass begins by
writing again the observations of its group that lost a fact.

One pass of a group runs at a time, and the job that carries it is what keeps
to that: the queue holds one pass for a group, and one claimant holds that one.
Every pass comes from a job, the call that an application makes included: it
queues the passes of the groups that have something to read, waits for them,
and reads what they recorded. A second call that arrives while a pass runs
therefore waits for that pass rather than starting one beside it.

The worker pool decides how many passes run at a time. A pass makes no more
calls of one kind at a time than the width of a wave, so the calls one pass
makes are bounded by that width, and the calls of a fleet by its workers.

### What a pass records

A pass writes one record when it ends, whether it finished or stopped: the
group it read, when it ran, what it did, what its calls cost in tokens, and
where its time went. A pass that stopped records the reason as well.

Nothing in mnemonic reads them. An application reads them to see what its
memory costs and how that moves as its content grows, and the call that waits
for a pass reads the record of that pass to say what it did.

A store keeps the newest records of each group and removes the rest, so the
history is bounded without an operator pruning it.

Extraction records the same way: one record for each batch of chunks and each
merge over a boundary, holding the chunks it read, the facts it wrote, the
calls it made and what they cost. `ingest.md` gives that work.

The periodic work that `queue.md` gives finds the groups that hold work and
queues one pass for each. The passes run on the pool, so a store of many
partitions consolidates as many groups at a time as the fleet has workers.

The application can call the operation instead, for one scope or for every
scope of a partition, and turn the schedule off. The call is cancellable, and
cancellation is safe: mnemonic commits its work in units, so a cancelled call
loses at most the unit in flight and the store still holds the rest as
pending.

## Focus and conclusion

**This tier is planned work. No code writes a conclusion, and no recall returns
one.** The design below is what it is to be. `TODO.txt` holds it with the rest
of what is still to build.

A **focus** is a configuration record under a scope. It holds a question that
mnemonic keeps an answer to, such as "How does this team prefer to communicate?"
The facts and the observations of that scope supply the material for the answer.

A **conclusion** is the answer that focus work writes. A conclusion holds:

- an identity;
- the text of the answer;
- a link to the focus that produced it;
- the scope tag value that it applies to;
- links to the facts and the observations that the work read;
- the time that the work wrote it.

A conclusion stores no entity link. Its entities are the entities of the facts
and the observations that the work read, and a recall computes them when it
needs them.

A conclusion carries no class. It answers one question, and the material for
that answer can be world facts, experience facts, or both.

Mnemonic evaluates a focus one time for each value of the tag key of its scope.
A focus under the Team scope therefore writes one conclusion for
`team:engineering` and one for `team:ui`.

The other tiers are built from the bottom up. A chunk makes facts, and facts
make an observation. A focus starts from a question and looks for the material
that answers it. A focus is therefore configuration, and the record it produces
is the conclusion.

### History

A refresh writes a new conclusion and archives the one before it. One conclusion
is live for each pair of a focus and a scope tag value, and that is the one a
recall returns.

The conclusion archive works in the way that the observation archive does. It
holds no foreign key, so a conclusion that cited a fact or an observation that
is now gone still reads correctly. Its cap is 50 rows, counted over one pair of
a focus and a scope tag value, and each write removes the oldest above it.
Nothing in mnemonic reads it. An application that wants to show how an answer
changed reads it directly.

A removal does not reach the conclusions in the archive. Each one holds the
answer that was current when the work wrote it.

### Staleness and work

Mnemonic marks the pair of a focus and a scope tag value as stale when the
material under that value changes: a new fact arrives, a new observation
appears, or an observation changes. A rebuild changes an observation, a
consolidation pass that updates one changes it, and a merge ends one. A removal
therefore reaches a conclusion through the observation that it changed.

Mnemonic marks nothing stale because of time. The application calls the focus
operation on its own schedule, and it is likely to call it often, because one
new observation can change an answer a great deal.

The application calls the focus operation, and one call drains the stale set.
Consolidation drains a pending set of facts in the same way.

Focus work reads differently from consolidation. Consolidation reads the facts
that are pending. Focus work reads across the facts and the observations of one
scope tag value, so it is the one operation that reads widely rather than from a
queue. This is why it has a call of its own, and why an application can give it
a schedule and a budget that differ from the other two.

The call is cancellable, and cancellation is safe. Mnemonic commits one pair at
a time, so a cancelled call loses at most the pair in flight and the store still
holds the rest as stale.

## Open questions

None.
