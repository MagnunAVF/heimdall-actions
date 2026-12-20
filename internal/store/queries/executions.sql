-- name: CreateExecution :one
-- image and script are the snapshot taken from the pipeline when the run is triggered.
INSERT INTO executions (pipeline_id, triggered_by, image, script)
VALUES (@pipeline_id, @triggered_by, @image, @script)
RETURNING *;

-- name: GetExecution :one
SELECT * FROM executions WHERE id = @id;
