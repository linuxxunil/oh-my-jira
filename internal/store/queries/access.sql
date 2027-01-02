-- name: UserByID :one
SELECT * FROM users WHERE id = $1;
-- name: UserByUsername :one
SELECT * FROM users WHERE username = $1;
-- name: UserByHQName :one
SELECT * FROM users WHERE hq_username = $1;
-- name: ListUsers :many
SELECT * FROM users ORDER BY username;
-- name: CreateUser :one
INSERT INTO users (username, display_name, email, kind, password_hash, hq_username, is_admin)
VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING *;
-- name: ActivatePlaceholder :one
UPDATE users SET kind = 'ldap', username = $2, display_name = $3, email = $4, active = true WHERE id = $1 RETURNING *;
-- name: UpdateLDAPProfile :exec
UPDATE users SET display_name = $2, email = $3 WHERE id = $1;
-- name: SetUserActive :exec
UPDATE users SET active = $2 WHERE id = $1;
-- name: SetUserAdmin :exec
UPDATE users SET is_admin = $2 WHERE id = $1;
-- name: SetUserPassword :exec
UPDATE users SET password_hash = $2 WHERE id = $1;
-- name: SetUserLocale :exec
UPDATE users SET locale = $2 WHERE id = $1;
-- name: SetHQName :exec
UPDATE users SET hq_username = $2 WHERE id = $1;
-- name: CountActiveLocalAdmins :one
SELECT count(*) FROM users WHERE kind = 'local' AND is_admin AND active;
-- name: RetireUser :exec
UPDATE users SET active = false, username = username || ' (已併入 ' || $2::text || ')', hq_username = NULL WHERE id = $1;

-- name: CreateSession :exec
INSERT INTO sessions (token_hash, user_id, expires_at) VALUES ($1,$2,$3);
-- name: SessionUser :one
SELECT u.* FROM sessions s JOIN users u ON u.id = s.user_id
WHERE s.token_hash = $1 AND s.expires_at > now() AND u.active;
-- name: DeleteSession :exec
DELETE FROM sessions WHERE token_hash = $1;
-- name: DeleteUserSessions :exec
DELETE FROM sessions WHERE user_id = $1;
-- name: DeleteExpiredSessions :exec
DELETE FROM sessions WHERE expires_at < now();

-- name: ListGroups :many
SELECT g.id, g.name, coalesce(array_agg(m.user_id ORDER BY m.user_id) FILTER (WHERE m.user_id IS NOT NULL), '{}')::bigint[] AS member_ids
FROM groups g LEFT JOIN group_members m ON m.group_id = g.id GROUP BY g.id ORDER BY g.name;
-- name: CreateGroup :one
INSERT INTO groups (name) VALUES ($1) RETURNING *;
-- name: AddGroupMember :exec
INSERT INTO group_members (group_id, user_id) VALUES ($1,$2) ON CONFLICT DO NOTHING;
-- name: RemoveGroupMember :exec
DELETE FROM group_members WHERE group_id = $1 AND user_id = $2;
-- name: MoveGroupMemberships :exec
INSERT INTO group_members (group_id, user_id)
SELECT m.group_id, $2::bigint FROM group_members m WHERE m.user_id = $1 ON CONFLICT DO NOTHING;
-- name: MoveProjectRoles :exec
INSERT INTO project_role_actors (project_id, role_id, user_id)
SELECT a.project_id, a.role_id, $2::bigint FROM project_role_actors a WHERE a.user_id = $1 ON CONFLICT DO NOTHING;

-- name: ListRoles :many
SELECT r.id, r.name, array_agg(p.permission ORDER BY p.permission)::text[] AS permissions
FROM roles r JOIN role_permissions p ON p.role_id = r.id GROUP BY r.id ORDER BY r.id;
-- name: ListProjectActors :many
SELECT a.id, a.role_id, a.user_id, a.group_id, u.display_name AS user_name, g.name AS group_name
FROM project_role_actors a LEFT JOIN users u ON u.id = a.user_id LEFT JOIN groups g ON g.id = a.group_id
WHERE a.project_id = $1 ORDER BY a.role_id, a.id;
-- name: AddProjectActor :exec
INSERT INTO project_role_actors (project_id, role_id, user_id, group_id) VALUES ($1,$2,$3,$4) ON CONFLICT DO NOTHING;
-- name: RemoveProjectActor :exec
DELETE FROM project_role_actors WHERE id = $1 AND project_id = $2;

-- name: ProjectPermissions :many
SELECT DISTINCT a.project_id, p.permission
FROM project_role_actors a JOIN role_permissions p ON p.role_id = a.role_id
WHERE a.user_id = sqlc.arg(uid)::bigint
   OR a.group_id IN (SELECT gm.group_id FROM group_members gm WHERE gm.user_id = sqlc.arg(uid)::bigint);

-- name: UpsertHQToken :exec
INSERT INTO hq_tokens (user_id, ciphertext, last4, expires_at, status, checked_at)
VALUES ($1,$2,$3,$4,$5,$6)
ON CONFLICT (user_id) DO UPDATE SET ciphertext = EXCLUDED.ciphertext, last4 = EXCLUDED.last4,
  expires_at = EXCLUDED.expires_at, status = EXCLUDED.status, checked_at = EXCLUDED.checked_at, reminded_at = NULL;
-- name: HQToken :one
SELECT * FROM hq_tokens WHERE user_id = $1;
-- name: DeleteHQToken :exec
DELETE FROM hq_tokens WHERE user_id = $1;
-- name: TokensToRemind :many
SELECT t.user_id, t.expires_at, u.email, u.locale, u.display_name FROM hq_tokens t JOIN users u ON u.id = t.user_id
WHERE t.reminded_at IS NULL AND t.expires_at <= (now() + interval '14 days')::date;
-- name: MarkTokenReminded :exec
UPDATE hq_tokens SET reminded_at = now() WHERE user_id = $1;
-- name: TokensToRevalidate :many
SELECT user_id FROM hq_tokens WHERE status <> 'invalid' AND (checked_at IS NULL OR checked_at < now() - interval '6 hours');
-- name: SetTokenStatus :exec
UPDATE hq_tokens SET status = $2, checked_at = now() WHERE user_id = $1;
-- name: LogTokenAccess :exec
INSERT INTO hq_token_access_log (user_id, purpose) VALUES ($1,$2);
