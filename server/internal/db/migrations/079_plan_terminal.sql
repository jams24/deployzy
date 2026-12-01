-- +goose Up
-- Web terminal (shell into a project's container) gets its own plan switch.
-- It used to ride on allow_live_logs, which Free also has, so free users could
-- open a shell. Paid plans keep it; Free (and any unknown plan) does not.
ALTER TABLE plan_limits ADD COLUMN IF NOT EXISTS allow_terminal BOOLEAN NOT NULL DEFAULT false;
UPDATE plan_limits SET allow_terminal = true WHERE plan IN ('hobby', 'pro', 'team', 'admin');

-- +goose Down
ALTER TABLE plan_limits DROP COLUMN IF EXISTS allow_terminal;
