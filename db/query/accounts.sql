-- name: CreateUser :one
INSERT INTO users (display_name, email, password_hash) VALUES ($1, $2, $3) RETURNING id;

-- name: GrantRole :exec
-- An empty actor means the server itself: first-run setup or the recovery command.
INSERT INTO role_events (user_id, role, department_id, action, actor_user_id) VALUES ($1, $2, $3, 'add', $4);

-- name: LockAccount :one
-- Whoever changes an account, its roles or its link takes this lock first, so they take turns.
SELECT (password_hash IS NOT NULL)::boolean AS has_password FROM users WHERE id = $1 FOR NO KEY UPDATE;

-- name: InternshipsOf :many
-- Active and ended ones, and whether each names the caller as a mentor.
SELECT c.department_id, EXISTS (
  SELECT 1 FROM membership_mentors_current k WHERE k.membership_id = m.id AND k.mentor_user_id = sqlc.arg(caller_id)
) AS names_caller
FROM memberships m JOIN cohorts c ON c.id = m.cohort_id
WHERE m.user_id = sqlc.arg(user_id);

-- name: SetPassword :exec
UPDATE users SET password_hash = $2 WHERE id = $1;

-- name: IssueLink :one
-- The database refuses an invitation for someone who has joined or is deactivated, and replaces an older link.
INSERT INTO sign_in_links (kind, token_hash, user_id, issued_by) VALUES ($1, $2, $3, $4) RETURNING expires_at;

-- name: OpenLink :one
SELECT u.id, u.display_name, u.email
FROM sign_in_links l JOIN users u ON u.id = l.user_id
WHERE l.token_hash = $1 AND l.kind = $2 AND l.expires_at > clock_timestamp();

-- name: UseLink :execrows
DELETE FROM sign_in_links WHERE token_hash = $1 AND kind = $2 AND expires_at > clock_timestamp();

-- name: DeleteLinkOf :exec
DELETE FROM sign_in_links WHERE user_id = $1;

-- name: DeleteExpiredLinks :exec
DELETE FROM sign_in_links WHERE expires_at <= clock_timestamp();
