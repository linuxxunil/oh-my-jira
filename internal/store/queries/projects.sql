-- name: ListProjects :many
SELECT * FROM projects ORDER BY key;
-- name: ProjectByKey :one
SELECT * FROM projects WHERE key = $1;
-- name: ProjectByID :one
SELECT * FROM projects WHERE id = $1;
-- name: CreateProject :one
INSERT INTO projects (key, name, description, lead_id) VALUES ($1,$2,$3,$4) RETURNING *;
-- name: UpdateProject :exec
UPDATE projects SET name = $2, description = $3, lead_id = $4 WHERE id = $1;
