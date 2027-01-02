-- name: CreateCohort :one
-- No row comes back if the department already has a cohort of this name.
INSERT INTO cohorts (department_id, name, starts_on, ends_on, created_by) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (department_id, name) DO NOTHING
RETURNING id;

-- name: AddCheckpoints :exec
INSERT INTO cohort_checkpoints (cohort_id, day_offset) SELECT $1, unnest(sqlc.arg(days)::integer[]);

-- name: Cohorts :many
SELECT id, department_id, name, starts_on, ends_on FROM cohorts
WHERE sqlc.arg(all_departments)::boolean OR department_id = ANY(sqlc.arg(departments)::uuid[])
ORDER BY starts_on DESC, name;

-- name: CohortByID :one
SELECT department_id, starts_on, ends_on FROM cohorts WHERE id = $1;

-- name: AddMembership :exec
INSERT INTO memberships (cohort_id, user_id, joined_on) VALUES ($1, $2, $3);

-- name: Now :one
-- The database's clock, and the time zone that says which day it is.
SELECT time_zone, clock_timestamp()::timestamptz AS now FROM installation;
