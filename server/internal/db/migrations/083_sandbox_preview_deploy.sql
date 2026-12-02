-- +goose Up

-- Sandbox preview URLs: https://sbx-<preview_token>-<port>.<app-domain> routes
-- to that port inside the running sandbox. The token is random and only the
-- owner sees it. deployed_project_id links a sandbox to the project it was
-- deployed as, so "Deploy" again updates that project instead of making a new one.
ALTER TABLE sandboxes ADD COLUMN IF NOT EXISTS preview_token TEXT;
ALTER TABLE sandboxes ADD COLUMN IF NOT EXISTS deployed_project_id UUID;
CREATE UNIQUE INDEX IF NOT EXISTS sandboxes_preview_token_idx ON sandboxes (preview_token) WHERE preview_token IS NOT NULL;

-- +goose Down
DROP INDEX IF EXISTS sandboxes_preview_token_idx;
ALTER TABLE sandboxes DROP COLUMN IF EXISTS deployed_project_id;
ALTER TABLE sandboxes DROP COLUMN IF EXISTS preview_token;
