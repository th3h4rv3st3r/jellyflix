package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

const (
	libraryDBBusyTimeoutMS = 15000
	libraryDBMaxAttempts   = 12
	libraryDBBaseDelay     = 100 * time.Millisecond
	libraryDBMaxDelay      = 750 * time.Millisecond
)

// LibraryItem represents a processed media item in the library index.
type LibraryItem struct {
	ItemID             string
	MediaType          string // "movie" or "tv"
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

// IngestionJobRecord tracks one append-only ingestion attempt.
type IngestionJobRecord struct {
	JobID           string
	RequestID       string
	SourcePath      string
	SourceName      string
	DetectedTitle   string
	MatchedTitle    string
	MediaType       string
	Status          string
	TmdbID          int
	ItemID          string
	DestinationPath string
	FailureReason   string
}

// ScanState caches file state for periodic repair scans.
type ScanState struct {
	Path            string
	SizeBytes       int64
	ModUnix         int64
	LastScannedAt   int64
	LastQueuedAt    int64
	HealthStatus    string
	CachedTitle     string
	CachedMediaType string
	AudioStreams    int
	SubtitleStreams int
	SegmentCount    int
	IssueFlags      string
}

type FailedJob struct {
	Path        string
	Queue       string
	Refresh     bool
	RetryCount  int
	NextRetryAt int64
	LastError   string
}

// Library manages the SQLite library.db that bridges Go ingestion → C# backend.
type Library struct {
	db *sql.DB
	mu sync.Mutex
}

// OpenLibrary opens or creates the library database.
func OpenLibrary(dbPath string) (*Library, error) {
	dir := filepath.Dir(dbPath)
	if err := os.MkdirAll(dir, 0o775); err != nil {
		return nil, fmt.Errorf("create db dir %s: %w", dir, err)
	}

	db, err := sql.Open("sqlite", dbPath+fmt.Sprintf("?_journal_mode=WAL&_busy_timeout=%d&_synchronous=NORMAL", libraryDBBusyTimeoutMS))
	if err != nil {
		return nil, fmt.Errorf("open library db: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)

	if err := migrate(db); err != nil {
		db.Close()
		return nil, err
	}

	return &Library{db: db}, nil
}

// Close closes the database.
func (l *Library) Close() error {
	return l.db.Close()
}

func migrate(db *sql.DB) error {
	schema := `
		CREATE TABLE IF NOT EXISTS library_items (
			item_id             TEXT PRIMARY KEY,
			media_type          TEXT NOT NULL,
			title               TEXT NOT NULL,
			media_path          TEXT NOT NULL UNIQUE,
			nfo_path            TEXT NOT NULL,
			segments_path       TEXT NOT NULL DEFAULT '',
			delivery_profile    TEXT NOT NULL DEFAULT '',
			container           TEXT NOT NULL DEFAULT '',
			video_codec         TEXT NOT NULL DEFAULT '',
			audio_codec         TEXT NOT NULL DEFAULT '',
			audio_channels      INTEGER NOT NULL DEFAULT 0,
			video_height        INTEGER NOT NULL DEFAULT 0,
			duration_seconds    REAL NOT NULL DEFAULT 0,
			file_size_bytes     INTEGER NOT NULL DEFAULT 0,
			publish_status      TEXT NOT NULL DEFAULT '',
			verification_status TEXT NOT NULL DEFAULT '',
			created_at          DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at          DATETIME DEFAULT CURRENT_TIMESTAMP
		);

		CREATE INDEX IF NOT EXISTS idx_library_items_media_path ON library_items(media_path);
		CREATE INDEX IF NOT EXISTS idx_library_items_media_type ON library_items(media_type);

		CREATE TABLE IF NOT EXISTS ingestion_jobs (
			job_id            TEXT PRIMARY KEY,
			request_id        TEXT NOT NULL,
			source_path       TEXT NOT NULL,
			source_name       TEXT NOT NULL DEFAULT '',
			detected_title    TEXT NOT NULL DEFAULT '',
			matched_title     TEXT NOT NULL DEFAULT '',
			media_type        TEXT NOT NULL DEFAULT '',
			status            TEXT NOT NULL,
			tmdb_id           INTEGER,
			item_id           TEXT,
			destination_path  TEXT NOT NULL DEFAULT '',
			failure_reason    TEXT NOT NULL DEFAULT '',
			started_at        DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			finished_at       DATETIME
		);

		CREATE INDEX IF NOT EXISTS idx_ingestion_jobs_started_at ON ingestion_jobs(started_at DESC);
		CREATE INDEX IF NOT EXISTS idx_ingestion_jobs_status ON ingestion_jobs(status, started_at DESC);
		CREATE INDEX IF NOT EXISTS idx_ingestion_jobs_media_type ON ingestion_jobs(media_type, started_at DESC);
		CREATE INDEX IF NOT EXISTS idx_ingestion_jobs_item_id ON ingestion_jobs(item_id, started_at DESC);

		CREATE TABLE IF NOT EXISTS ingestion_job_events (
			id           INTEGER PRIMARY KEY AUTOINCREMENT,
			job_id       TEXT NOT NULL,
			level        TEXT NOT NULL,
			event_type   TEXT NOT NULL,
			message      TEXT NOT NULL,
			payload_json TEXT NOT NULL DEFAULT '',
			created_at   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		);

		CREATE INDEX IF NOT EXISTS idx_ingestion_job_events_job_id ON ingestion_job_events(job_id, id);

		CREATE TABLE IF NOT EXISTS file_scan_state (
			path              TEXT PRIMARY KEY,
			size_bytes        INTEGER NOT NULL DEFAULT 0,
			mod_unix          INTEGER NOT NULL DEFAULT 0,
			last_scanned_at   INTEGER NOT NULL DEFAULT 0,
			last_queued_at    INTEGER NOT NULL DEFAULT 0,
			health_status     TEXT NOT NULL DEFAULT '',
			cached_title      TEXT NOT NULL DEFAULT '',
			cached_media_type TEXT NOT NULL DEFAULT '',
			audio_streams     INTEGER NOT NULL DEFAULT 0,
			subtitle_streams  INTEGER NOT NULL DEFAULT 0,
			segment_count     INTEGER NOT NULL DEFAULT 0,
			issue_flags       TEXT NOT NULL DEFAULT ''
		);

		CREATE TABLE IF NOT EXISTS failed_jobs (
			path          TEXT PRIMARY KEY,
			queue         TEXT NOT NULL DEFAULT '',
			refresh       INTEGER NOT NULL DEFAULT 0,
			retry_count   INTEGER NOT NULL DEFAULT 0,
			next_retry_at INTEGER NOT NULL DEFAULT 0,
			last_error    TEXT NOT NULL DEFAULT '',
			updated_at    INTEGER NOT NULL DEFAULT 0
		);
		`
	_, err := db.Exec(schema)
	if err != nil {
		return fmt.Errorf("migrate library db: %w", err)
	}

	extraColumns := map[string]string{
		"delivery_profile":    "TEXT NOT NULL DEFAULT ''",
		"container":           "TEXT NOT NULL DEFAULT ''",
		"video_codec":         "TEXT NOT NULL DEFAULT ''",
		"audio_codec":         "TEXT NOT NULL DEFAULT ''",
		"audio_channels":      "INTEGER NOT NULL DEFAULT 0",
		"video_height":        "INTEGER NOT NULL DEFAULT 0",
		"duration_seconds":    "REAL NOT NULL DEFAULT 0",
		"file_size_bytes":     "INTEGER NOT NULL DEFAULT 0",
		"publish_status":      "TEXT NOT NULL DEFAULT ''",
		"verification_status": "TEXT NOT NULL DEFAULT ''",
	}

	for column, definition := range extraColumns {
		if err := ensureColumn(db, "library_items", column, definition); err != nil {
			return err
		}
	}

	scanColumns := map[string]string{
		"health_status":     "TEXT NOT NULL DEFAULT ''",
		"cached_title":      "TEXT NOT NULL DEFAULT ''",
		"cached_media_type": "TEXT NOT NULL DEFAULT ''",
		"audio_streams":     "INTEGER NOT NULL DEFAULT 0",
		"subtitle_streams":  "INTEGER NOT NULL DEFAULT 0",
		"segment_count":     "INTEGER NOT NULL DEFAULT 0",
		"issue_flags":       "TEXT NOT NULL DEFAULT ''",
	}
	for column, definition := range scanColumns {
		if err := ensureColumn(db, "file_scan_state", column, definition); err != nil {
			return err
		}
	}

	return nil
}

// Upsert inserts or updates a library item.
func (l *Library) Upsert(item LibraryItem) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	query := `
		INSERT INTO library_items (
			item_id, media_type, title, media_path, nfo_path, segments_path,
			delivery_profile, container, video_codec, audio_codec, audio_channels,
			video_height, duration_seconds, file_size_bytes, publish_status, verification_status, updated_at
		)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(item_id) DO UPDATE SET
			media_type          = excluded.media_type,
			title               = excluded.title,
			media_path          = excluded.media_path,
			nfo_path            = excluded.nfo_path,
			segments_path       = excluded.segments_path,
			delivery_profile    = excluded.delivery_profile,
			container           = excluded.container,
			video_codec         = excluded.video_codec,
			audio_codec         = excluded.audio_codec,
			audio_channels      = excluded.audio_channels,
			video_height        = excluded.video_height,
			duration_seconds    = excluded.duration_seconds,
			file_size_bytes     = excluded.file_size_bytes,
			publish_status      = excluded.publish_status,
			verification_status = excluded.verification_status,
			updated_at          = CURRENT_TIMESTAMP
	`
	_, err := l.execWithRetry(
		query,
		item.ItemID,
		item.MediaType,
		item.Title,
		item.MediaPath,
		item.NfoPath,
		item.SegmentsPath,
		item.DeliveryProfile,
		item.Container,
		item.VideoCodec,
		item.AudioCodec,
		item.AudioChannels,
		item.VideoHeight,
		item.DurationSeconds,
		item.FileSizeBytes,
		item.PublishStatus,
		item.VerificationStatus,
	)
	if err != nil {
		return fmt.Errorf("upsert library item %s: %w", item.ItemID, err)
	}
	return nil
}

// CreateIngestionJob inserts a new ingestion job record.
func (l *Library) CreateIngestionJob(job IngestionJobRecord) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	query := `
		INSERT INTO ingestion_jobs (
			job_id, request_id, source_path, source_name, detected_title, matched_title,
			media_type, status, tmdb_id, item_id, destination_path, failure_reason
		)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`

	var tmdbID interface{}
	if job.TmdbID > 0 {
		tmdbID = job.TmdbID
	}

	_, err := l.execWithRetry(query,
		job.JobID,
		job.RequestID,
		job.SourcePath,
		job.SourceName,
		job.DetectedTitle,
		job.MatchedTitle,
		job.MediaType,
		job.Status,
		tmdbID,
		nullIfEmpty(job.ItemID),
		job.DestinationPath,
		job.FailureReason,
	)
	if err != nil {
		return fmt.Errorf("create ingestion job %s: %w", job.JobID, err)
	}

	return nil
}

// SetIngestionParsed updates the parser-derived fields for a job.
func (l *Library) SetIngestionParsed(jobID, detectedTitle, mediaType string) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	query := `
		UPDATE ingestion_jobs
		SET detected_title = CASE
				WHEN ? <> '' THEN ?
				ELSE detected_title
			END,
			media_type = CASE
				WHEN ? <> '' THEN ?
				ELSE media_type
			END
		WHERE job_id = ?
	`

	_, err := l.execWithRetry(query, detectedTitle, detectedTitle, mediaType, mediaType, jobID)
	if err != nil {
		return fmt.Errorf("set parsed ingestion job %s: %w", jobID, err)
	}

	return nil
}

// SetIngestionMatch records the selected TMDB match for a job.
func (l *Library) SetIngestionMatch(jobID string, tmdbID int, matchedTitle string) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	query := `
		UPDATE ingestion_jobs
		SET tmdb_id = ?,
			matched_title = CASE
				WHEN ? <> '' THEN ?
				ELSE matched_title
			END
		WHERE job_id = ?
	`

	_, err := l.execWithRetry(query, tmdbID, matchedTitle, matchedTitle, jobID)
	if err != nil {
		return fmt.Errorf("set matched ingestion job %s: %w", jobID, err)
	}

	return nil
}

// SetIngestionOutput records the library item and destination produced by a job.
func (l *Library) SetIngestionOutput(jobID, itemID, destinationPath string) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	query := `
		UPDATE ingestion_jobs
		SET item_id = ?,
			destination_path = CASE
				WHEN ? <> '' THEN ?
				ELSE destination_path
			END
		WHERE job_id = ?
	`

	_, err := l.execWithRetry(query, nullIfEmpty(itemID), destinationPath, destinationPath, jobID)
	if err != nil {
		return fmt.Errorf("set output ingestion job %s: %w", jobID, err)
	}

	return nil
}

// FinalizeIngestionJob marks the terminal status of a job.
func (l *Library) FinalizeIngestionJob(jobID, status, failureReason string) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	query := `
		UPDATE ingestion_jobs
		SET status = ?,
			failure_reason = ?,
			finished_at = CURRENT_TIMESTAMP
		WHERE job_id = ?
	`

	_, err := l.execWithRetry(query, status, failureReason, jobID)
	if err != nil {
		return fmt.Errorf("finalize ingestion job %s: %w", jobID, err)
	}

	return nil
}

func (l *Library) InterruptRunningJobs(reason string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	_, err := l.execWithRetry(`UPDATE ingestion_jobs SET status='interrupted', failure_reason=?, finished_at=CURRENT_TIMESTAMP WHERE status='running'`, reason)
	if err != nil {
		return fmt.Errorf("interrupt running ingestion jobs: %w", err)
	}
	return nil
}

// AppendIngestionEvent persists a structured event for a job.
func (l *Library) AppendIngestionEvent(jobID, level, eventType, message string, payload interface{}) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	payloadJSON := ""
	if payload != nil {
		buf, err := json.Marshal(payload)
		if err != nil {
			return fmt.Errorf("marshal ingestion event payload for %s: %w", jobID, err)
		}
		payloadJSON = string(buf)
	}

	query := `
		INSERT INTO ingestion_job_events (job_id, level, event_type, message, payload_json)
		VALUES (?, ?, ?, ?, ?)
	`

	_, err := l.execWithRetry(query, jobID, level, eventType, message, payloadJSON)
	if err != nil {
		return fmt.Errorf("append ingestion event for %s: %w", jobID, err)
	}

	return nil
}

// GetByID retrieves a library item by its UUID.
func (l *Library) GetByID(itemID string) (*LibraryItem, error) {
	var item LibraryItem
	err := l.queryRowWithRetry(
		`SELECT item_id, media_type, title, media_path, nfo_path, segments_path,
		        delivery_profile, container, video_codec, audio_codec, audio_channels,
		        video_height, duration_seconds, file_size_bytes, publish_status, verification_status
		 FROM library_items WHERE item_id = ?`,
		[]interface{}{itemID},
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

	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get library item %s: %w", itemID, err)
	}
	return &item, nil
}

// GetByMediaPath retrieves a library item by its media file path.
func (l *Library) GetByMediaPath(mediaPath string) (*LibraryItem, error) {
	var item LibraryItem
	err := l.queryRowWithRetry(
		`SELECT item_id, media_type, title, media_path, nfo_path, segments_path,
		        delivery_profile, container, video_codec, audio_codec, audio_channels,
		        video_height, duration_seconds, file_size_bytes, publish_status, verification_status
		 FROM library_items WHERE media_path = ?`,
		[]interface{}{mediaPath},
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

	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get library item by path %s: %w", mediaPath, err)
	}
	return &item, nil
}

// Count returns the total number of items in the library.
func (l *Library) Count() (int, error) {
	var count int
	err := l.queryRowWithRetry(`SELECT COUNT(*) FROM library_items`, nil, &count)
	return count, err
}

// DeleteByMediaPath removes a library item by its media file path.
func (l *Library) DeleteByMediaPath(mediaPath string) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	_, err := l.execWithRetry(
		`DELETE FROM library_items WHERE media_path = ?`,
		mediaPath,
	)
	if err != nil {
		return fmt.Errorf("delete library item by path %s: %w", mediaPath, err)
	}
	return nil
}

func (l *Library) GetScanState(path string) (*ScanState, error) {
	var state ScanState
	err := l.queryRowWithRetry(`SELECT path, size_bytes, mod_unix, last_scanned_at, last_queued_at, health_status, cached_title, cached_media_type, audio_streams, subtitle_streams, segment_count, issue_flags FROM file_scan_state WHERE path = ?`, []interface{}{path}, &state.Path, &state.SizeBytes, &state.ModUnix, &state.LastScannedAt, &state.LastQueuedAt, &state.HealthStatus, &state.CachedTitle, &state.CachedMediaType, &state.AudioStreams, &state.SubtitleStreams, &state.SegmentCount, &state.IssueFlags)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get scan state %s: %w", path, err)
	}
	return &state, nil
}

func (l *Library) UpsertScanState(state ScanState) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	_, err := l.execWithRetry(`INSERT INTO file_scan_state(path, size_bytes, mod_unix, last_scanned_at, last_queued_at, health_status, cached_title, cached_media_type, audio_streams, subtitle_streams, segment_count, issue_flags) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT(path) DO UPDATE SET size_bytes=excluded.size_bytes, mod_unix=excluded.mod_unix, last_scanned_at=excluded.last_scanned_at, last_queued_at=excluded.last_queued_at, health_status=excluded.health_status, cached_title=excluded.cached_title, cached_media_type=excluded.cached_media_type, audio_streams=excluded.audio_streams, subtitle_streams=excluded.subtitle_streams, segment_count=excluded.segment_count, issue_flags=excluded.issue_flags`, state.Path, state.SizeBytes, state.ModUnix, state.LastScannedAt, state.LastQueuedAt, state.HealthStatus, state.CachedTitle, state.CachedMediaType, state.AudioStreams, state.SubtitleStreams, state.SegmentCount, state.IssueFlags)
	if err != nil {
		return fmt.Errorf("upsert scan state %s: %w", state.Path, err)
	}
	return nil
}

func (l *Library) UpsertFailedJob(job FailedJob) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	_, err := l.execWithRetry(`INSERT INTO failed_jobs(path, queue, refresh, retry_count, next_retry_at, last_error, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT(path) DO UPDATE SET queue=excluded.queue, refresh=excluded.refresh, retry_count=excluded.retry_count, next_retry_at=excluded.next_retry_at, last_error=excluded.last_error, updated_at=excluded.updated_at`, job.Path, job.Queue, boolToInt(job.Refresh), job.RetryCount, job.NextRetryAt, job.LastError, time.Now().Unix())
	if err != nil {
		return fmt.Errorf("upsert failed job %s: %w", job.Path, err)
	}
	return nil
}

func (l *Library) DeleteFailedJob(path string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	_, err := l.execWithRetry(`DELETE FROM failed_jobs WHERE path = ?`, path)
	if err != nil {
		return fmt.Errorf("delete failed job %s: %w", path, err)
	}
	return nil
}

func (l *Library) ListDueFailedJobs(nowUnix int64, limit int) ([]FailedJob, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := l.db.Query(`SELECT path, queue, refresh, retry_count, next_retry_at, last_error FROM failed_jobs WHERE next_retry_at <= ? ORDER BY next_retry_at ASC LIMIT ?`, nowUnix, limit)
	if err != nil {
		return nil, fmt.Errorf("list due failed jobs: %w", err)
	}
	defer rows.Close()
	jobs := make([]FailedJob, 0, limit)
	for rows.Next() {
		var job FailedJob
		var refreshInt int
		if err := rows.Scan(&job.Path, &job.Queue, &refreshInt, &job.RetryCount, &job.NextRetryAt, &job.LastError); err != nil {
			return nil, fmt.Errorf("scan due failed job: %w", err)
		}
		job.Refresh = refreshInt == 1
		jobs = append(jobs, job)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate due failed jobs: %w", err)
	}
	return jobs, nil
}

// PruneMissing scans all library items and deletes those whose media_path
// no longer exists on disk. Returns the number of removed items.
func (l *Library) PruneMissing() (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	rows, err := l.db.Query(`SELECT item_id, media_path FROM library_items`)
	if err != nil {
		return 0, fmt.Errorf("query library items for prune: %w", err)
	}
	defer rows.Close()

	type item struct {
		id   string
		path string
	}
	var missing []item

	for rows.Next() {
		var id, path string
		if err := rows.Scan(&id, &path); err != nil {
			return 0, fmt.Errorf("scan library item for prune: %w", err)
		}
		if _, statErr := os.Stat(path); statErr != nil {
			missing = append(missing, item{id: id, path: path})
		}
	}
	if err := rows.Err(); err != nil {
		return 0, fmt.Errorf("iterate library items for prune: %w", err)
	}

	removed := 0
	for _, m := range missing {
		_, execErr := l.db.Exec(`DELETE FROM library_items WHERE item_id = ?`, m.id)
		if execErr != nil {
			return removed, fmt.Errorf("delete orphaned item %s (%s): %w", m.id, m.path, execErr)
		}
		removed++
	}
	return removed, nil
}

func (l *Library) execWithRetry(query string, args ...interface{}) (sql.Result, error) {
	var result sql.Result
	err := l.withRetry(func() error {
		var execErr error
		result, execErr = l.db.Exec(query, args...)
		return execErr
	})
	return result, err
}

func (l *Library) queryRowWithRetry(query string, args []interface{}, dest ...interface{}) error {
	return l.withRetry(func() error {
		return l.db.QueryRow(query, args...).Scan(dest...)
	})
}

func (l *Library) withRetry(fn func() error) error {
	var lastErr error
	for attempt := 1; attempt <= libraryDBMaxAttempts; attempt++ {
		if err := fn(); err != nil {
			lastErr = err
			if !isSQLiteBusyError(err) || attempt == libraryDBMaxAttempts {
				return err
			}
			time.Sleep(libraryRetryDelay(attempt))
			continue
		}
		return nil
	}
	return lastErr
}

func boolToInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func libraryRetryDelay(attempt int) time.Duration {
	if attempt <= 0 {
		return libraryDBBaseDelay
	}

	delay := time.Duration(math.Min(float64(libraryDBBaseDelay)*math.Pow(1.6, float64(attempt-1)), float64(libraryDBMaxDelay)))
	if delay < libraryDBBaseDelay {
		return libraryDBBaseDelay
	}
	return delay
}

func isSQLiteBusyError(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToUpper(err.Error())
	return strings.Contains(message, "SQLITE_BUSY") || strings.Contains(message, "DATABASE IS LOCKED")
}

func nullIfEmpty(value string) interface{} {
	if value == "" {
		return nil
	}

	return value
}

func ensureColumn(db *sql.DB, table, column, definition string) error {
	rows, err := db.Query(fmt.Sprintf("PRAGMA table_info(%s)", table))
	if err != nil {
		return fmt.Errorf("inspect %s columns: %w", table, err)
	}
	defer rows.Close()

	for rows.Next() {
		var cid int
		var name string
		var columnType string
		var notNull int
		var defaultValue sql.NullString
		var primaryKey int
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			return fmt.Errorf("scan %s columns: %w", table, err)
		}
		if name == column {
			return nil
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate %s columns: %w", table, err)
	}

	if _, err := db.Exec(fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", table, column, definition)); err != nil {
		return fmt.Errorf("add %s.%s column: %w", table, column, err)
	}

	return nil
}
