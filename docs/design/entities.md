# Entities and the graph

This document gives the graph: the entity, how a name becomes an entity, the
relation, and the rule that bounds a traversal.

## Entity

An **entity** is a thing that facts, observations and conclusions are about: a
person, a team, a project, a place.

An entity holds:

- an identity;
- its name, in the form that mnemonic shows;
- the normalized form of its name;
- the count of the facts that link to it;
- the time it was first seen, and the time it was last seen.

An entity has no scope. It is global to its partition. Bob is one entity,
whatever scope observed him.

An entity has no edge of its own. Two entities are related through the facts
that name them both. "Bob works on localization" is a fact, and that fact links
to the entity Bob and to the entity localization.

An application can read an entity by its identity, and it can search entities by
name. It cannot create an entity, change one, or delete one. Resolution is the
only thing that creates an entity.

An entity lasts as long as a fact links to it. When the last fact that links to
it is removed, the entity is removed with the pairs it holds, and neither a
search nor resolution finds it again. An entity that stayed would return the
name of a person whose content was deleted, and it would still take the recency
term of the score and win a later spelling of that name.

A written fact carries entity names, which resolution turns into ids, or ids,
which mnemonic looks up. An application that wants one particular entity
searches for it and passes its identity. An application that names an entity
mnemonic has not seen passes the name, and resolution creates the entity from
it. `ingest.md` gives the written fact.

## Entity resolution

Extraction returns a list of names with each fact. Resolution turns each name
into an entity id before the facts are written.

Entities are global to a partition, and one extraction call can serve several
scopes, so resolution runs one time for a call. Every scope of the group links
its fact rows to the same entity ids.

Resolution produces a signal, and the graph of a recall reads it to rank.
Nothing else in the design reads it. A name that resolves onto the wrong entity
therefore costs some quality in one arm of one recall, and the procedure below
is cheap and approximate for that reason.

### Normalization

A name arrives as extraction wrote it. Mnemonic collapses runs of whitespace and
strips the ends. It leaves case alone, because the name is a display value.
Every comparison uses the lowercased normalized name, and mnemonic stores that
form beside the display form.

Two names in one fact that normalize to the same string are one name.

### The trigram set

Mnemonic builds the trigram set of a name in one way, whatever store holds it.
It lowercases the name, splits it on the characters that are not alphanumeric,
gives each word two leading and one trailing sentinel character, and takes every
three-character window. The name `cat` gives four trigrams: `__c`, `_ca`, `cat`,
`at_`.

The sentinel means that a short name still has trigrams, so a name of one or two
characters can be found in the same way as any other.

The similarity of two names is the size of the intersection of their trigram
sets divided by the size of the union.

### Candidates

Resolution scores one entry for each pair of a name and a fact. A name in two
facts of one call gives two entries, and the two can resolve differently,
because each entry is scored beside the other names of its own fact. Candidates
are found one time for each unique name of the call and shared across its
entries.

An exact match on the lowercased normalized name is found first. It needs no
index beyond the one that makes that form unique.

For the rest, the store returns a bounded set of entities whose names share
trigrams with the name, best first, by whatever measure that store has. The
store applies no threshold that the core depends on, and it returns no score.
The core computes the similarity of every candidate itself.

Each provider indexes trigrams in the way its database does best. A PostgreSQL
provider uses `pg_trgm` with a GIN or GiST index, and it can apply a loose
similarity floor in SQL. The SQLite provider holds an FTS5 table with the
trigram tokenizer over the padded form of each name, and it orders the match
with `bm25`. The two return somewhat different candidate sets, and each returns
a reasonable one.

Each of those is a hard requirement of its provider. A PostgreSQL provider
requires the `pg_trgm` extension, and the SQLite provider requires FTS5 with the
trigram tokenizer. Mnemonic supplies no path that resolves entities without
them.

The core computes the score for a second reason as well. FTS5 reports that a row
matched, and it does not report how many of the query trigrams that row matched.
The count of matched trigrams is available only through an FTS5 auxiliary
function, and the Go drivers do not expose the API that such a function needs.
So the similarity of a candidate cannot come from SQLite in SQL, and the core
computes it for every store.

### The score

Two gates run before the score.

A candidate whose trigram similarity to the name is below a floor is dropped.
Then the two names are compared word by word, and a candidate is dropped unless
each word pairs with one of the other's. Two words pair when they are equal,
when one is a prefix of the other, or when their name similarity reaches a
floor. The prefix rule admits an abbreviation, so "corp" pairs with
"corporation" although their similarity is 0.53.

The word gate exists because similarity over a whole name lets one long shared
word drown out a short word that differs. "John Smith" and "Jane Smith" share
"Smith", and "john" against "jane" is 0.50, which the word floor rejects. The
trigram gate exists because the two string measures disagree most on short
names: "Tigran" against "Iran" is 0.80 by name similarity and 0.20 by trigram.

A name whose trigram set equals a candidate's scores at the top, and the rest
does not run. Identical trigram sets mean the same words with different case,
punctuation or decoration, such as "GPT-4" and "GPT 4".

Every other candidate takes three terms:

- **name similarity** between the name and the candidate's name, from a measure
  that rewards a shared run of characters. It carries most of the weight, and
  the trigram gate above is what stops it from misfiring on a short name;
- **co-occurrence**, which is how far the other names of this fact overlap the
  names already seen beside the candidate. Each name counts by how selective it
  is, so a name that appears beside everything is weak evidence and a rare one
  is strong;
- **recency**, which is how close the time of the fact is to the last time the
  candidate was seen. It applies inside a short window and contributes nothing
  outside it.

The **degree** of an entity is the count of distinct entities that it shares a
fact with. The weight of one name is one divided by the square root of its degree.
A name seen beside one other entity keeps its whole vote, a name seen beside a
hundred is worth 0.1, and a name seen beside fifteen hundred is worth 0.026.

The co-occurrence term is the sum of the weights of the names beside this
mention that have also appeared beside the candidate, divided by the count of
names beside this mention.

Only the sum on top is weighted. The count below it is the plain number of names
beside the mention. A division by the weights as well would remove the damping
again whenever a hub name is the only name beside the mention, and that is the
case that most needs it. When nothing is known, every degree is one and the term
is the plain fraction of names that overlap.

Without the weight, a name that appears beside almost everything votes as
strongly as a rare one, and that vote alone can put the facts of a new person
onto an unrelated entity.

### The measures and the constants

Name similarity is the Ratcliff/Obershelp ratio: twice the number of characters
in the matched blocks, divided by the total length of the two names. Names are
short, so the algorithm runs over the whole of each one.

| Value | Setting |
| --- | --- |
| Probe floor | 0.15 trigram similarity |
| Candidate cap | 200 for each unique name |
| Trigram gate | 0.3 trigram similarity |
| Word pair floor | 0.6 name similarity |
| Name similarity weight | 0.5 |
| Co-occurrence weight | 0.3 |
| Recency weight | 0.2 |
| Recency window | 7 days |
| Merge threshold | 0.6 |
| Threshold for names created together | 0.5 trigram similarity |

The probe floor and the cap are loose. The database finds a wide set of
candidates. The gates and the merge threshold decide which one the name
resolves onto.

### The decision

The candidate with the best score wins. At or above the merge threshold, the
name resolves onto it and takes its stored name. Below the threshold, the name
becomes a new entity whose name is the normalized form.

The comparison rounds the score first, and it is inclusive. The three weights
are decimal fractions that binary floating point cannot hold exactly, so a score
of exactly 0.6 falls on either side of a strict comparison by the order in which
the terms were added.

The threshold runs in the core for every store. It is the only part of
resolution that changes which rows exist, so two providers that rank candidates
differently still make the same decision from the same candidate.

### Names created together

The names of one call that find no candidate are compared with each other before
any of them is written. Two names become one entity when their trigram
similarity reaches the threshold and the word gate above passes for them.

Without this step, two spellings of one name that arrive together both miss the
lookup, because neither exists yet, and both create a row.

The threshold here is lower than the merge threshold, and the comparison uses no
co-occurrence and no recency, because a name that does not exist yet has
neither. The word gate runs here as it runs for a candidate, so one long shared
word does not make two names one entity: "John Smithson" and "Jane Smithson" are
0.56 by trigram similarity, and they are two people. The shortcut for identical trigram sets in the score above exists for
the same reason. Two decorated forms of one name become one entity whether they
arrive together or a month apart, rather than one or two depending on which
call carried them.

### Co-occurrence

Mnemonic holds the count of the facts that link to each pair of entities, and
the score above reads it.

The counts follow the links. A fact that links to two entities raises the count
of the pair when it is written and lowers it when it is removed, and a pair that
no fact holds is removed. The count of the facts that link to one entity follows
its links in the same way. So a removal, a clear and a reprocess leave the graph
as the facts that remain make it, and a pair of a fact that is gone adds nothing
to a score.

The times that an entity was first and last seen widen as facts link to it, and
they do not narrow when some of those facts are removed. New bounds would come
from every other fact of the entity, read again for each fact removed, and an
entity that many facts name would make each removal that slow. An entity that no
fact links to is removed, which covers the case that matters most.

A fact written into several scopes is one fact row in each, and each row counts.
The score reads whether a pair is there and how many pairs an entity holds, and
neither changes with the number of rows that hold one pair. The number of scopes
an application declares therefore moves no weight.

### What resolution does not do

**It calls no model.** Normalization, a bounded probe, a similarity score,
co-occurrence and recency all run on the write path with no LLM call.

**It never merges two entities that exist.** Two rows for one thing stay two
rows. The graph is one part of one arm of a recall, so the cost is some quality
in that arm, and a pass that merged entities would have to move every fact of
the entity that lost.

## No edge between facts

Mnemonic stores no edge between two facts. Three connections hold between them,
and a recall computes each one when it needs it.

**A shared subject.** Two facts that name one entity are connected through it.
The entity links are stored rows and the connection is a join, so a recall
reaches it without an edge between the facts themselves.

**Similarity.** Two facts near each other in embedding space are similar. An
edge that recorded this would be a vector search, computed once and then held.
The search over meaning already finds the records near a query, and a record
near one of those is usually near the query as well. A stored similarity edge
would therefore add the second hop alone, and it would cost a row for each pair,
a pass over every new fact, and a set of edges that never learns about a fact
written later.

**Nearness in time.** Two facts with dates a few days apart are near each other
in time. This is a range query over an indexed column: exact, cheap, and always
current. A stored edge would hold the answer to that query and go out of date.
The window of a recall computes it instead, and `recall.md` gives the window.

## Entity links

A fact links to the entities that its claim names, and each link is a stored
row. A fact is the only record that carries an entity link.

An observation takes its entities from the facts under it. A conclusion takes
its entities from the facts and the observations that the focus work read. A
recall computes both when it needs them.

A stored link on an observation would hold a copy of what its facts already say,
and the copy would need a rule to stay correct when a fact joins an observation,
leaves it, or is removed. It would also be a large table: the entity links of
the derived records outnumber the ones the facts carry, and only the fact links
answer a query that the join cannot.

## The graph and the recall filter

A recall names tags. The graph starts at the records that the search over
meaning found among them, and at no other record. Those records are the seeds.
Their entity links reach entities, which are global, and those entities reach
the records that match the tags of the recall. `recall.md` gives the arm that
reads them.

The graph multiplies whatever it starts from: each seed reaches every record
that shares an entity with it. A match on words can be incidental, and one word
that two facts share is a thin reason to reach everything that either of them
names. A match on meaning is about the subject of the query, so what it reaches
is about that subject as well.

An entity link joins an entity and a fact, so a seed reaches an observation
through the facts under it, and it reaches a conclusion through the facts and
the observations that the focus work read.

The store interface takes the seeds and the words of one query together, and it
returns one order. It describes no path from a seed to a record, because it is
logical, and `overview.md` gives the principle. A provider reaches the records
that share an entity with a seed in whatever way its database reaches them.

The graph stays inside the records that the recall may return. A seed is a
record that the search over meaning returned, so the tags hold for every seed,
and a record that the tags exclude is returned by neither arm. A result
therefore comes only from the matched records, and no other content shapes it.

An entity is therefore a shared identity, and nothing more.

## Open questions

None.
