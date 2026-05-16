CREATE TABLE IF NOT EXISTS actress_avatar_overrides (
    actress_id INTEGER PRIMARY KEY REFERENCES derived_actress(id) ON DELETE CASCADE,
    image_url TEXT NOT NULL,
    source TEXT NOT NULL DEFAULT 'gfriends',
    match_field TEXT NOT NULL,
    match_name TEXT NOT NULL,
    gfriends_company TEXT NOT NULL,
    gfriends_alias TEXT NOT NULL,
    gfriends_target TEXT NOT NULL,
    gfriends_timestamp DOUBLE PRECISION,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_actress_avatar_overrides_enabled
    ON actress_avatar_overrides(enabled, actress_id)
    WHERE enabled;
