-- name: IsClaimed :one
SELECT EXISTS (SELECT 1 FROM installation);

-- name: CreateInstallation :one
-- The table holds one row, so this is what makes the first account a one-time thing. A second attempt running
-- at the same moment waits here for the first to finish, then gets no row back.
INSERT INTO installation DEFAULT VALUES
ON CONFLICT DO NOTHING
RETURNING id;

-- name: HasOrganisation :one
SELECT EXISTS (SELECT 1 FROM organisations);

-- name: CreateOrganisation :one
-- One organisation at most, and a second attempt waits and gets no row back, as above.
INSERT INTO organisations (name) VALUES ($1)
ON CONFLICT DO NOTHING
RETURNING id;

-- name: CreateDepartment :one
INSERT INTO departments (organisation_id, name) VALUES ($1, $2) RETURNING id;

-- name: SetCalendar :exec
UPDATE installation SET time_zone = $1, working_days = $2;
