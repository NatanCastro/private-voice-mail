-- name: ScheduleFileDeletion :exec
INSERT INTO file_deletions (path, delete_after)
VALUES ($1, now() + sqlc.arg(delay_seconds)::int * INTERVAL '1 second')
ON CONFLICT (path) DO UPDATE SET delete_after = EXCLUDED.delete_after;

-- name: RemoveFileDeletion :execrows
DELETE FROM file_deletions
WHERE path = $1;

-- name: ListDueFileDeletions :many
SELECT path
FROM file_deletions
WHERE delete_after <= now()
ORDER BY delete_after
LIMIT 100;
