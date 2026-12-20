-- name: CreateProject :one
INSERT INTO projects (name, description, created_by)
VALUES (@name, @description, @created_by)
RETURNING *;

-- name: GetProject :one
SELECT * FROM projects WHERE id = @id;

-- name: AddProjectMember :one
INSERT INTO project_members (project_id, user_id, role)
VALUES (@project_id, @user_id, @role)
RETURNING *;

-- name: GetMemberRole :one
SELECT role FROM project_members WHERE project_id = @project_id AND user_id = @user_id;
