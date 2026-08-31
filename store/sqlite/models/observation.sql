-- name: InsertObservation
INSERT INTO observations (partition_id, scope_id, topic, text, class, scope_tag_key,
                          scope_tag_value, period_start, period_end, tokens, updated_at)
VALUES (:partition_id, :scope_id, :topic, :text, :class, :scope_tag_key,
        :scope_tag_value, :period_start, :period_end, :tokens, :updated_at)
RETURNING *;

-- name: SelectObservations
SELECT * FROM observations
WHERE partition_id = :partition_id AND id IN (:observation_ids!);

-- name: SelectDirtyObservations
SELECT * FROM observations
WHERE scope_id = :scope_id AND class = :class
  AND scope_tag_key = :key AND scope_tag_value = :value
  AND removals <> 0
ORDER BY id LIMIT :limit;

-- name: InsertObservationFacts
-- Links an observation to the facts named, as a JSON array of fact ids. Each id
-- goes to the foreign key as given, so a fact that is gone fails the write. A
-- link that is there already stands.
INSERT INTO observation_facts (observation_id, fact_id)
SELECT :observation_id, j.value
FROM json_each(:facts) j
WHERE true
ON CONFLICT DO NOTHING;

-- name: DeleteObservationFacts
DELETE FROM observation_facts
WHERE observation_id = :observation_id AND fact_id IN (:fact_ids!);

-- name: SelectObservationSaidAt
-- The day the newest content under each observation was said. An observation
-- states what its facts state, so this date is how old what it says is. The
-- day consolidation wrote the text is no part of it.
SELECT link.observation_id, max(f.observed_at) AS said_at
FROM observation_facts link
JOIN facts f ON f.id = link.fact_id
WHERE link.observation_id IN (:observation_ids!) AND f.observed_at IS NOT NULL
GROUP BY link.observation_id;

-- name: SelectObservationFacts
SELECT observation_id, fact_id FROM observation_facts
WHERE observation_id IN (:observation_ids!)
ORDER BY observation_id, fact_id;

-- name: WriteObservationText
UPDATE observations
SET text = :text, period_start = :period_start, period_end = :period_end,
    tokens = :tokens, updated_at = :updated_at
WHERE id = :observation_id;

-- name: MarkObservationRebuilt
-- Clears the count of removals of one observation, while it holds the count
-- that the rebuild read. An observation that holds another count, or that is
-- gone, matches no row.
UPDATE observations SET removals = 0
WHERE partition_id = :partition_id AND id = :observation_id AND removals = :removals
RETURNING *;

-- name: CountSelectedObservations
SELECT count(*) FROM observations WHERE :going!;

-- name: MarkObservationsDirty
-- Marks every observation that holds a fact of a removal, before the removal:
-- after it no link is left to read them through. The count of removals of each
-- observation goes up by one, however many of its facts the removal takes.
UPDATE observations SET removals = removals + 1
WHERE id IN (SELECT link.observation_id FROM facts
             JOIN observation_facts link ON link.fact_id = facts.id
             WHERE :going!);

-- name: ArchiveObservations
-- The state of each observation named, written to the archive before the text
-- changes or the observation goes.
INSERT INTO observation_archive (partition_id, observation_id, text, facts,
                                 period_start, period_end, archived_at)
SELECT observations.partition_id, observations.id, observations.text,
       coalesce((SELECT json_group_array(held.fact_id) FROM observation_facts held
                 WHERE held.observation_id = observations.id), '[]'),
       observations.period_start, observations.period_end, :archived_at
FROM observations
WHERE :going!;

-- name: TrimObservationArchive
-- Keeps the newest states of each observation named, as many as the cap, and
-- removes the older ones.
DELETE FROM observation_archive
WHERE id IN (
    SELECT id FROM (
        SELECT a.id, row_number() OVER (PARTITION BY a.observation_id ORDER BY a.id DESC) AS place
        FROM observation_archive a
        WHERE a.observation_id IN (SELECT observations.id FROM observations WHERE :going!)
    )
    WHERE place > :cap
);

-- name: DeleteObservations
DELETE FROM observations WHERE :going!;

-- name: SelectObservationTimelines
-- The events under the observations named, oldest first.
--
-- They are the active facts under each observation that locate a claim in
-- time, in the order the claims hold. A fact with no period states how
-- something stands rather than something that happened, and belongs to no
-- timeline. A merged fact is absent, because another fact replaces it.
--
-- The row carries the observed date, which is the day the content that states
-- the claim was said. The order is the period, and the date is what the claim
-- was said on: a claim about last week can be said at any time after it.
SELECT link.observation_id, f.id AS fact_id, f.text, f.tokens, f.observed_at
FROM observation_facts link
JOIN facts f ON f.id = link.fact_id
WHERE link.observation_id IN (:observation_ids!) AND f.state = :state
  AND f.period_start IS NOT NULL
ORDER BY f.period_start, f.id;

-- name: SelectObservationsOfFacts
-- The observations that hold each of the facts named, one row for each link,
-- in the order of the fact and then of the observation.
SELECT link.observation_id, link.fact_id FROM observation_facts link
JOIN observations ob ON ob.id = link.observation_id
WHERE ob.partition_id = :partition_id AND link.fact_id IN (:fact_ids!)
ORDER BY link.fact_id, link.observation_id;

-- name: SelectObservationArchive
-- The partition is in the filter although the identity is unique, because the
-- identity comes from an application and a partition reads its own rows alone.
-- A negative limit is every row, which is what SQLite makes of it.
SELECT observation_id, text, facts, period_start, period_end, archived_at
FROM observation_archive
WHERE partition_id = :partition_id AND observation_id = :observation_id
ORDER BY id DESC LIMIT :limit;

-- name: ListObservations
-- One page of the observations of a partition. A search matches the text of an
-- observation and the names of the entities its facts name, which is what the
-- index that holds the claims of a partition keeps for one.
SELECT
    o.*,
    :sort! AS __cursor,
    lead(o.id) OVER (ORDER BY :sort! :order!) IS NULL AS __last
FROM observations o
WHERE o.partition_id = :partition_id
--when :cursor.HasValue
  AND :sort! :order!compare :cursor
--endwhen
--when :class.HasValue
  AND o.class = :class
--endwhen
--when :tag_key.HasValue
  AND o.scope_tag_key = :tag_key AND o.scope_tag_value = :tag_value
--endwhen
--when :fact_id.HasValue
  AND EXISTS (SELECT 1 FROM observation_facts link
              WHERE link.observation_id = o.id AND link.fact_id = :fact_id)
--endwhen
--when :search.HasValue
  AND o.id IN (SELECT ms.observation_id FROM memory_search ms
               WHERE ms.observation_id IS NOT NULL
                 AND ms.id IN (SELECT rowid FROM memory_fts WHERE memory_fts MATCH :search))
--endwhen
ORDER BY :sort! :order!
--when :limit.HasValue
LIMIT :limit
--endwhen
;

-- name: CountObservations
SELECT count(*) FROM observations o
WHERE o.partition_id = :partition_id
--when :class.HasValue
  AND o.class = :class
--endwhen
--when :tag_key.HasValue
  AND o.scope_tag_key = :tag_key AND o.scope_tag_value = :tag_value
--endwhen
--when :fact_id.HasValue
  AND EXISTS (SELECT 1 FROM observation_facts link
              WHERE link.observation_id = o.id AND link.fact_id = :fact_id)
--endwhen
--when :search.HasValue
  AND o.id IN (SELECT ms.observation_id FROM memory_search ms
               WHERE ms.observation_id IS NOT NULL
                 AND ms.id IN (SELECT rowid FROM memory_fts WHERE memory_fts MATCH :search))
--endwhen
;

-- name: CountPartitionObservations
SELECT count(*) FROM observations WHERE partition_id = :partition_id;

-- name: DeletePartitionObservations
DELETE FROM observations WHERE partition_id = :partition_id;
