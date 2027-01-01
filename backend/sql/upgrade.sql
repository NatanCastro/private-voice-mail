-- Brings an existing database to the current schema/schema.sql, keeping its
-- data. It can be run any number of times.
--
-- Audios without a transcription become pending, so the API requests it.
-- Audios without an owner are kept, but nobody sees them until they are given
-- to an account with the claim-audios command.
BEGIN;

CREATE TABLE IF NOT EXISTS users (
    id UUID PRIMARY KEY,
    email VARCHAR(254) NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS sessions (
    token_hash BYTEA PRIMARY KEY,
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at TIMESTAMPTZ NOT NULL
);

CREATE INDEX IF NOT EXISTS sessions_user_id_idx ON sessions (user_id);
CREATE INDEX IF NOT EXISTS sessions_expires_at_idx ON sessions (expires_at);

ALTER TABLE audio
    ADD COLUMN IF NOT EXISTS transcription_status VARCHAR(20) NOT NULL DEFAULT 'pending'
        CHECK (transcription_status IN ('pending', 'done', 'failed')),
    ADD COLUMN IF NOT EXISTS transcript TEXT,
    ADD COLUMN IF NOT EXISTS transcription_error TEXT,
    ADD COLUMN IF NOT EXISTS stt_requested_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    ADD COLUMN IF NOT EXISTS user_id UUID REFERENCES users (id),
    ADD COLUMN IF NOT EXISTS size BIGINT CHECK (size >= 0);

CREATE INDEX IF NOT EXISTS audio_user_id_created_at_idx ON audio (user_id, created_at DESC, id DESC);

CREATE TABLE IF NOT EXISTS file_deletions (
    path VARCHAR(500) PRIMARY KEY,
    delete_after TIMESTAMPTZ NOT NULL
);

COMMIT;
