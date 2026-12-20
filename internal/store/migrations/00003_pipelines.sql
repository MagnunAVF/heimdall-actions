-- +goose Up
-- A pipeline is a saved job definition: the image to run and the shell script to run in it.
CREATE TABLE pipelines (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id uuid NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    name       text NOT NULL,
    image      text NOT NULL,
    script     text NOT NULL,
    created_by uuid NOT NULL REFERENCES users (id) ON DELETE RESTRICT,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (project_id, name)
);

CREATE INDEX pipelines_created_by_idx ON pipelines (created_by);

-- +goose Down
DROP TABLE pipelines;
