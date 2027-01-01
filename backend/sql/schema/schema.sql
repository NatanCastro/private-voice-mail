-- The full schema, for new databases. To upgrade an existing one, run
-- ../upgrade.sql, and keep both files in sync.
CREATE EXTENSION IF NOT EXISTS "uuid-ossp";

CREATE TABLE users (
    id UUID PRIMARY KEY,
    -- Always saved trimmed and in lower case
    email VARCHAR(254) NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE sessions (
    -- SHA-256 of the token in the cookie, which is saved nowhere
    token_hash BYTEA PRIMARY KEY,
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at TIMESTAMPTZ NOT NULL
);

CREATE INDEX sessions_user_id_idx ON sessions (user_id);
CREATE INDEX sessions_expires_at_idx ON sessions (expires_at);

CREATE TABLE audio (
    id UUID PRIMARY KEY,
    name VARCHAR(255) NOT NULL,
    extension VARCHAR(50) NOT NULL,
    mime_type VARCHAR(100) NOT NULL,
    path VARCHAR(500) NOT NULL,
    transcription_status VARCHAR(20) NOT NULL DEFAULT 'pending'
        CHECK (transcription_status IN ('pending', 'done', 'failed')),
    transcript TEXT,
    transcription_error TEXT,
    -- NULL until RabbitMQ confirms the transcription request
    stt_requested_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- NULL in audios saved before accounts existed, until they are claimed
    user_id UUID REFERENCES users (id),
    -- In bytes. NULL in audios saved before it was recorded
    size BIGINT CHECK (size >= 0)
);

CREATE INDEX audio_user_id_created_at_idx ON audio (user_id, created_at DESC, id DESC);

-- Files that may be in the file server without an audio, to be deleted from
-- it after delete_after: the ones of deleted audios, and the ones of uploads
-- that were not completed.
CREATE TABLE file_deletions (
    path VARCHAR(500) PRIMARY KEY,
    delete_after TIMESTAMPTZ NOT NULL
);
