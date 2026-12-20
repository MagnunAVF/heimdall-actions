-- +goose Up
CREATE TYPE execution_status AS ENUM ('pending', 'running', 'succeeded', 'failed');

-- One run of a pipeline. image and script are copied from the pipeline when the run is
-- triggered, so editing the pipeline later does not rewrite history.
CREATE TABLE executions (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    pipeline_id  uuid NOT NULL REFERENCES pipelines (id) ON DELETE CASCADE,
    triggered_by uuid NOT NULL REFERENCES users (id) ON DELETE RESTRICT,
    status       execution_status NOT NULL DEFAULT 'pending',
    image        text NOT NULL,
    script       text NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    started_at   timestamptz,
    finished_at  timestamptz,
    updated_at   timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT executions_finished_only_when_done
        CHECK (finished_at IS NULL OR status IN ('succeeded', 'failed')),
    CONSTRAINT executions_finished_after_started
        CHECK (finished_at IS NULL OR started_at IS NULL OR finished_at >= started_at)
);

-- History of a pipeline, newest first.
CREATE INDEX executions_pipeline_id_created_at_idx ON executions (pipeline_id, created_at DESC);
CREATE INDEX executions_triggered_by_idx ON executions (triggered_by);
-- Executions still in flight, for the worker to resume after a restart.
CREATE INDEX executions_active_status_idx ON executions (status)
    WHERE status IN ('pending', 'running');

-- +goose Down
DROP TABLE executions;
DROP TYPE execution_status;
