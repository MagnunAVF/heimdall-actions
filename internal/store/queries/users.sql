-- name: UpsertUser :one
-- Creates the user on first sight of a Keycloak sub and refreshes the profile afterwards.
INSERT INTO users (sub, username, email)
VALUES (@sub, @username, sqlc.narg('email'))
ON CONFLICT (sub) DO UPDATE
SET username   = EXCLUDED.username,
    email      = EXCLUDED.email,
    updated_at = now()
RETURNING *;

-- name: GetUser :one
SELECT * FROM users WHERE id = @id;

-- name: GetUserBySub :one
SELECT * FROM users WHERE sub = @sub;
