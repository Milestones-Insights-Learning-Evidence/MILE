-- name: RecordAudit :exec
INSERT INTO audit_events (actor_user_id, action, target_kind, target_id, outcome, ip) VALUES ($1, $2, $3, $4, $5, $6);
