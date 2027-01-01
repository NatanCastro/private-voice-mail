package audio

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/NatanCastro/private-voice-mail/backend/internal/database"
)

const (
	deletionInterval = 30 * time.Second
	// Much longer than an upload to the file server and its insertion in the
	// database can take, because of their timeouts
	unfinishedUploadDelay = 10 * time.Minute
	// So that a file that can't be deleted doesn't keep the others waiting
	deletionRetryDelay = 5 * time.Minute
)

func (as *AudioService) scheduleFileDeletion(ctx context.Context, path string, delay time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, databaseTimeout)
	defer cancel()
	return as.DatabaseQueries.ScheduleFileDeletion(ctx, database.ScheduleFileDeletionParams{
		Path:         path,
		DelaySeconds: int32(delay.Seconds()),
	})
}

// deleteFile deletes a file whose deletion is already scheduled. If it fails,
// it is tried again later.
func (as *AudioService) deleteFile(ctx context.Context, path string) error {
	if err := as.FileService.Delete(ctx, path); err != nil {
		slog.Error("Could not delete the file, trying again later", slog.String("path", path), slog.String("error", err.Error()))
		if err := as.scheduleFileDeletion(ctx, path, deletionRetryDelay); err != nil {
			slog.Error("Could not postpone the deletion of the file", slog.String("path", path), slog.String("error", err.Error()))
		}
		return err
	}

	ctx, cancel := context.WithTimeout(ctx, databaseTimeout)
	defer cancel()
	if _, err := as.DatabaseQueries.RemoveFileDeletion(ctx, path); err != nil {
		// Harmless: deleting it again succeeds
		slog.Error("File deleted, but could not save that it was", slog.String("path", path), slog.String("error", err.Error()))
		return err
	}
	return nil
}

// DeletePendingFiles deletes, now and periodically until ctx is canceled, the
// files left by failed deletions and by uploads that were not completed.
func (as *AudioService) DeletePendingFiles(ctx context.Context) {
	ticker := time.NewTicker(deletionInterval)
	defer ticker.Stop()

	for {
		if err := as.deletePendingFiles(ctx); err != nil && ctx.Err() == nil {
			slog.Error("Could not delete the pending files, trying again later", slog.String("error", err.Error()))
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// deletePendingFiles stops at the first error, since the file server is
// probably unavailable. That file is postponed, so the next call gets past it.
func (as *AudioService) deletePendingFiles(ctx context.Context) error {
	listCtx, cancel := context.WithTimeout(ctx, databaseTimeout)
	defer cancel()
	paths, err := as.DatabaseQueries.ListDueFileDeletions(listCtx)
	if err != nil {
		return fmt.Errorf("Could not list the files to delete: %w", err)
	}

	for _, path := range paths {
		if err := as.deleteFile(ctx, path); err != nil {
			return err
		}
		slog.Info("Pending file deleted", slog.String("path", path))
	}
	return nil
}
