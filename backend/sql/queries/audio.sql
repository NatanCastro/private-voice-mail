-- name: InsertAudio :one
INSERT INTO Audio (id, name, extension, mime_type, path)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: GetAudioById :one
SELECT *
FROM Audio
WHERE id = $1;

-- name: ListAudios :many
SELECT *
FROM Audio
ORDER BY name;

-- name: UpdateAudioPath :exec
UPDATE Audio
SET path = $2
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

-- name: DeleteAudio :exec
DELETE FROM Audio
WHERE id = $1;
