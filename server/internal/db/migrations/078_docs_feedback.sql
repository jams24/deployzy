-- +goose Up
-- "Was this page helpful?" votes from the public docs. One vote per page per
-- visitor per day (re-voting flips it). `voter` is a salted hash of the client
-- IP; the raw IP is never stored.
CREATE TABLE IF NOT EXISTS docs_feedback (
    id         BIGSERIAL PRIMARY KEY,
    slug       TEXT        NOT NULL,
    helpful    BOOLEAN     NOT NULL,
    voter      TEXT        NOT NULL,
    day        DATE        NOT NULL DEFAULT CURRENT_DATE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (slug, voter, day)
);
CREATE INDEX IF NOT EXISTS idx_docs_feedback_slug ON docs_feedback(slug);

-- +goose Down
DROP TABLE IF EXISTS docs_feedback;
