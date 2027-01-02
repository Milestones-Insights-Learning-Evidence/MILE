-- name: AccountByEmail :one
SELECT id, password_hash FROM users WHERE email = $1;

-- name: ReplacePasswordHash :execrows
-- The same password, hashed again with today's costs. Does nothing if the password changed meanwhile.
UPDATE users SET password_hash = sqlc.arg(new_hash) WHERE id = $1 AND password_hash = sqlc.arg(old_hash);

-- name: StartSession :one
-- No row comes back if the password changed, or the account was deactivated, after the password was checked.
INSERT INTO sessions (token_hash, user_id, ip, browser)
SELECT sqlc.arg(token_hash), u.id, sqlc.narg(ip), sqlc.narg(browser)
FROM users u WHERE u.id = sqlc.arg(user_id) AND u.password_hash = sqlc.arg(password_hash) AND u.state = 'active'
FOR SHARE
RETURNING expires_at;

-- name: SessionByToken :one
SELECT s.id, s.user_id, u.display_name, u.email
FROM sessions s JOIN users u ON u.id = s.user_id
WHERE s.token_hash = $1 AND s.expires_at > clock_timestamp() AND u.state = 'active';

-- name: RolesOf :many
SELECT role, department_id FROM user_roles WHERE user_id = $1;

-- name: EndSession :execrows
DELETE FROM sessions WHERE id = $1;

-- name: EndSessionByToken :exec
DELETE FROM sessions WHERE token_hash = $1;

-- name: EndSessionsOf :exec
DELETE FROM sessions WHERE user_id = $1;

-- name: DeleteExpiredSessions :exec
DELETE FROM sessions WHERE expires_at <= clock_timestamp();
