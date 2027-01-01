package database_test

import (
	"context"
	"strings"
	"testing"

	"github.com/NatanCastro/private-voice-mail/backend/internal/testdb"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const originalSchema = `
CREATE EXTENSION IF NOT EXISTS "uuid-ossp";
CREATE TABLE audio (
    id UUID PRIMARY KEY,
    name VARCHAR(255) NOT NULL,
    extension VARCHAR(50) NOT NULL,
    mime_type VARCHAR(100) NOT NULL,
    path VARCHAR(500) NOT NULL
);`

// What upgrade.sql did before there were accounts.
const transcriptColumns = `
ALTER TABLE audio
    ADD COLUMN transcription_status VARCHAR(20) NOT NULL DEFAULT 'pending'
        CHECK (transcription_status IN ('pending', 'done', 'failed')),
    ADD COLUMN transcript TEXT,
    ADD COLUMN transcription_error TEXT,
    ADD COLUMN stt_requested_at TIMESTAMPTZ,
    ADD COLUMN created_at TIMESTAMPTZ NOT NULL DEFAULT now();`

const oldAudio = `
INSERT INTO audio (id, name, extension, mime_type, path)
VALUES ('7f9c24e8-3b12-4fef-91e0-5a2d8c1b6f3a', 'a.mp3', 'mp3', 'audio/mpeg', 'http://localhost:8080/files/a.mp3');`

func exec(t *testing.T, pool *pgxpool.Pool, sql string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), sql); err != nil {
		t.Fatal(err)
	}
}

// describe lists the columns, constraints and indexes.
func describe(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	rows, err := pool.Query(context.Background(), `
		SELECT format('%s.%s %s %s %s %s %s', table_name, ordinal_position, column_name, data_type,
			character_maximum_length, is_nullable, column_default)
		FROM information_schema.columns WHERE table_schema = 'public'
		UNION ALL
		SELECT format('%s %s %s', conrelid::regclass, conname, pg_get_constraintdef(oid))
		FROM pg_constraint WHERE connamespace = 'public'::regnamespace
		UNION ALL
		SELECT indexdef FROM pg_indexes WHERE schemaname = 'public'
		ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(lines, "\n")
}

func TestUpgrade(t *testing.T) {
	want := describe(t, testdb.New(t))

	for name, before := range map[string]string{
		"from the original schema": originalSchema + oldAudio,
		"from the schema with transcripts": originalSchema + transcriptColumns + oldAudio +
			`UPDATE audio SET transcription_status = 'done', transcript = 'hello'`,
	} {
		t.Run(name, func(t *testing.T) {
			pool := testdb.NewEmpty(t)
			exec(t, pool, before)

			for range 2 {
				testdb.RunFile(t, pool, "upgrade.sql")
				if got := describe(t, pool); got != want {
					t.Errorf("expected the same as in schema.sql:\n%s\n\ngot:\n%s", want, got)
				}
			}

			var count int
			err := pool.QueryRow(context.Background(), `SELECT count(*) FROM audio
				WHERE name = 'a.mp3' AND user_id IS NULL AND size IS NULL
				  AND (transcript = 'hello') IS NOT DISTINCT FROM CASE transcription_status WHEN 'done' THEN true END`).Scan(&count)
			if err != nil || count != 1 {
				t.Errorf("the audio was not kept: %d, error: %v", count, err)
			}
		})
	}

	t.Run("from the current schema", func(t *testing.T) {
		pool := testdb.New(t)
		testdb.RunFile(t, pool, "upgrade.sql")
		if got := describe(t, pool); got != want {
			t.Errorf("expected no changes:\n%s\n\ngot:\n%s", want, got)
		}
	})
}
