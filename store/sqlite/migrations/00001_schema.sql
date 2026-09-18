-- +goose Up

-- The schema of a mnemonic store.
--
-- Every time is text: the moment in UTC, written as
-- "2006-01-02 15:04:05.999999999+00:00". A time round-trips through the driver
-- with no conversion, it reads as a time in a shell, and it sorts as text,
-- which is what an ORDER BY over a time and the cursor of a page compare. The
-- order holds because every time is UTC and because no such string is the
-- start of another.
--
-- A time that is not known is null where the column allows it, and the zero
-- time, "0001-01-01 00:00:00+00:00", where it does not. Both read back as the
-- zero time.
--
-- A column that holds a duration is nanoseconds, and its name ends in _ns.

CREATE TABLE partitions (
    id  INTEGER PRIMARY KEY AUTOINCREMENT,
    key TEXT NOT NULL UNIQUE
);

-- A scope is one pass over the content: what it selects, what it is told to take
-- from what it selects, and the vocabulary it puts on what it writes.
--
-- kind is 0 for a sliced scope and 1 for an unsliced one. A sliced scope selects
-- a document that holds a tag with key, and that document is processed one time
-- for each value of the key. An unsliced scope selects a document that holds a
-- tag that starts with match_prefix, read as the key of the tag, a colon and the
-- value, and that document is processed one time. An empty match_prefix selects
-- every document.
--
-- key and value are the tag that the scope applies to the records it produces.
-- value is empty for a sliced scope, which takes the value of each pass from
-- the document, so the unique index gives a partition one sliced scope for each
-- key and lets two unsliced scopes share a key with different values.
--
-- name and description are what an application shows in a list of scopes and
-- what that list searches; mnemonic reads neither. labels is the controlled
-- vocabulary as JSON, because mnemonic writes it and reads it whole and no query
-- selects inside it.
--
-- extraction_enabled and consolidation_enabled are 1 for a layer that reads this
-- scope and 0 for one that leaves it alone. A layer that is off gets no new
-- work, a planner plans none of the work the scope already holds for it, and
-- that work stays where it is until the layer is on again.
--
-- extraction_model and consolidation_model are the model ids that mnemonic gives
-- the model provider for the work of each layer. Both are empty for a scope that
-- names none. Two scopes share one extraction call when they share the model id
-- as well as the instructions and the vocabulary.
CREATE TABLE scopes (
    id                         INTEGER PRIMARY KEY AUTOINCREMENT,
    partition_id               INTEGER NOT NULL REFERENCES partitions (id) ON DELETE CASCADE,
    kind                       INTEGER NOT NULL DEFAULT 0,
    key                        TEXT NOT NULL,
    value                      TEXT NOT NULL DEFAULT '',
    match_prefix               TEXT NOT NULL DEFAULT '',
    extraction_instructions    TEXT NOT NULL DEFAULT '',
    consolidation_instructions TEXT NOT NULL DEFAULT '',
    extraction_model           TEXT NOT NULL DEFAULT '',
    consolidation_model        TEXT NOT NULL DEFAULT '',
    ingest_watermark           INTEGER NOT NULL DEFAULT 0,
    backfill_position          INTEGER NOT NULL DEFAULT 0,
    labels                     TEXT NOT NULL DEFAULT '',
    name                       TEXT NOT NULL DEFAULT '',
    description                TEXT NOT NULL DEFAULT '',
    extraction_enabled         INTEGER NOT NULL DEFAULT 1,
    consolidation_enabled      INTEGER NOT NULL DEFAULT 1,
    created_at                 TEXT NOT NULL DEFAULT '0001-01-01 00:00:00+00:00',
    updated_at                 TEXT NOT NULL DEFAULT '0001-01-01 00:00:00+00:00',
    UNIQUE (partition_id, key, value)
);

-- The search over a list of scopes. It holds the name and the description and
-- no other column, so a search reads what a person wrote and never a prompt.
CREATE VIRTUAL TABLE scopes_fts USING fts5(
    name,
    description,
    content = 'scopes',
    content_rowid = 'id',
    tokenize = 'unicode61'
);

-- +goose StatementBegin
CREATE TRIGGER scopes_fts_insert AFTER INSERT ON scopes BEGIN
    INSERT INTO scopes_fts (rowid, name, description)
    VALUES (new.id, new.name, new.description);
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER scopes_fts_delete AFTER DELETE ON scopes BEGIN
    INSERT INTO scopes_fts (scopes_fts, rowid, name, description)
    VALUES ('delete', old.id, old.name, old.description);
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER scopes_fts_update AFTER UPDATE ON scopes BEGIN
    INSERT INTO scopes_fts (scopes_fts, rowid, name, description)
    VALUES ('delete', old.id, old.name, old.description);
    INSERT INTO scopes_fts (rowid, name, description)
    VALUES (new.id, new.name, new.description);
END;
-- +goose StatementEnd

CREATE TABLE documents (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    partition_id INTEGER NOT NULL REFERENCES partitions (id) ON DELETE CASCADE,
    external_id  TEXT,
    format       INTEGER NOT NULL DEFAULT 0,
    indexing     INTEGER NOT NULL DEFAULT 0,
    media_type   TEXT NOT NULL DEFAULT '',
    said_at      TEXT NOT NULL,
    ingested_at  TEXT NOT NULL,
    conversation TEXT NOT NULL DEFAULT '',
    sequence     INTEGER NOT NULL DEFAULT 0,
    speaker_name TEXT,
    speaker_role TEXT
);

-- An external identity names one document of a partition. SQLite holds many
-- nulls in a unique index, so a document that carries none collides with
-- nothing.
CREATE UNIQUE INDEX documents_external_id ON documents (partition_id, external_id);
CREATE INDEX documents_conversation ON documents (partition_id, conversation, sequence);

CREATE TABLE document_tags (
    document_id INTEGER NOT NULL REFERENCES documents (id) ON DELETE CASCADE,
    key         TEXT NOT NULL,
    value       TEXT NOT NULL,
    PRIMARY KEY (document_id, key, value)
) WITHOUT ROWID;

CREATE INDEX document_tags_by_tag ON document_tags (key, value);

-- A chunk is a piece of a document, which is what mnemonic reads and indexes.
--
-- partition and conversation are the ones of its document, written as one
-- token each: the partition as p<id>, and the conversation as the hex of its
-- key, which the tokenizer cannot split. They are columns of the chunk because
-- the full-text index carries them, so a search narrows to one of them through
-- the index and not through a join, and a size reads them here.
--
-- tokens is what the chunk costs against a budget, so a read can ask what a
-- conversation costs without reading the conversation. The engine writes the
-- count with its own token counter.
CREATE TABLE chunks (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    document_id  INTEGER NOT NULL REFERENCES documents (id) ON DELETE CASCADE,
    idx          INTEGER NOT NULL,
    text         TEXT NOT NULL,
    indexed      INTEGER NOT NULL DEFAULT 1,
    partition    TEXT NOT NULL DEFAULT '',
    conversation TEXT NOT NULL DEFAULT '',
    tokens       INTEGER NOT NULL DEFAULT 0,
    UNIQUE (document_id, idx)
);

CREATE INDEX chunks_by_conversation ON chunks (partition, conversation);

-- An embedding is the vector of one record in one format, with what a search
-- by meaning narrows on beside it, so a search reads one table.
--
-- A search by meaning computes the distance of every vector it reads, so the
-- rows are clustered by what a search narrows on: the partition, the kind of
-- record, the format, the scope tag and the class. The search of one scope tag
-- reads one range of the key, which holds only the vectors that search can
-- use. A chunk holds no scope and no class, so its scope key is empty and its
-- scope value is its conversation.
--
-- The rest of what a search narrows on is read from the row. active is 0 for a
-- fact that another fact replaced, facts is how many facts an observation
-- holds, and tags is every tag of the record, which a search matches without a
-- join. tags is a JSON array of [key, value] pairs, written and matched with
-- json_array, so a match of one pair meets a whole pair and never a part of
-- two. The vector is the last column, so a row that the rest of the filter
-- leaves out is read without it.
--
-- A time window is less common, and a search reads it from the record itself.
CREATE TABLE embeddings (
    partition_id INTEGER NOT NULL REFERENCES partitions (id) ON DELETE CASCADE,
    subject_type TEXT NOT NULL,
    model        TEXT NOT NULL,
    dimensions   INTEGER NOT NULL,
    scope_key    TEXT NOT NULL,
    scope_value  TEXT NOT NULL,
    class        TEXT NOT NULL,
    subject_id   INTEGER NOT NULL,
    active       INTEGER NOT NULL,
    facts        INTEGER NOT NULL,
    tags         TEXT NOT NULL,
    embedding    BLOB NOT NULL,
    PRIMARY KEY (partition_id, subject_type, model, dimensions,
                 scope_key, scope_value, class, subject_id)
) WITHOUT ROWID;

-- A record holds one embedding for each format. Every write, removal and read
-- of the embeddings of one record goes through this key.
CREATE UNIQUE INDEX embeddings_by_subject
    ON embeddings (subject_type, subject_id, model, dimensions);

-- Removing a record removes its embeddings.
-- +goose StatementBegin
CREATE TRIGGER chunks_embeddings_delete AFTER DELETE ON chunks
BEGIN
    DELETE FROM embeddings WHERE subject_type = 'chunk' AND subject_id = old.id;
END;
-- +goose StatementEnd

CREATE TABLE claimants (
    id        INTEGER PRIMARY KEY AUTOINCREMENT,
    opened_at TEXT NOT NULL
);

-- The queue. unique_key is the key of a job that the queue holds at most one
-- of, written from the type, the partition and the subject; a job that names
-- none collides with nothing. The consolidation of one scope is the work that
-- needs it: a sweep that finds a scope with facts waiting writes no second
-- pass for a scope that has one.
CREATE TABLE jobs (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    partition_id   INTEGER NOT NULL REFERENCES partitions (id) ON DELETE CASCADE,
    type           TEXT NOT NULL,
    subject_type   TEXT NOT NULL,
    subject_id     INTEGER NOT NULL,
    payload        BLOB,
    attempts           INTEGER NOT NULL DEFAULT 0,
    last_failed_at     TEXT,
    last_failed_reason TEXT,
    run_after      TEXT NOT NULL,
    claimed_by     INTEGER REFERENCES claimants (id),
    created_at     TEXT NOT NULL,
    unique_key     TEXT
);

-- The claim reads this, and it holds the claimable jobs alone: a job that is
-- done is removed, and a job that is abandoned moves to failed_jobs. The index
-- carries the claim to the oldest work of a type.
CREATE INDEX jobs_claimable ON jobs (type, run_after, id) WHERE claimed_by IS NULL;
CREATE INDEX jobs_claimed ON jobs (claimed_by) WHERE claimed_by IS NOT NULL;
CREATE INDEX jobs_subject ON jobs (subject_type, subject_id);
CREATE UNIQUE INDEX jobs_unique_key ON jobs (unique_key) WHERE unique_key IS NOT NULL;

-- A job goes with the record it is about. SQLite holds no foreign key across
-- several tables, so a trigger takes the place of one.
-- +goose StatementBegin
CREATE TRIGGER chunks_jobs_delete AFTER DELETE ON chunks
BEGIN
    DELETE FROM jobs WHERE subject_type = 'chunk' AND subject_id = old.id;
END;
-- +goose StatementEnd

-- The failed table outlives what a job named, so it holds no foreign key.
--
-- A row holds every column of the job it was, and the reason and the time the
-- job was abandoned. A job put back in the queue is the job that left it: the
-- same identity, and the same unique key, so the queue still holds at most one
-- of the work that key names.
CREATE TABLE failed_jobs (
    id                 INTEGER PRIMARY KEY,
    partition_id       INTEGER NOT NULL,
    type               TEXT NOT NULL,
    subject_type       TEXT NOT NULL,
    subject_id         INTEGER NOT NULL,
    payload            BLOB,
    attempts           INTEGER NOT NULL,
    last_failed_at     TEXT,
    last_failed_reason TEXT,
    run_after          TEXT NOT NULL,
    claimed_by         INTEGER,
    created_at         TEXT NOT NULL,
    unique_key         TEXT,
    reason             TEXT NOT NULL,
    failed_at          TEXT NOT NULL
);

CREATE INDEX failed_jobs_by_type ON failed_jobs (type, failed_at DESC);

-- The periodic work of mnemonic, one row for each kind.
--
-- A schedule belongs to no partition: the work it runs reads every partition
-- the store holds, so it sits beside the queue with the jobs that were
-- abandoned and the partitions themselves.
--
-- The row is the schedule and the claim on it is the lock. A tick that arrives
-- while a run is in flight finds the row claimed and passes, and the run that
-- finishes asks for the next tick after the moment it finished, so the ticks
-- that went by while it ran are dropped rather than made up.
CREATE TABLE schedules (
    name        TEXT PRIMARY KEY,
    run_after   TEXT NOT NULL,
    claimed_by  INTEGER REFERENCES claimants (id),
    claimed_at  TEXT,
    attempts    INTEGER NOT NULL DEFAULT 0,
    last_run_at TEXT,
    last_error  TEXT NOT NULL DEFAULT ''
);

-- The claim reads the schedules that are due and that nobody holds.
CREATE INDEX schedules_due ON schedules (run_after) WHERE claimed_by IS NULL;

-- An entity is a thing that a fact is about. It is global to its partition, so
-- two scopes that name one thing link to one row and a search over the graph
-- crosses between them.
--
-- mentions is the count of facts that link to the entity, and the triggers on
-- fact_entities keep it. first_seen and last_seen widen as facts link to it.
-- The entity goes with its last link.
CREATE TABLE entities (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    partition_id    INTEGER NOT NULL REFERENCES partitions (id) ON DELETE CASCADE,
    name            TEXT NOT NULL,
    normalized_name TEXT NOT NULL,
    mentions        INTEGER NOT NULL DEFAULT 0,
    first_seen      TEXT NOT NULL,
    last_seen       TEXT NOT NULL,
    UNIQUE (partition_id, normalized_name)
);

-- Entity resolution finds candidates by trigram. The table holds the padded
-- form of each name, which is each word with two leading and one trailing
-- sentinel, so the three-character windows of a row are the trigram set of its
-- name and a name of one character still has trigrams.
--
-- The partition goes in a column of its own, so a probe stays inside one
-- partition through the index rather than through a join. The table keeps its
-- own copy of both columns, because a contentless table returns no column
-- value and the partition could then not be read back to filter on.
CREATE VIRTUAL TABLE entities_fts USING fts5(
    padded,
    partition UNINDEXED,
    tokenize = 'trigram'
);

-- The rowid of the index is the identity of the entity, so a match returns the
-- entity with no join.
-- +goose StatementBegin
CREATE TRIGGER entities_fts_insert AFTER INSERT ON entities BEGIN
    INSERT INTO entities_fts (rowid, padded, partition)
    VALUES (new.id, pad_name(new.normalized_name), new.partition_id);
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER entities_fts_delete AFTER DELETE ON entities BEGIN
    DELETE FROM entities_fts WHERE rowid = old.id;
END;
-- +goose StatementEnd

-- The count of facts that link to both of two entities. The pair is ordered,
-- so one pair holds one row, and the row goes when the count reaches zero. The
-- triggers on fact_entities keep it.
CREATE TABLE entity_cooccurrences (
    lower  INTEGER NOT NULL REFERENCES entities (id) ON DELETE CASCADE,
    higher INTEGER NOT NULL REFERENCES entities (id) ON DELETE CASCADE,
    count  INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (lower, higher)
) WITHOUT ROWID;

-- The degree of an entity counts the pairs it holds either side of. The key
-- finds the pairs where it is the lower, and this finds the ones where it is
-- the higher, so neither side reads the whole table.
CREATE INDEX entity_cooccurrences_higher ON entity_cooccurrences (higher);

-- A fact is one claim in a distilled form.
--
-- scope_id goes null when the scope is removed, because the facts of a removed
-- scope remain and their scope tag keeps them reachable. chunk_id is null for
-- a fact the application wrote, which has no source chunk.
--
-- consolidated_at is null while consolidation has still to read the fact.
-- refused_reason holds why a model refused it, and a fact that holds one is in
-- no observation.
--
-- state says whether the fact still stands on its own. An extraction call
-- reads a chunk beside the chunks before it, so a later turn can add detail to
-- a claim that an earlier turn already produced. Both calls write a fact. The
-- merge job reads the facts of the window, keeps the fuller one, and marks the
-- other one merged. A merged row remains, with its tags and its entities, and
-- no arm of a recall returns it.
--
-- merged_into and merged_reason record the fact that replaced a merged fact,
-- and why. The links form a chain, and the chain is what says where a claim
-- ended up: a fact that names no other is the one a recall returns, and
-- following the names back reaches every version that was written. Nothing in
-- mnemonic reads the two columns; they are there for a person asking why a
-- claim reads as it does, or where a detail went, in the way that
-- refused_reason is. merged_into clears itself when the fact it names is
-- removed, so a chain never names a row that is gone.
--
-- tokens is what the fact costs against a budget, so a recall can tell how
-- deep to search before it reads any text.
--
-- scope_tag_key and scope_tag_value are the scope tag of the fact: its one tag
-- whose key is the key of its scope, written with the fact. A recall that names
-- scope tags reads them, and they stay when the scope is removed, as the tag
-- does.
CREATE TABLE facts (
    id                INTEGER PRIMARY KEY AUTOINCREMENT,
    partition_id      INTEGER NOT NULL REFERENCES partitions (id) ON DELETE CASCADE,
    scope_id          INTEGER REFERENCES scopes (id) ON DELETE SET NULL,
    chunk_id          INTEGER REFERENCES chunks (id) ON DELETE CASCADE,
    text              TEXT NOT NULL,
    class             TEXT NOT NULL,
    origin            TEXT NOT NULL,
    observed_at       TEXT NOT NULL,
    period_start      TEXT,
    period_end        TEXT,
    consolidated_at   TEXT,
    refused_reason    TEXT,
    tokens            INTEGER NOT NULL DEFAULT 0,
    state             TEXT NOT NULL DEFAULT 'active',
    merged_into       INTEGER REFERENCES facts (id) ON DELETE SET NULL,
    merged_reason     TEXT,
    scope_tag_key     TEXT NOT NULL DEFAULT '',
    scope_tag_value   TEXT NOT NULL DEFAULT ''
);

-- Consolidation reads the facts of one consolidation group that it has not
-- read, oldest first.
CREATE INDEX facts_pending ON facts (scope_id, class, scope_tag_key, scope_tag_value, id)
    WHERE consolidated_at IS NULL AND refused_reason IS NULL;

CREATE INDEX facts_by_chunk ON facts (chunk_id);

-- The temporal arm reads the period of a fact.
CREATE INDEX facts_by_period ON facts (partition_id, period_start, period_end);

-- Every arm of a recall narrows to the active facts, so the state sits beside
-- the columns those searches read.
CREATE INDEX facts_by_state ON facts (partition_id, state);

-- The facts that a fact replaced are read from it, so the walk down a chain
-- finds them without a scan.
CREATE INDEX facts_merged_into ON facts (merged_into) WHERE merged_into IS NOT NULL;

-- +goose StatementBegin
CREATE TRIGGER facts_embeddings_delete AFTER DELETE ON facts
BEGIN
    DELETE FROM embeddings WHERE subject_type = 'fact' AND subject_id = old.id;
END;
-- +goose StatementEnd

-- A merge changes the state of a fact, and the embeddings of the fact carry
-- whether it stands.
-- +goose StatementBegin
CREATE TRIGGER facts_embeddings_active AFTER UPDATE OF state ON facts
WHEN old.state <> new.state
BEGIN
    UPDATE embeddings SET active = (new.state = 'active')
    WHERE subject_type = 'fact' AND subject_id = new.id;
END;
-- +goose StatementEnd

-- The tags of a fact are those of its source chunk, less every tag that holds
-- the key of the fact's scope with a different value.
CREATE TABLE fact_tags (
    fact_id INTEGER NOT NULL REFERENCES facts (id) ON DELETE CASCADE,
    key     TEXT NOT NULL,
    value   TEXT NOT NULL,
    PRIMARY KEY (fact_id, key, value)
) WITHOUT ROWID;

CREATE INDEX fact_tags_by_tag ON fact_tags (key, value);

CREATE TABLE fact_entities (
    fact_id   INTEGER NOT NULL REFERENCES facts (id) ON DELETE CASCADE,
    entity_id INTEGER NOT NULL REFERENCES entities (id) ON DELETE CASCADE,
    PRIMARY KEY (fact_id, entity_id)
) WITHOUT ROWID;

-- The graph arm reads from an entity to the facts that name it.
CREATE INDEX fact_entities_by_entity ON fact_entities (entity_id, fact_id);

-- The counts of the graph follow the links. A link that is written counts the
-- entity and each pair it forms with the entities the fact links to already,
-- so each pair of one fact counts one time whatever order its links are
-- written in. A fact written into several scopes is several facts, and it
-- counts one time for each. Resolution reads whether a pair is there and how
-- many pairs an entity holds, and neither changes with that.
--
-- The fact is written before its links, so the time it holds is there to read.
-- +goose StatementBegin
CREATE TRIGGER fact_entities_count AFTER INSERT ON fact_entities BEGIN
    UPDATE entities
    SET mentions = mentions + 1,
        first_seen = min(first_seen, (SELECT observed_at FROM facts WHERE id = new.fact_id)),
        last_seen = max(last_seen, (SELECT observed_at FROM facts WHERE id = new.fact_id))
    WHERE id = new.entity_id;
    INSERT INTO entity_cooccurrences (lower, higher, count)
    SELECT min(fe.entity_id, new.entity_id), max(fe.entity_id, new.entity_id), 1
    FROM fact_entities fe
    WHERE fe.fact_id = new.fact_id AND fe.entity_id <> new.entity_id
    ON CONFLICT (lower, higher) DO UPDATE SET count = count + 1;
END;
-- +goose StatementEnd

-- A link that is removed lowers what its writing raised, and the removal of a
-- fact removes its links one at a time, so each pair of the fact is lowered one
-- time. An entity whose last link goes is removed, and its pairs and its row of
-- the name index go with it. A search and a probe then find no entity that no
-- fact names.
--
-- The times an entity was seen do not narrow. The fact is gone by the time its
-- links are removed, and reading every other fact of the entity for each link
-- would make the removal of a fact cost as much as the entity has facts.
-- +goose StatementBegin
CREATE TRIGGER fact_entities_uncount AFTER DELETE ON fact_entities BEGIN
    UPDATE entities SET mentions = mentions - 1 WHERE id = old.entity_id;
    UPDATE entity_cooccurrences SET count = count - 1
    WHERE (lower, higher) IN (
        SELECT min(fe.entity_id, old.entity_id), max(fe.entity_id, old.entity_id)
        FROM fact_entities fe
        WHERE fe.fact_id = old.fact_id
    );
    DELETE FROM entity_cooccurrences
    WHERE count <= 0 AND (lower = old.entity_id OR higher = old.entity_id);
    DELETE FROM entities
    WHERE id = old.entity_id
      AND NOT EXISTS (SELECT 1 FROM fact_entities WHERE entity_id = old.entity_id);
END;
-- +goose StatementEnd

-- An observation is a claim that consolidation builds from facts.
--
-- scope_id goes null when the scope is removed, because the observations of a
-- removed scope remain and their scope tag keeps them reachable. The scope tag
-- is a pair of columns on the row: an observation carries that tag and no
-- other, so a table of tags would hold one row for each observation.
--
-- removals counts the removals that took a fact from under an observation
-- since it was last rebuilt. An observation whose count is above zero is dirty,
-- and needs its text written again. A rebuild clears the count only while it
-- holds the value the rebuild read, so a removal that commits during the
-- rebuild keeps the observation dirty.
--
-- topic is the one thing the observation is about, such as a person, a place,
-- an object or a decision. Consolidation writes it when it creates the
-- observation and never writes it again. A topic that would have to change is
-- the sign that one observation covers two things, or that two observations
-- cover one, and the answer to either is a split or a merge rather than a new
-- topic on the row that is there.
CREATE TABLE observations (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    partition_id    INTEGER NOT NULL REFERENCES partitions (id) ON DELETE CASCADE,
    scope_id        INTEGER REFERENCES scopes (id) ON DELETE SET NULL,
    text            TEXT NOT NULL,
    class           TEXT NOT NULL,
    scope_tag_key   TEXT NOT NULL,
    scope_tag_value TEXT NOT NULL,
    period_start    TEXT,
    period_end      TEXT,
    tokens          INTEGER NOT NULL DEFAULT 0,
    removals        INTEGER NOT NULL DEFAULT 0,
    updated_at      TEXT NOT NULL,
    topic           TEXT NOT NULL DEFAULT ''
);

-- A recall narrows the observations of one scope tag value through this index,
-- and a removal by tag reads it.
CREATE INDEX observations_by_tag
    ON observations (partition_id, scope_tag_key, scope_tag_value);

-- A rebuild reads the observations of one scope that lost a fact.
CREATE INDEX observations_dirty ON observations (scope_id, id) WHERE removals <> 0;

-- The temporal arm reads the period of an observation.
CREATE INDEX observations_by_period
    ON observations (partition_id, period_start, period_end);

-- +goose StatementBegin
CREATE TRIGGER observations_embeddings_delete AFTER DELETE ON observations
BEGIN
    DELETE FROM embeddings WHERE subject_type = 'observation' AND subject_id = old.id;
END;
-- +goose StatementEnd

-- The facts under an observation. An observation takes its entities and its
-- period from them, so this is the only link either one needs.
CREATE TABLE observation_facts (
    observation_id INTEGER NOT NULL REFERENCES observations (id) ON DELETE CASCADE,
    fact_id        INTEGER NOT NULL REFERENCES facts (id) ON DELETE CASCADE,
    PRIMARY KEY (observation_id, fact_id)
) WITHOUT ROWID;

-- Removing a fact marks every observation that held it dirty, and the graph
-- arm reads from a fact to the observations above it.
CREATE INDEX observation_facts_by_fact ON observation_facts (fact_id, observation_id);

-- The embeddings of an observation carry how many facts it holds.
-- +goose StatementBegin
CREATE TRIGGER observation_facts_embeddings_add AFTER INSERT ON observation_facts
BEGIN
    UPDATE embeddings SET facts = facts + 1
    WHERE subject_type = 'observation' AND subject_id = new.observation_id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER observation_facts_embeddings_remove AFTER DELETE ON observation_facts
BEGIN
    UPDATE embeddings SET facts = facts - 1
    WHERE subject_type = 'observation' AND subject_id = old.observation_id;
END;
-- +goose StatementEnd

-- The state of an observation before a change. Every change writes one row: an
-- update and a rebuild archive the text they replaced, and a delete and a merge
-- archive the observation they end.
--
-- The table holds no foreign key. It names the observation and its facts by
-- identity, and those rows can be gone, which is what lets the live tables keep
-- their referential integrity while this keeps a record of what was there. The
-- facts are a JSON array of identities for the same reason.
--
-- Nothing in mnemonic reads it. It is there for a person who asks why an
-- observation says what it says, or where one went.
CREATE TABLE observation_archive (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    partition_id   INTEGER NOT NULL,
    observation_id INTEGER NOT NULL,
    text           TEXT NOT NULL,
    facts          TEXT NOT NULL,
    period_start   TEXT,
    period_end     TEXT,
    archived_at    TEXT NOT NULL
);

-- The archive of one observation, newest first. The cap that each write applies
-- reads the same order.
CREATE INDEX observation_archive_by_observation
    ON observation_archive (observation_id, id DESC);

-- One index over the records a recall searches by their words: chunks, facts,
-- observations, and the conclusions that will follow.
--
-- A search ranks with BM25, which reads the statistics of the index it runs
-- over: how often a term appears in the corpus, and how long a record is
-- against the average. Two indexes give two sets of statistics, so the score of
-- a record of one could not be compared with the score of a record of the other
-- and a recall would have to take the two orders one after the other. One index
-- gives one order, and every kind competes in it. A short fact that holds a
-- word ranks above a long chunk that holds it once, because the chunk says more
-- beside it.
--
-- A fact, an observation and a conclusion are found by their text and by the
-- names of the entities they link to. A fact whose text reads "he" is therefore
-- found by a search for Bob. Those go in body, because a search over a record
-- weighs them the same. A chunk links to no entity, so its body is its text.
--
-- No date is indexed. A search narrows to a stretch of time by the period of a
-- record and the day its content was said, which it reads from the tables.
--
-- entities holds one token for each entity the record links to. A name in the
-- body is the words of that name and nothing more: "Melanie's children" is
-- indexed as the words "melanie" and "children", which every turn about
-- Melanie and every turn about children also holds. One token for the entity
-- is the entity itself, so a search for it reads the records that link to that
-- entity and no other, and the index states how many records hold it.
--
-- kind, partition and conversation are indexed rather than UNINDEXED, so a
-- search narrows to them inside the MATCH: the kinds it wants, the partition as
-- p<id>, and the conversation of a chunk as the hex of its key, which the
-- tokenizer cannot split.
--
-- The index holds tokens and no copy of the text, which is in the table of each
-- record already. Nothing reads a column back from it: a search reads the
-- rowid and the rank.
--
-- The row belongs to its record: exactly one of fact_id, observation_id and
-- chunk_id holds an identity, and removing that record removes this row and the
-- entry of the index.
CREATE TABLE memory_search (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    fact_id        INTEGER REFERENCES facts (id) ON DELETE CASCADE,
    observation_id INTEGER REFERENCES observations (id) ON DELETE CASCADE,
    chunk_id       INTEGER REFERENCES chunks (id) ON DELETE CASCADE,
    kind           TEXT NOT NULL,
    partition      INTEGER NOT NULL,
    class          TEXT NOT NULL,
    CHECK ((fact_id IS NOT NULL) + (observation_id IS NOT NULL) + (chunk_id IS NOT NULL) = 1)
);

-- One row for each record, which is what an index write conflicts on.
CREATE UNIQUE INDEX memory_search_fact
    ON memory_search (fact_id) WHERE fact_id IS NOT NULL;
CREATE UNIQUE INDEX memory_search_observation
    ON memory_search (observation_id) WHERE observation_id IS NOT NULL;
CREATE UNIQUE INDEX memory_search_chunk
    ON memory_search (chunk_id) WHERE chunk_id IS NOT NULL;

CREATE VIRTUAL TABLE memory_fts USING fts5(
    body,
    entities,
    kind,
    partition,
    conversation,
    content = '',
    contentless_delete = 1,
    tokenize = 'unicode61'
);

-- How many rows memory_search holds, which is how many records the index
-- holds. A search reads it to tell how common a word is.
--
-- SQLite keeps no count of the rows of a table, so count(*) reads every row of
-- one. The index keeps a count of its own, and it is not this one: a removal
-- from an index with contentless_delete leaves that count as it was, so it
-- only rises. The triggers on memory_search keep this row equal to the rows
-- that are there.
CREATE TABLE memory_search_count (
    id      INTEGER PRIMARY KEY CHECK (id = 1),
    records INTEGER NOT NULL
);
INSERT INTO memory_search_count (id, records) VALUES (1, 0);

-- +goose StatementBegin
CREATE TRIGGER memory_search_insert AFTER INSERT ON memory_search BEGIN
    UPDATE memory_search_count SET records = records + 1 WHERE id = 1;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER memory_search_delete AFTER DELETE ON memory_search BEGIN
    DELETE FROM memory_fts WHERE rowid = old.id;
    UPDATE memory_search_count SET records = records - 1 WHERE id = 1;
END;
-- +goose StatementEnd

-- A chunk of a document that asked to be indexed is indexed as it is written.
-- It holds its partition and its conversation as the tokens the index reads.
-- +goose StatementBegin
CREATE TRIGGER chunks_memory_search_insert AFTER INSERT ON chunks WHEN new.indexed = 1
BEGIN
    INSERT INTO memory_search (chunk_id, kind, partition, class)
    VALUES (new.id, 'chunk', (SELECT partition_id FROM documents WHERE id = new.document_id), '');
    INSERT INTO memory_fts (rowid, body, entities, kind, partition, conversation)
    SELECT s.id, new.text, '', 'chunk', new.partition, new.conversation
    FROM memory_search s WHERE s.chunk_id = new.id;
END;
-- +goose StatementEnd

-- The vocabulary of the index for each column, which says how many records hold
-- each term in their body. A search reads it to leave out a word that most
-- records hold.
CREATE VIRTUAL TABLE memory_fts_vocab USING fts5vocab(memory_fts, 'col');

-- The chunks that wait for extraction, one row for each scope that reads the
-- chunk.
--
-- Extraction reads a batch of chunks in one call rather than one chunk in each
-- call, so the work cannot be written with the chunk: what a batch holds is
-- decided when a planner packs it, from everything that is waiting at that
-- moment. This table is that set.
--
-- job_id holds the row against the job that reads it. A planner takes the rows
-- that no job holds, so two planners pack different batches. The job is
-- removed when it completes, when it is abandoned, and when its subject is
-- removed, and the rows of a job that is gone return to the set.
--
-- batch_key names the batch that a planning run put the row in, before the job
-- of that batch exists. The run writes the key, writes one job for each key,
-- and then sets job_id and clears the key in one statement, so a key is set
-- only inside the transaction of a run.
CREATE TABLE pending_extraction (
    chunk_id   INTEGER NOT NULL REFERENCES chunks (id) ON DELETE CASCADE,
    scope_id   INTEGER NOT NULL REFERENCES scopes (id) ON DELETE CASCADE,
    created_at TEXT NOT NULL,
    job_id     INTEGER REFERENCES jobs (id) ON DELETE SET NULL,
    batch_key  TEXT,
    PRIMARY KEY (chunk_id, scope_id)
) WITHOUT ROWID;

-- The planner reads the rows that no job holds, oldest first.
CREATE INDEX pending_extraction_free ON pending_extraction (created_at)
    WHERE job_id IS NULL;

-- A planning run reads back the rows it put in a batch.
CREATE INDEX pending_extraction_planned ON pending_extraction (batch_key)
    WHERE batch_key IS NOT NULL;

-- A fact that may be a second version of a claim that a call over another
-- chunk wrote.
--
-- A batch reads the chunks before it as background, so a claim that runs
-- across the cut is written by the batch that completes it and by the batch
-- that read the earlier chunk. The fact names the chunk it drew on, and the
-- merge call reads the facts of that chunk beside it.
--
-- The scope of the comparison is the scope of the fact. A call that covers
-- several scopes writes a row for each of them.
--
-- job_id and batch_key are the ones of pending_extraction: the job that decides
-- the row, and the merge call that a planning run put it in before that job
-- exists.
CREATE TABLE extraction_conflict (
    fact_id   INTEGER NOT NULL REFERENCES facts (id) ON DELETE CASCADE,
    chunk_id  INTEGER NOT NULL REFERENCES chunks (id) ON DELETE CASCADE,
    job_id    INTEGER REFERENCES jobs (id) ON DELETE SET NULL,
    batch_key TEXT,
    PRIMARY KEY (fact_id, chunk_id)
) WITHOUT ROWID;

CREATE INDEX extraction_conflict_free ON extraction_conflict (chunk_id)
    WHERE job_id IS NULL;

CREATE INDEX extraction_conflict_planned ON extraction_conflict (batch_key)
    WHERE batch_key IS NOT NULL;

-- What one consolidation pass over one group of a scope did, and what it cost.
-- The group is the scope, the scope tag and the class the pass read.
--
-- A pass writes one when it ends, whether it finished or stopped. Nothing in
-- mnemonic reads them: an application reads them to see what its memory costs
-- in calls, in tokens and in time, and how that moves as its content grows.
CREATE TABLE consolidation_runs (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    partition_id INTEGER NOT NULL REFERENCES partitions (id) ON DELETE CASCADE,
    scope_id     INTEGER REFERENCES scopes (id) ON DELETE CASCADE,
    scope_tag_key   TEXT NOT NULL DEFAULT '',
    scope_tag_value TEXT NOT NULL DEFAULT '',
    class        TEXT NOT NULL DEFAULT '',
    started_at   TEXT NOT NULL,
    finished_at  TEXT NOT NULL,
    error        TEXT NOT NULL DEFAULT '',

    facts        INTEGER NOT NULL DEFAULT 0,
    refused      INTEGER NOT NULL DEFAULT 0,
    unassigned   INTEGER NOT NULL DEFAULT 0,
    duplicates   INTEGER NOT NULL DEFAULT 0,
    restored     INTEGER NOT NULL DEFAULT 0,
    failed       INTEGER NOT NULL DEFAULT 0,

    rebuilt      INTEGER NOT NULL DEFAULT 0,
    archived     INTEGER NOT NULL DEFAULT 0,
    stale        INTEGER NOT NULL DEFAULT 0,

    created      INTEGER NOT NULL DEFAULT 0,
    updated      INTEGER NOT NULL DEFAULT 0,
    deleted      INTEGER NOT NULL DEFAULT 0,
    merged       INTEGER NOT NULL DEFAULT 0,
    split        INTEGER NOT NULL DEFAULT 0,

    batches      INTEGER NOT NULL DEFAULT 0,
    calls        INTEGER NOT NULL DEFAULT 0,
    waves        INTEGER NOT NULL DEFAULT 0,
    open_batches INTEGER NOT NULL DEFAULT 0,
    open_facts   INTEGER NOT NULL DEFAULT 0,
    oversized    INTEGER NOT NULL DEFAULT 0,

    wave_ns      INTEGER NOT NULL DEFAULT 0,
    open_ns      INTEGER NOT NULL DEFAULT 0,
    contend_ns   INTEGER NOT NULL DEFAULT 0,
    split_ns     INTEGER NOT NULL DEFAULT 0,
    embed_ns     INTEGER NOT NULL DEFAULT 0,

    input_tokens  INTEGER NOT NULL DEFAULT 0,
    cached_tokens INTEGER NOT NULL DEFAULT 0,
    output_tokens INTEGER NOT NULL DEFAULT 0,
    tokens        INTEGER NOT NULL DEFAULT 0
);

-- A list reads the runs of a partition newest first, and the trim that keeps
-- the newest runs of a scope reads the same order.
CREATE INDEX consolidation_runs_by_time ON consolidation_runs (partition_id, started_at DESC, id DESC);
CREATE INDEX consolidation_runs_by_group
    ON consolidation_runs (scope_id, class, scope_tag_key, scope_tag_value, id DESC);

-- What one unit of extraction work did: one batch of chunks, or one merge over
-- the conflicts of a boundary.
CREATE TABLE extraction_runs (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    partition_id INTEGER NOT NULL REFERENCES partitions (id) ON DELETE CASCADE,
    kind         TEXT NOT NULL,
    started_at   TEXT NOT NULL,
    finished_at  TEXT NOT NULL,
    error        TEXT NOT NULL DEFAULT '',

    scopes       INTEGER NOT NULL DEFAULT 0,
    chunks       INTEGER NOT NULL DEFAULT 0,
    background   INTEGER NOT NULL DEFAULT 0,

    facts        INTEGER NOT NULL DEFAULT 0,
    rows         INTEGER NOT NULL DEFAULT 0,
    conflicts    INTEGER NOT NULL DEFAULT 0,
    merged       INTEGER NOT NULL DEFAULT 0,

    calls        INTEGER NOT NULL DEFAULT 0,

    input_tokens  INTEGER NOT NULL DEFAULT 0,
    cached_tokens INTEGER NOT NULL DEFAULT 0,
    output_tokens INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX extraction_runs_by_time ON extraction_runs (partition_id, started_at DESC, id DESC);

-- +goose Down

DROP TABLE extraction_runs;
DROP TABLE consolidation_runs;
DROP TABLE extraction_conflict;
DROP TABLE pending_extraction;
DROP TABLE memory_fts_vocab;
DROP TRIGGER chunks_memory_search_insert;
DROP TRIGGER memory_search_delete;
DROP TRIGGER memory_search_insert;
DROP TABLE memory_search_count;
DROP TABLE memory_fts;
DROP TABLE memory_search;
DROP TABLE observation_archive;
DROP TABLE observation_facts;
DROP TRIGGER observations_embeddings_delete;
DROP TABLE observations;
DROP TABLE fact_entities;
DROP TABLE fact_tags;
DROP TRIGGER facts_embeddings_delete;
DROP TABLE facts;
DROP TABLE entity_cooccurrences;
DROP TRIGGER entities_fts_delete;
DROP TRIGGER entities_fts_insert;
DROP TABLE entities_fts;
DROP TABLE entities;
DROP TABLE schedules;
DROP TABLE failed_jobs;
DROP TRIGGER chunks_jobs_delete;
DROP TABLE jobs;
DROP TABLE claimants;
DROP TRIGGER chunks_embeddings_delete;
DROP TABLE embeddings;
DROP TABLE chunks;
DROP TABLE document_tags;
DROP TABLE documents;
DROP TRIGGER scopes_fts_update;
DROP TRIGGER scopes_fts_delete;
DROP TRIGGER scopes_fts_insert;
DROP TABLE scopes_fts;
DROP TABLE scopes;
DROP TABLE partitions;
