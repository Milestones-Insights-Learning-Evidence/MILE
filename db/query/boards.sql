-- name: LockBoard :one
-- The shared lock that comes first in every task change (db/SCHEMA.md, "How the application
-- writes a change"). Task changes do not block each other; a workflow version switch waits.
SELECT id, workflow_version_id FROM boards WHERE id = $1 FOR SHARE;
