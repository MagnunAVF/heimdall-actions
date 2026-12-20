-- +goose Up
-- The image whitelist: a job may only run an image listed here. image is the full reference as
-- users submit it (for example alpine:3.20).
CREATE TABLE allowed_images (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    image       text NOT NULL UNIQUE,
    description text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE allowed_images;
