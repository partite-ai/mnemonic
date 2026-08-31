-- name: InsertEntities
-- The entities of a set of names, as two arrays: the name and the normalized
-- name of one entity hold the same place in each. It returns the identity of
-- each entity beside the normalized name it belongs to, which is what a caller
-- reads them back by.
--
-- A name that another call wrote first takes the row that is there: the update
-- writes the name the row already holds, so the row comes back without a change
-- to it. The normalized name is unique in a partition, so one name is written
-- one time however many places it holds in the input.
INSERT INTO entities (partition_id, name, normalized_name, mentions, first_seen, last_seen)
SELECT :partition_id, w.name, w.normalized_name, :mentions, :first_seen, :last_seen
FROM (SELECT DISTINCT ON (u.normalized_name) u.name, u.normalized_name
      FROM unnest((:names)::text[],
                  (:normalized_names)::text[]) AS u(name, normalized_name)) w
ON CONFLICT (partition_id, normalized_name) DO UPDATE SET name = entities.name
RETURNING id, normalized_name;

-- name: SelectEntitiesByName
SELECT * FROM entities
WHERE partition_id = :partition_id AND normalized_name = ANY(:names);

-- name: SelectEntities
SELECT * FROM entities
WHERE partition_id = :partition_id AND id = ANY(:entity_ids);

-- name: SelectCoOccurrences
-- The pairs of one entity with the entities named. Only that one entity is
-- checked against the partition: a pair holds two entities of one partition,
-- so a pair of an entity of this partition holds no entity of another.
SELECT lower, higher, count FROM entity_cooccurrences
WHERE EXISTS (SELECT 1 FROM entities WHERE partition_id = :partition_id AND id = :of)
  AND ((lower = :of AND higher = ANY(:with)) OR (higher = :of AND lower = ANY(:with)));

-- name: SelectDegrees
-- The degree of each entity named. Only the entities named are checked against
-- the partition: a pair holds two entities of one partition, so the pairs of
-- an entity of this partition hold no entity of another.
SELECT id, (
    SELECT count(*) FROM entity_cooccurrences
    WHERE lower = entities.id OR higher = entities.id
) AS degree
FROM entities WHERE partition_id = :partition_id AND id = ANY(:entity_ids);

-- name: SearchEntityText
-- The entities of a partition whose name is nearest the name given, nearest
-- first.
--
-- pg_trgm scores two names by the share of the three-character windows they
-- hold in common, and it pads a name itself, so a name of one character still
-- has windows. The match operator applies the floor that the connection sets,
-- which the store keeps loose: mnemonic scores every candidate itself, and a
-- strict floor here would drop a candidate that would have won.
-- The whole row comes back, so a probe costs one statement and not a second one
-- to read the rows behind the identities.
SELECT e.* FROM entities e
WHERE e.partition_id = :partition_id AND e.normalized_name % :name
ORDER BY similarity(e.normalized_name, :name) DESC, e.id
LIMIT :limit;
