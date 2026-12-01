-- +goose Up

-- Per-user email opt-outs, one row per muted category. Absent row = subscribed.
-- Kinds: repo_alerts (new GitHub repo suggestions), product_updates (admin
-- broadcasts), deploy_failed (deploy-failure alerts). Security, billing and
-- verification emails are not optional and never consult this table.
CREATE TABLE IF NOT EXISTS email_optouts (
    user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    kind       TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, kind)
);

-- Repositories seen on a user's GitHub account. The first scan records every
-- existing repo as 'baseline' (never emailed); repos that appear later start
-- 'pending' and move to notified | deployed | skipped.
CREATE TABLE IF NOT EXISTS github_repo_watch (
    user_id         UUID   NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    repo_id         BIGINT NOT NULL,
    full_name       TEXT   NOT NULL,
    state           TEXT   NOT NULL DEFAULT 'pending',
    repo_created_at TIMESTAMPTZ,
    first_seen      TIMESTAMPTZ NOT NULL DEFAULT now(),
    notified_at     TIMESTAMPTZ,
    PRIMARY KEY (user_id, repo_id)
);
CREATE INDEX IF NOT EXISTS idx_repo_watch_notified ON github_repo_watch(user_id, notified_at);

ALTER TABLE github_connections ADD COLUMN IF NOT EXISTS repo_watch_baseline_at TIMESTAMPTZ;
ALTER TABLE github_connections ADD COLUMN IF NOT EXISTS repo_watch_checked_at  TIMESTAMPTZ;

-- +goose Down
ALTER TABLE github_connections DROP COLUMN IF EXISTS repo_watch_checked_at;
ALTER TABLE github_connections DROP COLUMN IF EXISTS repo_watch_baseline_at;
DROP TABLE IF EXISTS github_repo_watch;
DROP TABLE IF EXISTS email_optouts;
