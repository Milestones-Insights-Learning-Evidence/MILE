-- name: CreateUser :one
INSERT INTO users (display_name, email, password_hash) VALUES ($1, $2, $3) RETURNING id;

-- name: GrantRole :exec
-- An empty actor means the server itself: first-run setup or the recovery command.
INSERT INTO role_events (user_id, role, department_id, action, actor_user_id) VALUES ($1, $2, $3, 'add', $4);
