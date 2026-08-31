-- name: InsertClaimant
INSERT INTO claimants (opened_at) VALUES (:opened_at)
RETURNING *;

-- name: NewestClaimant
SELECT * FROM claimants ORDER BY id DESC LIMIT 1;

-- name: DeleteClaimantsBefore
DELETE FROM claimants WHERE id < :claimant_id;

-- name: DeleteClaimant
DELETE FROM claimants WHERE id = :claimant_id;
