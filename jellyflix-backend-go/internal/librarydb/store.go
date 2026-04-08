package librarydb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/jellyflix/jellyflix-backend-go/internal/models"
)

type Store struct {
	db    *sql.DB
	roots []string
}

type LibraryItemRecord struct {
	ItemID             string
	MediaType          string
	Title              string
	MediaPath          string
	NfoPath            string
	SegmentsPath       string
	DeliveryProfile    string
	Container          string
	VideoCodec         string
	AudioCodec         string
	AudioChannels      int
	VideoHeight        int
	DurationSeconds    float64
	FileSizeBytes      int64
	PublishStatus      string
	VerificationStatus string
}

type sidecarFile struct {
	Segments []sidecarSegment `json:"segments"`
}

type sidecarSegment struct {
	ID         string `json:"id"`
	Type       string `json:"type"`
	StartTicks int64  `json:"start_ticks"`
	EndTicks   int64  `json:"end_ticks"`
}

func Open(path string, allowedRoots ...string) (*Store, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro&_busy_timeout=5000")
	if err != nil {
		return nil, fmt.Errorf("open library db: %w", err)
	}

	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("ping library db: %w", err)
	}

	roots := make([]string, 0, len(allowedRoots))
	for _, root := range allowedRoots {
		root = strings.TrimSpace(root)
		if root == "" {
			continue
		}
		roots = append(roots, root)
	}

	return &Store{db: db, roots: roots}, nil
}

func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func (s *Store) LoadSegments(ctx context.Context, itemID string) ([]models.SegmentInfo, error) {
	segmentsPath, err := s.resolveSegmentsPath(ctx, itemID)
	if err != nil {
		return nil, err
	}
	if segmentsPath == "" {
		return []models.SegmentInfo{}, nil
	}

	safePath, err := s.resolveSafeSegmentsPath(segmentsPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []models.SegmentInfo{}, nil
		}
		return nil, fmt.Errorf("resolve segments sidecar %s: %w", segmentsPath, err)
	}

	data, err := os.ReadFile(safePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []models.SegmentInfo{}, nil
		}
		return nil, fmt.Errorf("read segments sidecar %s: %w", safePath, err)
	}

	var sidecar sidecarFile
	if err := json.Unmarshal(data, &sidecar); err != nil {
		return nil, fmt.Errorf("parse segments sidecar %s: %w", safePath, err)
	}

	result := make([]models.SegmentInfo, 0, len(sidecar.Segments))
	for _, segment := range sidecar.Segments {
		result = append(result, models.SegmentInfo{
			ID:         segment.ID,
			ItemID:     itemID,
			Type:       segment.Type,
			StartTicks: segment.StartTicks,
			EndTicks:   segment.EndTicks,
		})
	}

	return result, nil
}

func (s *Store) GetItemByID(ctx context.Context, itemID string) (*LibraryItemRecord, error) {
	var item LibraryItemRecord
	err := s.db.QueryRowContext(
		ctx,
		`SELECT
			item_id,
			media_type,
			title,
			media_path,
			nfo_path,
			segments_path,
			delivery_profile,
			container,
			video_codec,
			audio_codec,
			audio_channels,
			video_height,
			duration_seconds,
			file_size_bytes,
			publish_status,
			verification_status
		FROM library_items
		WHERE lower(item_id) = lower(?)
		LIMIT 1`,
		itemID,
	).Scan(
		&item.ItemID,
		&item.MediaType,
		&item.Title,
		&item.MediaPath,
		&item.NfoPath,
		&item.SegmentsPath,
		&item.DeliveryProfile,
		&item.Container,
		&item.VideoCodec,
		&item.AudioCodec,
		&item.AudioChannels,
		&item.VideoHeight,
		&item.DurationSeconds,
		&item.FileSizeBytes,
		&item.PublishStatus,
		&item.VerificationStatus,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("resolve library item %s: %w", itemID, err)
	}
	return &item, nil
}

func (s *Store) resolveSegmentsPath(ctx context.Context, itemID string) (string, error) {
	var path string
	err := s.db.QueryRowContext(
		ctx,
		`SELECT segments_path FROM library_items WHERE lower(item_id) = lower(?)`,
		itemID,
	).Scan(&path)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("resolve segments path for %s: %w", itemID, err)
	}
	return path, nil
}

func (s *Store) resolveSafeSegmentsPath(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", nil
	}

	cleanPath := filepath.Clean(path)
	if !filepath.IsAbs(cleanPath) {
		return "", fmt.Errorf("segments path must be absolute: %s", cleanPath)
	}
	if filepath.Ext(cleanPath) != ".json" || !strings.HasSuffix(strings.ToLower(filepath.Base(cleanPath)), "-segments.json") {
		return "", fmt.Errorf("segments path must point to a -segments.json sidecar: %s", cleanPath)
	}

	resolvedPath, err := filepath.EvalSymlinks(cleanPath)
	if err != nil {
		return "", err
	}
	resolvedPath = filepath.Clean(resolvedPath)
	if !filepath.IsAbs(resolvedPath) {
		return "", fmt.Errorf("segments path resolved to non-absolute path: %s", resolvedPath)
	}

	if len(s.roots) == 0 {
		return resolvedPath, nil
	}
	for _, root := range s.roots {
		if isPathWithinRoot(resolvedPath, root) {
			return resolvedPath, nil
		}
	}

	return "", fmt.Errorf("segments path is outside the configured media roots: %s", resolvedPath)
}

func isPathWithinRoot(path string, root string) bool {
	root = strings.TrimSpace(root)
	if root == "" {
		return false
	}

	cleanRoot := filepath.Clean(root)
	if !filepath.IsAbs(cleanRoot) {
		return false
	}

	resolvedRoot, err := filepath.EvalSymlinks(cleanRoot)
	if err == nil {
		cleanRoot = filepath.Clean(resolvedRoot)
	}

	relative, err := filepath.Rel(cleanRoot, path)
	if err != nil {
		return false
	}

	return relative == "." || (relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)))
}

func (s *Store) GetIngestionSummary(ctx context.Context) (*models.IngestionSummary, error) {
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT status, COUNT(*), MAX(started_at), MAX(finished_at)
		   FROM ingestion_jobs
		  GROUP BY status`,
	)
	if err != nil {
		return nil, fmt.Errorf("query ingestion summary: %w", err)
	}
	defer rows.Close()

	summary := &models.IngestionSummary{}
	for rows.Next() {
		var (
			status         string
			count          int
			latestStarted  sql.NullString
			latestFinished sql.NullString
		)
		if err := rows.Scan(&status, &count, &latestStarted, &latestFinished); err != nil {
			return nil, fmt.Errorf("scan ingestion summary row: %w", err)
		}

		summary.Total += count
		switch strings.ToLower(strings.TrimSpace(status)) {
		case "running":
			summary.Running = count
		case "completed":
			summary.Completed = count
		case "failed":
			summary.Failed = count
		case "preview":
			summary.Preview = count
		}

		if parsed := parseSQLiteTime(latestStarted.String); parsed != nil {
			if summary.LatestStarted == nil || parsed.After(*summary.LatestStarted) {
				summary.LatestStarted = parsed
			}
		}
		if parsed := parseSQLiteTime(latestFinished.String); parsed != nil {
			if summary.LatestFinished == nil || parsed.After(*summary.LatestFinished) {
				summary.LatestFinished = parsed
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate ingestion summary rows: %w", err)
	}

	summary.ApplyTotal = summary.Running + summary.Completed + summary.Failed
	summary.PreviewOnlyTotal = summary.Preview
	summary.TerminalTotal = summary.Completed + summary.Failed + summary.Preview

	return summary, nil
}

func (s *Store) GetIngestionMetrics(ctx context.Context) (*models.IngestionMetrics, error) {
	metrics := &models.IngestionMetrics{}

	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(CASE WHEN media_type='movie' THEN 1 ELSE 0 END),0), COALESCE(SUM(CASE WHEN media_type IN ('tv','anime') THEN 1 ELSE 0 END),0) FROM library_items`).Scan(&metrics.LibraryTotal, &metrics.LibraryMovies, &metrics.LibrarySeries); err != nil {
		return nil, fmt.Errorf("query library counts: %w", err)
	}

	rows, err := s.db.QueryContext(ctx, `SELECT status, COUNT(*) FROM ingestion_jobs WHERE started_at >= datetime('now','-24 hours') OR status='running' GROUP BY status`)
	if err != nil {
		return nil, fmt.Errorf("query ingestion job metrics: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var status string
		var count int
		if err := rows.Scan(&status, &count); err != nil {
			return nil, fmt.Errorf("scan ingestion job metric: %w", err)
		}
		switch strings.ToLower(strings.TrimSpace(status)) {
		case "running":
			metrics.JobsRunning = count
		case "completed":
			metrics.JobsCompleted24h = count
		case "failed":
			metrics.JobsFailed24h = count
		case "skipped":
			metrics.JobsSkipped24h = count
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate ingestion job metrics: %w", err)
	}

	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(CASE WHEN trim(segments_path) <> '' THEN 1 ELSE 0 END),0) FROM library_items`).Scan(&metrics.SegmentSidecars); err != nil {
		return nil, fmt.Errorf("query segment sidecars: %w", err)
	}
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(CASE WHEN segment_count > 0 THEN 1 ELSE 0 END),0) FROM file_scan_state`).Scan(&metrics.SegmentNonEmpty); err != nil {
		metrics.SegmentNonEmpty = 0
	}

	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM ingestion_job_events WHERE created_at >= datetime('now','-24 hours') AND event_type='ai_first_parse_failed'`).Scan(&metrics.AIParseFailures24h); err != nil {
		return nil, fmt.Errorf("query ai parse failures: %w", err)
	}
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM ingestion_job_events WHERE created_at >= datetime('now','-24 hours') AND event_type='ai_tmdb_retry_failed'`).Scan(&metrics.AITmdbRetryFailures24h); err != nil {
		return nil, fmt.Errorf("query ai retry failures: %w", err)
	}

	now := time.Now().UTC()
	metrics.UpdatedAt = &now
	return metrics, nil
}

func (s *Store) countSegmentsInSidecar(path string) (int, error) {
	safePath, err := s.resolveSafeSegmentsPath(path)
	if err != nil {
		return 0, err
	}
	data, err := os.ReadFile(safePath)
	if err != nil {
		return 0, err
	}
	var sidecar sidecarFile
	if err := json.Unmarshal(data, &sidecar); err != nil {
		return 0, err
	}
	return len(sidecar.Segments), nil
}

func (s *Store) ListIngestionFailureGroups(ctx context.Context, limit int) ([]models.IngestionFailureGroup, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}

	rows, err := s.db.QueryContext(
		ctx,
		`
		WITH failed_jobs AS (
			SELECT
				job_id,
				source_name,
				finished_at,
				CASE
					WHEN trim(failure_reason) = '' THEN 'unknown'
					ELSE lower(trim(failure_reason))
				END AS normalized_reason
			FROM ingestion_jobs
			WHERE status = 'failed'
		),
		grouped AS (
			SELECT
				normalized_reason,
				COUNT(*) AS failure_count,
				MAX(finished_at) AS latest_finished
			FROM failed_jobs
			GROUP BY normalized_reason
		)
		SELECT
			grouped.normalized_reason,
			grouped.failure_count,
			grouped.latest_finished,
			failed_jobs.job_id,
			failed_jobs.source_name
		FROM grouped
		LEFT JOIN failed_jobs
			ON failed_jobs.normalized_reason = grouped.normalized_reason
		   AND failed_jobs.finished_at = grouped.latest_finished
		ORDER BY grouped.failure_count DESC, grouped.latest_finished DESC
		LIMIT ?`,
		limit,
	)
	if err != nil {
		return nil, fmt.Errorf("query ingestion failure groups: %w", err)
	}
	defer rows.Close()

	result := make([]models.IngestionFailureGroup, 0, limit)
	for rows.Next() {
		var (
			group          models.IngestionFailureGroup
			latestFinished sql.NullString
			latestJobID    sql.NullString
			latestSource   sql.NullString
		)
		if err := rows.Scan(&group.Reason, &group.Count, &latestFinished, &latestJobID, &latestSource); err != nil {
			return nil, fmt.Errorf("scan ingestion failure group: %w", err)
		}

		if latestJobID.Valid && strings.TrimSpace(latestJobID.String) != "" {
			value := strings.TrimSpace(latestJobID.String)
			group.LatestJobID = &value
		}
		group.LatestSource = strings.TrimSpace(latestSource.String)
		group.LatestFinished = parseSQLiteTime(latestFinished.String)
		result = append(result, group)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate ingestion failure groups: %w", err)
	}

	return result, nil
}

func (s *Store) ListIngestionJobs(ctx context.Context, status string, mediaType string, search string, startIndex int, limit int) (models.QueryResult[models.IngestionJob], error) {
	var zero models.QueryResult[models.IngestionJob]

	if startIndex < 0 {
		startIndex = 0
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}

	where, args := buildIngestionJobsFilter(status, mediaType, search)
	countQuery := `SELECT COUNT(*) FROM ingestion_jobs`
	if len(where) > 0 {
		countQuery += " WHERE " + strings.Join(where, " AND ")
	}

	var total int
	if err := s.db.QueryRowContext(ctx, countQuery, args...).Scan(&total); err != nil {
		return zero, fmt.Errorf("count ingestion jobs: %w", err)
	}

	if total == 0 || startIndex >= total {
		return models.QueryResult[models.IngestionJob]{
			Items:            []models.IngestionJob{},
			TotalRecordCount: total,
		}, nil
	}

	items, err := s.queryIngestionJobs(ctx, where, args, startIndex, limit)
	if err != nil {
		return zero, err
	}

	return models.QueryResult[models.IngestionJob]{
		Items:            items,
		TotalRecordCount: total,
	}, nil
}

func (s *Store) GetIngestionJob(ctx context.Context, jobID string) (*models.IngestionJob, error) {
	jobID = strings.TrimSpace(jobID)
	if jobID == "" {
		return nil, nil
	}

	rows, err := s.db.QueryContext(
		ctx,
		`
		SELECT
			job_id,
			request_id,
			source_path,
			source_name,
			detected_title,
			matched_title,
			media_type,
			status,
			tmdb_id,
			item_id,
			destination_path,
			failure_reason,
			started_at,
			finished_at
		FROM ingestion_jobs
		WHERE job_id = ?
		LIMIT 1`,
		jobID,
	)
	if err != nil {
		return nil, fmt.Errorf("query ingestion job %s: %w", jobID, err)
	}
	defer rows.Close()

	items, err := scanIngestionJobs(rows)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, nil
	}

	return &items[0], nil
}

func buildIngestionJobsFilter(status string, mediaType string, search string) ([]string, []any) {
	args := []any{}
	where := []string{}

	if trimmed := strings.TrimSpace(status); trimmed != "" {
		where = append(where, "lower(status) = lower(?)")
		args = append(args, trimmed)
	}
	if trimmed := strings.TrimSpace(mediaType); trimmed != "" {
		where = append(where, "lower(media_type) = lower(?)")
		args = append(args, trimmed)
	}
	if trimmed := strings.TrimSpace(search); trimmed != "" {
		like := "%" + trimmed + "%"
		where = append(where, `(source_name LIKE ? OR source_path LIKE ? OR detected_title LIKE ? OR matched_title LIKE ? OR failure_reason LIKE ?)`)
		args = append(args, like, like, like, like, like)
	}

	return where, args
}

func (s *Store) queryIngestionJobs(ctx context.Context, where []string, args []any, startIndex int, limit int) ([]models.IngestionJob, error) {
	query := `
		SELECT
			job_id,
			request_id,
			source_path,
			source_name,
			detected_title,
			matched_title,
			media_type,
			status,
			tmdb_id,
			item_id,
			destination_path,
			failure_reason,
			started_at,
			finished_at
		FROM ingestion_jobs`
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " ORDER BY started_at DESC LIMIT ? OFFSET ?"

	queryArgs := append(append([]any{}, args...), limit, startIndex)
	rows, err := s.db.QueryContext(ctx, query, queryArgs...)
	if err != nil {
		return nil, fmt.Errorf("query ingestion jobs: %w", err)
	}
	defer rows.Close()

	return scanIngestionJobs(rows)
}

func scanIngestionJobs(rows *sql.Rows) ([]models.IngestionJob, error) {
	limit := 0
	if rows != nil {
		limit = 16
	}

	result := make([]models.IngestionJob, 0, limit)
	for rows.Next() {
		var (
			job        models.IngestionJob
			tmdbID     sql.NullInt64
			itemID     sql.NullString
			startedAt  sql.NullString
			finishedAt sql.NullString
		)
		if err := rows.Scan(
			&job.JobID,
			&job.RequestID,
			&job.SourcePath,
			&job.SourceName,
			&job.DetectedTitle,
			&job.MatchedTitle,
			&job.MediaType,
			&job.Status,
			&tmdbID,
			&itemID,
			&job.DestinationPath,
			&job.FailureReason,
			&startedAt,
			&finishedAt,
		); err != nil {
			return nil, fmt.Errorf("scan ingestion job: %w", err)
		}

		if tmdbID.Valid {
			value := int(tmdbID.Int64)
			job.TmdbID = &value
		}
		if itemID.Valid && strings.TrimSpace(itemID.String) != "" {
			value := strings.TrimSpace(itemID.String)
			job.ItemID = &value
		}
		job.StartedAt = parseSQLiteTime(startedAt.String)
		job.FinishedAt = parseSQLiteTime(finishedAt.String)
		result = append(result, job)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate ingestion jobs: %w", err)
	}

	return result, nil
}

func (s *Store) ListIngestionJobEvents(ctx context.Context, jobID string, limit int) ([]models.IngestionJobEvent, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}

	rows, err := s.db.QueryContext(
		ctx,
		`SELECT id, job_id, level, event_type, message, payload_json, created_at
		   FROM ingestion_job_events
		  WHERE job_id = ?
		  ORDER BY created_at DESC, id DESC
		  LIMIT ?`,
		jobID,
		limit,
	)
	if err != nil {
		return nil, fmt.Errorf("query ingestion job events: %w", err)
	}
	defer rows.Close()

	result := make([]models.IngestionJobEvent, 0, limit)
	for rows.Next() {
		var (
			event     models.IngestionJobEvent
			payload   sql.NullString
			createdAt sql.NullString
		)
		if err := rows.Scan(
			&event.ID,
			&event.JobID,
			&event.Level,
			&event.EventType,
			&event.Message,
			&payload,
			&createdAt,
		); err != nil {
			return nil, fmt.Errorf("scan ingestion job event: %w", err)
		}

		if payload.Valid && strings.TrimSpace(payload.String) != "" {
			value := payload.String
			event.PayloadJSON = &value
		}
		event.CreatedAt = parseSQLiteTime(createdAt.String)
		result = append(result, event)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate ingestion job events: %w", err)
	}

	return result, nil
}

func parseSQLiteTime(value string) *time.Time {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}

	layouts := []string{
		time.RFC3339Nano,
		"2006-01-02 15:04:05.9999999",
		"2006-01-02 15:04:05.999999",
		"2006-01-02 15:04:05",
	}
	for _, layout := range layouts {
		if parsed, err := time.Parse(layout, value); err == nil {
			utc := parsed.UTC()
			return &utc
		}
	}
	return nil
}
