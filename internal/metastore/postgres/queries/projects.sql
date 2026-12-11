-- name: CreateProject :one
INSERT INTO projects (slug, name, created_at)
VALUES (@slug, @name, @created_at)
RETURNING *;

-- name: ProjectByID :one
SELECT * FROM projects WHERE id = @id;

-- name: ProjectBySlug :one
SELECT * FROM projects WHERE slug = @slug;
