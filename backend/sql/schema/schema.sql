-- The full schema, for new databases. To upgrade an existing one, run
-- ../upgrade.sql, and keep both files in sync.
CREATE EXTENSION IF NOT EXISTS "uuid-ossp";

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
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
