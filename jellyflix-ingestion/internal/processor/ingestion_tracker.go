package processor

import (
	"log/slog"
	"path/filepath"

	"github.com/google/uuid"
	"github.com/jellyflix/jellyflix-ingestion/internal/store"
)

type ingestionTracker struct {
	jobID   string
	library *store.Library
	logger  *slog.Logger
}

func startIngestionTracker(library *store.Library, logger *slog.Logger, requestID, sourcePath string) *ingestionTracker {
	if library == nil {
		return nil
	}

	jobID := uuid.New().String()
	record := store.IngestionJobRecord{
		JobID:      jobID,
		RequestID:  requestID,
		SourcePath: sourcePath,
		SourceName: filepath.Base(sourcePath),
		Status:     "running",
	}

	if err := library.CreateIngestionJob(record); err != nil {
		logger.Warn("failed to create ingestion job", "error", err)
		return nil
	}

	return &ingestionTracker{
		jobID:   jobID,
		library: library,
		logger:  logger.With("ingestion_job_id", jobID),
	}
}

func (t *ingestionTracker) JobID() string {
	if t == nil {
		return ""
	}

	return t.jobID
}

func (t *ingestionTracker) SetParsed(detectedTitle, mediaType string) {
	if t == nil {
		return
	}

	if err := t.library.SetIngestionParsed(t.jobID, detectedTitle, mediaType); err != nil {
		t.logger.Warn("failed to persist parsed ingestion state", "error", err)
	}
}

func (t *ingestionTracker) SetMatch(tmdbID int, matchedTitle string) {
	if t == nil {
		return
	}

	if err := t.library.SetIngestionMatch(t.jobID, tmdbID, matchedTitle); err != nil {
		t.logger.Warn("failed to persist matched ingestion state", "error", err)
	}
}

func (t *ingestionTracker) SetOutput(itemID, destinationPath string) {
	if t == nil {
		return
	}

	if err := t.library.SetIngestionOutput(t.jobID, itemID, destinationPath); err != nil {
		t.logger.Warn("failed to persist output ingestion state", "error", err)
	}
}

func (t *ingestionTracker) Event(level, eventType, message string, payload interface{}) {
	if t == nil {
		return
	}

	if err := t.library.AppendIngestionEvent(t.jobID, level, eventType, message, payload); err != nil {
		t.logger.Warn("failed to persist ingestion event", "event_type", eventType, "error", err)
	}
}

func (t *ingestionTracker) Finish(status, failureReason string) {
	if t == nil {
		return
	}

	if err := t.library.FinalizeIngestionJob(t.jobID, status, failureReason); err != nil {
		t.logger.Warn("failed to finalize ingestion job", "status", status, "error", err)
	}
}
