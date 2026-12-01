-- +goose Up
-- "Sign in with GitHub": link an account to a GitHub user by its numeric id,
-- which (unlike the login name) never changes or gets reused.
ALTER TABLE users ADD COLUMN IF NOT EXISTS github_id BIGINT;
CREATE UNIQUE INDEX IF NOT EXISTS idx_users_github_id ON users(github_id) WHERE github_id IS NOT NULL;

-- +goose Down
DROP INDEX IF EXISTS idx_users_github_id;
ALTER TABLE users DROP COLUMN IF EXISTS github_id;
