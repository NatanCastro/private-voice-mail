-- name: InsertAudio :exec
INSERT INTO Audio (id, user_id, name, extension, mime_type, path, size)
VALUES (
    sqlc.arg(id), sqlc.arg(user_id)::uuid, sqlc.arg(name), sqlc.arg(extension),
    sqlc.arg(mime_type), sqlc.arg(path), sqlc.arg(size)::bigint
);

-- Like every query that answers a user, it takes the user_id, so that nobody
-- reaches an audio of someone else.
-- name: GetUserAudio :one
SELECT *
FROM Audio
WHERE id = $1 AND user_id = sqlc.arg(user_id)::uuid;

-- name: ListUserAudios :many
SELECT *
FROM Audio
WHERE user_id = sqlc.arg(user_id)::uuid
ORDER BY created_at DESC, id DESC
LIMIT $1 OFFSET $2;

-- Audios of unknown size don't count.
-- name: GetUserStorage :one
SELECT COALESCE(SUM(size), 0)::bigint
FROM Audio
WHERE user_id = sqlc.arg(user_id)::uuid;

-- Deletes the audio and schedules the deletion of its file at once, so the file
-- can't be forgotten. Returns no rows if the user has no such audio.
-- name: DeleteUserAudio :one
WITH deleted AS (
    DELETE FROM Audio
    WHERE id = $1 AND user_id = sqlc.arg(user_id)::uuid
    RETURNING path
)
INSERT INTO file_deletions (path, delete_after)
SELECT path, now() FROM deleted
ON CONFLICT (path) DO UPDATE SET delete_after = now()
RETURNING path;

-- name: ClaimAudios :execrows
UPDATE Audio
SET user_id = sqlc.arg(user_id)::uuid
WHERE user_id IS NULL;

-- Of any user: only for the transcription requests.
-- name: GetAudioPath :one
SELECT path
FROM Audio
WHERE id = $1;

-- name: MarkSttRequested :exec
UPDATE Audio
SET stt_requested_at = now()
WHERE id = $1;

-- Recent audios are left out: their upload may still be requesting the
-- transcription.
-- name: ListAudiosToRequestStt :many
SELECT id
FROM Audio
WHERE transcription_status = 'pending'
  AND stt_requested_at IS NULL
  AND created_at < now() - INTERVAL '1 minute'
ORDER BY created_at;

-- The first transcript is kept if the response is repeated.
-- name: SaveTranscript :execrows
UPDATE Audio
SET transcription_status = 'done',
    transcript = COALESCE(transcript, sqlc.arg(transcript)::text),
    transcription_error = NULL
WHERE id = $1;

-- Changes nothing if there is already a transcript, but still counts the row,
-- so that no rows always means an unknown audio.
-- name: SaveTranscriptionError :execrows
UPDATE Audio
SET transcription_status = CASE WHEN transcript IS NULL THEN 'failed' ELSE transcription_status END,
    transcription_error = CASE WHEN transcript IS NULL THEN sqlc.arg(transcription_error)::text END
WHERE id = $1;
