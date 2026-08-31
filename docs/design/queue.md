# The queue

This document gives the work that mnemonic has still to do: the job, the job
type, the claim, and the rules that release a claim when the process holding it
stops.

## Job

A **job** is one unit of work. A job holds:

- an identity, which mnemonic assigns;
- the partition that the work belongs to;
- a job type, which says what to do;
- a subject, which says what to do it on;
- a payload;
- the count of attempts, and the time of the last failure;
- the time before which no claimant may take it;
- the claimant that holds it, when one does.

The **subject** is the record that the work is about. It is a field of the job
rather than part of the payload, so a removal reaches the work: a document that
goes takes the chunks under it, and those take the jobs that name them.

The **payload** holds what the work needs, such as the passes that one
extraction call covers. The core writes it and reads it, and the store keeps it
and reads none of it.

The queue holds no rule against queueing one piece of work twice. Mnemonic does
not do it, and a store that stopped it would have to read the payload to tell
two jobs apart. Work that reached the queue twice would run twice and write one
result, because *Completion* below removes the row that the work is for.

A job lives in the queue for as long as it has work left. A job that completes
is removed, and a job that is abandoned moves to the failed table below or is
removed. The queue therefore holds live work alone, and the index that a claim
reads stays small.

## Job type

A **job type** is a virtual queue. A claim names the types it takes, and a claim
that names none takes every type. Work of one type is claimed, run and completed
without regard to work of another, so an application runs one pool over the
types it can run, or a pool for each, and gives each pool the size that its work
needs.

Five job types exist.

**Extract** has the first chunk of a batch for its subject, and its payload
names the chunks of that batch and the scopes it covers. A planner writes it
from the chunks that wait for extraction, and it holds those rows against the
job, so the work of a batch and the set agree. `ingest.md` gives the batch.

**Merge facts** has a chunk for its subject, and its payload names the
conflicts that one call decides and the scope of them. A planner writes it from
the conflicts that are ready to decide, in the way that it writes a batch.

**Embed** has any record for its subject, and it needs no payload. It writes an
embedding in each format the process produces that the record does not hold
already, so a record that holds every one of them costs no model call.
`ingest.md` gives the move from one format to another, which is what leaves a
record holding one format and wanting another.

**Consolidate** has a scope for its subject, and its payload names one group of
that scope: a scope tag value and a class. It runs a pass over that group. A
pass writes again the observations of that group that lost a fact before it
reads anything else, so no job of its own names one of them.

The queue holds one pass for a group, and one claimant holds that one, which is
what keeps one pass of a group running at a time: the facts that are pending
are a set that a pass reads rather than work that it claims, so two passes over
one group would read the same facts and write the same observations twice. The
unique key of the job holds the group, so the queue tells the passes of one
scope apart. No observation holds the facts of two groups, so the groups of a
scope consolidate beside each other.

Every pass comes from one of these, the call that an application makes
included. That call queues the passes it needs, waits for them, and reads what
they recorded, so there is one rule for what may run at a time and not a second
one beside it.

`ingest.md` gives the work that ingest queues.

## Where a job comes from

The core writes every job. The store keeps jobs, claims them and removes them,
and it writes none of its own.

Work of a chunk alone follows from a write. A chunk arrives at the store with
the jobs that it needs, and the store writes each of them with that chunk as
its subject. The work and the content it is for therefore commit together, and
no chunk waits for work that no job covers.

Extraction is planned instead of written. What one call reads is a run of
chunks, and which chunks those are depends on everything that is waiting at the
moment the call is made, so the store holds the chunks that wait and a planner
turns them into jobs. `ingest.md` gives the set and the packing. The same holds
for a merge, which is planned from the conflicts that are ready to decide.

The core decides the embedding work: it asks for an embedding job when the
indexing of the document asks for an embedding. The store packs the batches, the
merges and the passes of consolidation. Packing reads a set and writes a job for
each part of it, and a store does that in its own statements, where the core
would read every row out and write each one back. One run packs the whole set:
the work is one statement whatever the set comes to, so nothing is left for a
later run. Every store therefore holds the rules of packing, and the store
interface states them, so two stores pack one set into the same jobs.

## Periodic work

Two kinds of work run on a clock rather than from a write: the planning of
extraction, which packs the chunks that wait into batches and turns the
conflicts that are ready into merges, and the planning of consolidation, which
finds the groups that hold work and queues one pass for each. Both read every
partition and belong to none, so a **schedule** sits beside the queue with the
abandoned jobs and the partitions themselves.

A schedule is one row for each kind, and it holds when that work runs next. It
is not a job: a job names the partition its work is for and the record it is
about, and it can be abandoned to the failed table. Periodic work has neither,
and the row is the schedule, so abandoning it would end the work for good.

The row is the token and the claim on it is the lock. A process takes the
schedule whose time has come and that nobody holds, so one tick makes one run
however many processes ask. A process that dies leaves the row claimed at a
tick in the past; the liveness rules below free it with the jobs of that
claimant, and it runs at once.

The times are fixed points of the clock, and not a wait after the last run. A
tick that arrives while a run is in flight is dropped, and a run that spans
several ticks makes none of them up: the next run is the first tick after it
finished. A run plans everything that waits, so no run asks for another at once
and the tick is what says how often a sweep runs.

A run that fails waits for the later of the next tick and the backoff of its
attempts, so periodic work keeps to the clock while it is healthy and stops
filling the log when it is not.

Neither sweep calls a model, so every process runs them and the work they plan
is claimed by the processes that hold the models it needs. An application can
turn the schedules off and call the two operations itself, which is what a run
that wants the facts of an ingest the moment it returns does.

## The claim

A **claimant** is the owner of a set of claims. An application opens one and
holds it for as long as its pools run.

A claim takes up to a number of pieces of work: first the schedules whose time
has come and that nobody holds, then the jobs. It takes all of them in one
transaction, so a claim that fails takes nothing and leaves no schedule held.
The claim commits, and the work stays claimed after it. The claimant then runs
the jobs on as many goroutines as the application chooses, and each job
completes on its own.

The claim is not a lock that the work holds. It is a mark on a row that says
which claimant is at work, and *Liveness* below gives what removes it.

## Completion

The job row is the token of the work. Completion removes the row and writes the
result of the work in one transaction, and it removes the row only while the
claimant still holds the claim.

Two claimants that run one job therefore write one result. The first to commit
removes the row. The second finds no row to remove, so its transaction rolls
back and its result is never written.

This is what lets the rules below be approximate. A claim that is released while
its holder still works costs a second run of that work. It cannot cost a second
result, and no rule in this document has to be exact for the memory to stay
correct.

A crash loses the work that was in flight and nothing else. The job stays in the
queue, unclaimed, and the next claimant runs it again.

## Why the claim is not a lease

A lease holds a claim until a time, and the holder extends it while it works.
This design takes no lease.

A lease has to choose a timeout. A timeout that is short takes work away from a
process that is slow, and two processes then run one job. A timeout that is long
leaves the work of a process that died in the queue until it expires.

Neither is the rule that this design needs. The claim of a process that stopped
must be released at once. The claim of a process that is paused must be held,
however long the pause lasts. Only the operating system and the database know
which of the two happened, so the claim follows something that they own.

## Liveness

Each store answers "is this claimant alive" in the way that its database allows.
The rules below cover the schedules of a claimant with its jobs: a process that
stops in the middle of a run leaves the schedule claimed, and freeing it is
what lets the next process run that work.

The interface says that a store releases the claims of a claimant that closes,
and the claims of a claimant whose process died. It says nothing about how.

### PostgreSQL

A claimants table holds one row for each claimant. A claimant takes a session
advisory lock on its own identity, on a connection of its own, and holds it for
as long as it lives.

A crash closes that connection, and PostgreSQL releases the lock at once. A
pause leaves the connection open, so the lock and the claims of a paused
claimant stand.

A claim that comes back short sweeps for the claimants that are gone:

```sql
SELECT id FROM claimants WHERE pg_try_advisory_lock(id);
```

A lock that can be taken belongs to nobody, so every identity that the query
returns is a claimant that stopped. The sweep frees its jobs, removes its row,
and releases the lock. The sweep reads the claimants table, which holds one row
for each node, so its cost follows the number of nodes and not the number of
jobs.

A claimant takes its lock before it writes its row. A row that appeared first
would look like the row of a dead claimant until the lock followed it, and a
sweep in that moment would remove the row of a claimant that is alive.

Many claimants work at one time, and each takes jobs that the others do not. The
work that a partition can dispatch therefore grows with the number of nodes.

Two notes for an operator. The connection that holds the lock is a session, so a
pooler in front of it runs in session mode. A drop of that connection releases
the claims of that claimant, which costs a second run of the work in flight and
nothing more.

### SQLite

SQLite is embedded, and it has no session that another connection can ask about.
Two processes on one file is a boundary condition rather than a deployment, so
the rule there is that the newest process owns the queue.

A claimant writes its identity when it opens, and it never writes it again.
Identities rise, so the newest claimant holds the highest one. Each claim reads
the identity that the database holds:

- the identity is the one this claimant wrote, so this claimant owns the queue.
  It frees the jobs of every other claimant and takes the jobs it asked for;
- the identity is higher, so a newer claimant has taken the queue. This claimant
  stops, and it reports that it was superseded.

A crash leaves the claims of the process that died. The next process to open
takes the queue and frees them, so nothing waits for a timeout. A pause leaves
the paused process as the owner, and its claims stand for as long as the pause
lasts.

A claimant that is superseded is finished. It writes its identity one time, so
it cannot take the queue back, and two processes cannot take the queue from
each other in turn. The application learns that its pools have stopped, and it
decides whether to stop or to open again.

A process that is superseded can still hold work in flight. Its completion
finds that the claim is gone, so it writes nothing, and the claimant that took
the queue runs that work again.

## Failure

A job fails for two kinds of reason, and each takes a different answer.

**Retry** returns the job to the queue. It counts an attempt, records the time
of the failure, and sets the time before which no claimant takes the job again.
This answers a fault in the system that ran the work: a timeout, a rate limit,
or a connection that closed.

**Abandon** takes the job out of the queue for good. This answers work that
cannot succeed however many times it runs, such as content that a model
refuses. A job that only an application can bring back is written to the
failed table, with the reason. A job that the store brings back is removed, and
the rule below says which job is which.

The failed table holds the job as it was, the count of attempts, the reason,
and the time. Nothing in mnemonic reads it. An application reads it to see what
could not run, and it puts a job back in the queue or removes it for good. It
reads the table of every partition in one list, because the queue belongs to no
partition, and it narrows that list to one kind of work or to one partition.

A failed job leaves the queue. An application that repairs whatever broke
therefore queues the same work again through the ordinary path.

The failed table holds only work that nothing else brings back, because a job
put back beside the work that the store brings back reads the same content a
second time.

A consolidation pass is never written to it. The pass holds no records: the
facts and the observations it reads stay in the store whatever becomes of its
job, so the sweep queues a pass over the group again.

Extraction and the merge that follows it are planned from a set, and their jobs
hold the records they read. When a model refuses the work, the records leave
the set, because a refusal stands however many times the work runs. The failed
job is then the only thing that names them, so it is written to the failed
table, and putting it back in the queue is what runs them again. When the work
is abandoned for any other reason, the records return to the set when the job
is removed, and a planner writes that work again. Such a job is removed and not
written to the failed table.

Every other kind of work goes to the failed table when it is abandoned.

### The service that is busy

A service that will take no more work now reports a rate limit, and names how
long to wait. This is a fault that passes, so a job that meets one returns to
the queue in the ordinary way.

Most rate limits do not reach the queue. An application can wrap a model in a
layer that records the time the service named and waits for it. Every call
through that layer waits for the same time, so a pass that makes twelve calls
at once meets the limit one time rather than twelve. The layer asks again when
the wait ends, and a limit that outlasts it becomes a job that fails and takes
the backoff below.

A service that asks for longer than the layer waits is not waited for. The call
returns the limit, and the work goes back in the queue, so a process runs other
work rather than holding a worker for the whole of a long limit.

## Order

A claim takes the jobs with the lowest identities, among the jobs of the types
it names whose time to run has come. Jobs therefore run in the order that they
arrived.

The order reads no partition. One partition with a large amount of work occupies
a pool until that work is done. Fairness between partitions belongs in the query
that claims, and this design leaves it there.

## The backoff of a retry

A job holds the count of its attempts, the time of its last failure, and the
time before which no claimant takes it. A retry sets the third.

The wait doubles with the attempts, from 30 seconds, and it stops at 10 minutes.
A fault that passes therefore costs little, and a fault that stays costs six
calls an hour rather than as many as the pool can make.

Work that a provider is not ready for takes a wait of its own. It waits a fixed
time, because nothing about it improves by waiting longer.

## Where the queue sits

The queue belongs to no partition. A job names the partition its work is for,
and the queue holds the jobs of every partition in one place: a claim takes the
oldest jobs of the types it names, whatever partition they belong to, and
`Order` below gives the reason.

The store therefore has two kinds of transaction. One reads and writes the
records of one partition, and the other reads and writes what sits beside the
partitions: the queue, the jobs that were abandoned, and the partitions
themselves. A record belongs to one or the other and never to both.

Queueing work is the exception that proves it. A job arrives with the content
that needs it, inside the transaction of that content's partition, because the
work and the records it is for commit together.

A system transaction reaches one partition when it has to. It opens a writer
over that partition, and what the writer writes commits with everything else
that transaction wrote, or neither does. This is how the queue and the memory of
a partition are written as one: the completion below removes a job and writes
the result of the work in one commit.

## Who drives the queue

The application supplies the goroutines, and `overview.md` keeps the loop with
the application. An engine runs a dispatcher: it takes work from the queue, runs
a number of pieces at a time, and returns when its context ends. The application
replaces that dispatcher with one of its own, sets how many pieces run at once,
or turns the work off for a process that reads and writes and runs none of it.

A dispatcher asks for the kinds of work its engine can run, and it leaves every
other kind in the queue. A process with no model for extraction therefore leaves
extraction to a process that has one, and it still embeds and counts.

## Open questions

**Whether focus work becomes a job.** The application calls it today, and it
reads the material that is pending for it. Consolidation is a job for each
group of a scope, which the periodic work above queues, and the application can still call
the operation itself.
