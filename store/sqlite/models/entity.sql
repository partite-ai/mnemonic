-- name: InsertEntity
INSERT INTO entities (partition_id, name, normalized_name, mentions, first_seen, last_seen)
VALUES (:partition_id, :name, :normalized_name, :mentions, :first_seen, :last_seen)
ON CONFLICT (partition_id, normalized_name) DO UPDATE SET name = entities.name
RETURNING *;

-- name: SelectEntitiesByName
SELECT * FROM entities
WHERE partition_id = :partition_id AND normalized_name IN (:names!);

-- name: SelectEntities
SELECT * FROM entities
WHERE partition_id = :partition_id AND id IN (:entity_ids!);

-- name: SelectCoOccurrences
-- The pairs of one entity with the entities named. Only that one entity is
-- checked against the partition: a pair holds two entities of one partition,
-- so a pair of an entity of this partition holds no entity of another.
SELECT lower, higher, count FROM entity_cooccurrences
WHERE EXISTS (SELECT 1 FROM entities WHERE partition_id = :partition_id AND id = :of)
  AND ((lower = :of AND higher IN (:with!)) OR (higher = :of AND lower IN (:with!)));

-- name: SelectDegrees
-- The degree of each entity named. Only the entities named are checked against
-- the partition: a pair holds two entities of one partition, so the pairs of
-- an entity of this partition hold no entity of another.
--
-- The partition is compared with a unary plus, which keeps it out of the choice
-- of index. The query reads only the identity of an entity, so the index over
-- the partition and the name covers it, and without the plus SQLite reads every
-- entity of the partition to find the few named rather than seeking each one.
SELECT id, (
    SELECT count(*) FROM entity_cooccurrences
    WHERE lower = entities.id OR higher = entities.id
) AS degree
FROM entities WHERE +partition_id = :partition_id AND id IN (:entity_ids!);

-- name: SearchEntityText
SELECT rowid FROM entities_fts
WHERE entities_fts MATCH :match AND partition = :partition_id
ORDER BY rank
LIMIT :limit;
