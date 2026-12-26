-- name: MoveTask :execrows
-- Changes nothing when the task is no longer at the version the client saw.
UPDATE tasks
SET column_id = sqlc.arg(to_column_id), version = sqlc.arg(expected_version)::bigint + 1
WHERE id = sqlc.arg(task_id) AND board_id = sqlc.arg(board_id) AND version = sqlc.arg(expected_version)::bigint;

-- name: RecordMove :one
-- The database fills in the source column, the time spent there and the direction.
INSERT INTO transitions (task_id, kind, workflow_version_id, to_column_id, actor_user_id)
VALUES ($1, 'move', $2, $3, $4)
RETURNING id, is_backward;
