-- name: InsertSchedule
-- One kind of periodic work. A row that is there already stands, so every
-- process can write the schedules it runs.
INSERT INTO schedules (name, run_after) VALUES (:name, :run_after)
ON CONFLICT DO NOTHING;

-- name: ClaimSchedule
-- Take one schedule that is due and that nobody holds. It returns nothing for a
-- schedule another claimant took, which is how one tick makes one run.
UPDATE schedules SET claimed_by = :claimant_id, claimed_at = :now
WHERE name = :name AND claimed_by IS NULL AND run_after <= :now
RETURNING *;

-- name: FinishSchedule
-- Release the claim and set the next run. A schedule this claimant does not
-- hold matches no row.
UPDATE schedules
SET claimed_by = NULL, claimed_at = NULL, run_after = :run_after,
    attempts = :attempts, last_run_at = :now, last_error = :last_error
WHERE name = :name AND claimed_by = :claimant_id
RETURNING *;

-- name: ReleaseSchedule
-- Release the claim on one schedule that did not run. The next run, the
-- attempts and the last run stay as they are.
UPDATE schedules SET claimed_by = NULL, claimed_at = NULL
WHERE name = :name AND claimed_by = :claimant_id
RETURNING *;

-- name: ReleaseSchedulesOf
-- Free the schedules of a claimant that is gone.
UPDATE schedules SET claimed_by = NULL, claimed_at = NULL
WHERE claimed_by = :claimant_id;

-- name: ReleaseSchedulesOfAny
-- Free the periodic work of the claimants that are gone.
UPDATE schedules SET claimed_by = NULL, claimed_at = NULL
WHERE claimed_by = ANY(:claimant_ids);

-- name: SelectSchedules
SELECT * FROM schedules ORDER BY name;
