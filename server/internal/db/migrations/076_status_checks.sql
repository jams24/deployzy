-- +goose Up
-- Public status page: one row per component per health probe. The prober writes
-- these every couple of minutes; the status page reads the latest per component
-- plus a 90-day daily uptime rollup. Raw rows are pruned past 90 days.
CREATE TABLE IF NOT EXISTS status_checks (
    id         BIGSERIAL PRIMARY KEY,
    component  TEXT NOT NULL,
    up         BOOLEAN NOT NULL,
    latency_ms INT NOT NULL DEFAULT 0,
    detail     TEXT NOT NULL DEFAULT '',
    checked_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_status_checks_comp_time ON status_checks(component, checked_at DESC);

-- +goose Down
DROP TABLE IF EXISTS status_checks;
