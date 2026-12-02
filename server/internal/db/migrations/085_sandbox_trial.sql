-- +goose Up

-- Free sandbox trial: free-plan users get N minutes a day (app_settings
-- sandbox_trial / sandbox_trial_minutes). A trial sandbox is flagged so the
-- plan-revoked sweep leaves it alone; each run is a session, and today's usage
-- is summed from sessions.
ALTER TABLE sandboxes ADD COLUMN IF NOT EXISTS trial BOOLEAN NOT NULL DEFAULT false;

CREATE TABLE IF NOT EXISTS sandbox_trial_sessions (
    id         BIGSERIAL PRIMARY KEY,
    user_id    UUID        NOT NULL,
    sandbox_id UUID        NOT NULL,
    started_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    ends_at    TIMESTAMPTZ NOT NULL,
    ended_at   TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS sandbox_trial_sessions_user_idx ON sandbox_trial_sessions (user_id, started_at);
CREATE INDEX IF NOT EXISTS sandbox_trial_sessions_open_idx ON sandbox_trial_sessions (sandbox_id) WHERE ended_at IS NULL;

-- +goose Down
DROP TABLE IF EXISTS sandbox_trial_sessions;
ALTER TABLE sandboxes DROP COLUMN IF EXISTS trial;
