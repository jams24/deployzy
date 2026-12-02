-- +goose Up

-- Admin-managed subdomain blocklist (on top of the built-in reserved names in
-- db/subdomains.go). match: exact | contains | prefix. contains/prefix compare
-- a normalised form (lowercase, no hyphens, common digit look-alikes mapped:
-- 0→o 1→l 3→e 4→a 5→s 7→t), so "paypal" also blocks "pay-pa1-login".
CREATE TABLE IF NOT EXISTS blocked_names (
    pattern    TEXT PRIMARY KEY,
    match      TEXT NOT NULL DEFAULT 'exact',
    reason     TEXT NOT NULL DEFAULT '',
    created_by TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Every refused claim of a reserved/blocked name, for the admin view.
CREATE TABLE IF NOT EXISTS blocked_name_events (
    id         BIGSERIAL PRIMARY KEY,
    rule       TEXT NOT NULL,
    attempt    TEXT NOT NULL,
    user_id    TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS blocked_name_events_created_idx ON blocked_name_events (created_at DESC);
CREATE INDEX IF NOT EXISTS blocked_name_events_rule_idx ON blocked_name_events (rule);

-- Our own brand can't be borrowed in any form.
INSERT INTO blocked_names (pattern, match, reason, created_by)
VALUES ('deployzy', 'contains', 'Deployzy brand', 'system')
ON CONFLICT (pattern) DO NOTHING;

-- +goose Down
DROP TABLE IF EXISTS blocked_name_events;
DROP TABLE IF EXISTS blocked_names;
