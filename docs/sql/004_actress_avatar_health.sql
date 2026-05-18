CREATE TABLE IF NOT EXISTS actress_avatar_health (
    actress_id INTEGER PRIMARY KEY REFERENCES derived_actress(id) ON DELETE CASCADE,
    image_url TEXT NOT NULL,
    check_url TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('valid', 'invalid', 'error')),
    http_status INTEGER,
    content_type TEXT,
    content_length BIGINT,
    error TEXT,
    checked_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_actress_avatar_health_valid
    ON actress_avatar_health (actress_id)
    WHERE status = 'valid';

CREATE INDEX IF NOT EXISTS idx_actress_avatar_health_updated_at
    ON actress_avatar_health (updated_at);
