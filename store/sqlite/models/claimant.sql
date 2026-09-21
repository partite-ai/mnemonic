-- name: InsertClaimant
INSERT INTO claimants (opened_at) VALUES (:opened_at)
RETURNING *;

-- name: DeleteClaimants
DELETE FROM claimants;

-- name: DeleteClaimant
DELETE FROM claimants WHERE id = :claimant_id;
