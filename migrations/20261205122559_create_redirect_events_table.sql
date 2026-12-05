-- +goose Up
CREATE TABLE IF NOT EXISTS redirect_events (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    short_code VARCHAR(16) NOT NULL REFERENCES short_urls(short_code) ON DELETE CASCADE,
    bytes_saved BIGINT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by UUID REFERENCES users(id) ON DELETE SET NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_by UUID REFERENCES users(id) ON DELETE SET NULL,
    deleted_at TIMESTAMPTZ,
    deleted_by UUID REFERENCES users(id) ON DELETE SET NULL
);

CREATE INDEX IF NOT EXISTS idx_redirect_events_short_code ON redirect_events (short_code);
CREATE INDEX IF NOT EXISTS idx_redirect_events_deleted_at ON redirect_events (deleted_at);

-- +goose Down
DROP TABLE IF EXISTS redirect_events;
