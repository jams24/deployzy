-- +goose Up

-- Requests and tokens that agents inside a sandbox sent through the Deployzy AI
-- gateway (on the user's own saved provider key). Per sandbox, day, provider.
CREATE TABLE IF NOT EXISTS sandbox_ai_usage (
    sandbox_id    UUID   NOT NULL,
    user_id       UUID   NOT NULL,
    day           DATE   NOT NULL,
    provider      TEXT   NOT NULL,
    requests      INT    NOT NULL DEFAULT 0,
    input_tokens  BIGINT NOT NULL DEFAULT 0,
    output_tokens BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (sandbox_id, day, provider)
);
CREATE INDEX IF NOT EXISTS sandbox_ai_usage_user_idx ON sandbox_ai_usage (user_id, day);

-- +goose Down
DROP TABLE IF EXISTS sandbox_ai_usage;
