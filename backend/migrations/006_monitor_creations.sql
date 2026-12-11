CREATE TABLE IF NOT EXISTS monitor_creations (
    monitor_id BIGINT PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL
);

CREATE INDEX IF NOT EXISTS monitor_creations_user_time_idx ON monitor_creations(user_id, created_at);

INSERT INTO monitor_creations (monitor_id, user_id, created_at)
SELECT id, user_id, created_at FROM monitors WHERE created_at > clock_timestamp() - interval '1 minute'
ON CONFLICT (monitor_id) DO NOTHING;
