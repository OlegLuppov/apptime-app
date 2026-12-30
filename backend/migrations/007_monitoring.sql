ALTER TABLE monitors
    ADD COLUMN IF NOT EXISTS version BIGINT NOT NULL DEFAULT 1,
    ADD COLUMN IF NOT EXISTS next_check_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    ADD COLUMN IF NOT EXISTS lease_token TEXT,
    ADD COLUMN IF NOT EXISTS lease_until TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS status TEXT NOT NULL DEFAULT 'unknown',
    ADD COLUMN IF NOT EXISTS last_checked_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS last_http_code INTEGER,
    ADD COLUMN IF NOT EXISTS last_error TEXT;

CREATE INDEX IF NOT EXISTS monitors_due_idx ON monitors(next_check_at, id);

CREATE TABLE IF NOT EXISTS monitor_buckets (
    monitor_id BIGINT NOT NULL REFERENCES monitors(id) ON DELETE CASCADE,
    resolution INTEGER NOT NULL CHECK (resolution IN (60, 3600)),
    bucket_start TIMESTAMPTZ NOT NULL,
    total BIGINT NOT NULL CHECK (total >= 0),
    successful BIGINT NOT NULL CHECK (successful >= 0 AND successful <= total),
    PRIMARY KEY (monitor_id, resolution, bucket_start)
);
CREATE INDEX IF NOT EXISTS monitor_buckets_retention_idx ON monitor_buckets(resolution, bucket_start);
