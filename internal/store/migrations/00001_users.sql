-- +goose Up
-- Users are created on their first authenticated API call and keyed by the Keycloak sub claim.
CREATE TABLE users (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    sub        text NOT NULL UNIQUE,
    username   text NOT NULL,
    email      text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE users;
