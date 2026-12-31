-- Brings an existing database to the current schema/schema.sql, keeping its
-- data. It can be run any number of times.
--
-- Audios saved before this upgrade become pending, so the API requests their
-- transcription.
ALTER TABLE audio
    ADD COLUMN IF NOT EXISTS transcription_status VARCHAR(20) NOT NULL DEFAULT 'pending'
        CHECK (transcription_status IN ('pending', 'done', 'failed')),
    ADD COLUMN IF NOT EXISTS transcript TEXT,
    ADD COLUMN IF NOT EXISTS transcription_error TEXT,
    ADD COLUMN IF NOT EXISTS stt_requested_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS created_at TIMESTAMPTZ NOT NULL DEFAULT now();
