-- +goose Up
-- Sandboxes: on-demand isolated containers from a curated base image. A user
-- spins one up, gets an interactive web shell, runs scripts / tests code, and
-- it is auto-reaped when idle or past its max lifetime. Plan-gated + hard-capped
-- because arbitrary compute is our biggest abuse surface. MVP: local host only
-- (worker_server_id reserved for a later multi-host rollout).
CREATE TABLE IF NOT EXISTS sandboxes (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id          UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name             TEXT NOT NULL,
    image            TEXT NOT NULL,
    status           TEXT NOT NULL DEFAULT 'provisioning', -- provisioning|running|stopped|error|deleting
    container_id     TEXT,
    worker_server_id UUID,
    memory_mb        INT              NOT NULL DEFAULT 512,
    cpu_limit        DOUBLE PRECISION NOT NULL DEFAULT 1.0,
    persist          BOOLEAN          NOT NULL DEFAULT false,
    error            TEXT,
    last_active_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at       TIMESTAMPTZ,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_sandboxes_user   ON sandboxes(user_id);
CREATE INDEX IF NOT EXISTS idx_sandboxes_status ON sandboxes(status);

-- Plan gating: free plans get none (upsell); paid plans (those that already
-- unlock live logs / the web terminal) get a small capped allowance.
ALTER TABLE plan_limits ADD COLUMN IF NOT EXISTS allow_sandboxes BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE plan_limits ADD COLUMN IF NOT EXISTS max_sandboxes   INT     NOT NULL DEFAULT 0;

UPDATE plan_limits SET allow_sandboxes = true, max_sandboxes = 3  WHERE allow_live_logs = true AND plan <> 'admin';
UPDATE plan_limits SET allow_sandboxes = true, max_sandboxes = 50 WHERE plan = 'admin';

-- +goose Down
DROP TABLE IF EXISTS sandboxes;
ALTER TABLE plan_limits DROP COLUMN IF EXISTS allow_sandboxes;
ALTER TABLE plan_limits DROP COLUMN IF EXISTS max_sandboxes;
