package librarydb

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func TestGetIngestionSummaryCountsStatusesAndLatestStart(t *testing.T) {
	t.Parallel()

	store := openTestLibraryStore(t)

	summary, err := store.GetIngestionSummary(context.Background())
	if err != nil {
		t.Fatalf("get ingestion summary: %v", err)
	}

	if got, want := summary.Running, 1; got != want {
		t.Fatalf("summary.Running = %d, want %d", got, want)
	}
	if got, want := summary.Completed, 2; got != want {
		t.Fatalf("summary.Completed = %d, want %d", got, want)
	}
	if got, want := summary.Failed, 1; got != want {
		t.Fatalf("summary.Failed = %d, want %d", got, want)
	}
	if got, want := summary.Preview, 1; got != want {
		t.Fatalf("summary.Preview = %d, want %d", got, want)
	}
	if got, want := summary.Total, 5; got != want {
		t.Fatalf("summary.Total = %d, want %d", got, want)
	}
	if got, want := summary.ApplyTotal, 4; got != want {
		t.Fatalf("summary.ApplyTotal = %d, want %d", got, want)
	}
	if got, want := summary.PreviewOnlyTotal, 1; got != want {
		t.Fatalf("summary.PreviewOnlyTotal = %d, want %d", got, want)
	}
	if got, want := summary.TerminalTotal, 4; got != want {
		t.Fatalf("summary.TerminalTotal = %d, want %d", got, want)
	}

	wantLatest := time.Date(2026, 4, 4, 4, 0, 0, 0, time.UTC)
	if summary.LatestStarted == nil || !summary.LatestStarted.Equal(wantLatest) {
		t.Fatalf("summary.LatestStarted = %#v, want %v", summary.LatestStarted, wantLatest)
	}
	wantLatestFinished := time.Date(2026, 4, 4, 3, 10, 0, 0, time.UTC)
	if summary.LatestFinished == nil || !summary.LatestFinished.Equal(wantLatestFinished) {
		t.Fatalf("summary.LatestFinished = %#v, want %v", summary.LatestFinished, wantLatestFinished)
	}
}

func TestListIngestionJobsAppliesFiltersAndPagination(t *testing.T) {
	t.Parallel()

	store := openTestLibraryStore(t)

	result, err := store.ListIngestionJobs(context.Background(), "completed", "series", "Elementary", 0, 10)
	if err != nil {
		t.Fatalf("list ingestion jobs: %v", err)
	}

	if got, want := result.TotalRecordCount, 2; got != want {
		t.Fatalf("result.TotalRecordCount = %d, want %d", got, want)
	}
	if got, want := len(result.Items), 2; got != want {
		t.Fatalf("len(result.Items) = %d, want %d", got, want)
	}
	if got, want := result.Items[0].JobID, "job-5"; got != want {
		t.Fatalf("result.Items[0].JobID = %q, want %q", got, want)
	}
	if got, want := result.Items[1].JobID, "job-4"; got != want {
		t.Fatalf("result.Items[1].JobID = %q, want %q", got, want)
	}

	paged, err := store.ListIngestionJobs(context.Background(), "", "", "", 1, 2)
	if err != nil {
		t.Fatalf("list paged ingestion jobs: %v", err)
	}

	if got, want := paged.TotalRecordCount, 5; got != want {
		t.Fatalf("paged.TotalRecordCount = %d, want %d", got, want)
	}
	if got, want := len(paged.Items), 2; got != want {
		t.Fatalf("len(paged.Items) = %d, want %d", got, want)
	}
	if got, want := paged.Items[0].JobID, "job-3"; got != want {
		t.Fatalf("paged.Items[0].JobID = %q, want %q", got, want)
	}
	if got, want := paged.Items[1].JobID, "job-5"; got != want {
		t.Fatalf("paged.Items[1].JobID = %q, want %q", got, want)
	}
}

func TestGetIngestionJobAndEventsReturnsJobDetailData(t *testing.T) {
	t.Parallel()

	store := openTestLibraryStore(t)

	job, err := store.GetIngestionJob(context.Background(), "job-3")
	if err != nil {
		t.Fatalf("get ingestion job: %v", err)
	}
	if job == nil {
		t.Fatal("expected ingestion job, got nil")
	}
	if got, want := job.Status, "failed"; got != want {
		t.Fatalf("job.Status = %q, want %q", got, want)
	}
	if job.ItemID == nil || *job.ItemID != "item-3" {
		t.Fatalf("job.ItemID = %#v, want item-3", job.ItemID)
	}

	events, err := store.ListIngestionJobEvents(context.Background(), "job-3", 10)
	if err != nil {
		t.Fatalf("list ingestion job events: %v", err)
	}
	if got, want := len(events), 2; got != want {
		t.Fatalf("len(events) = %d, want %d", got, want)
	}
	if got, want := events[0].EventType, "failed"; got != want {
		t.Fatalf("events[0].EventType = %q, want %q", got, want)
	}
	if events[0].PayloadJSON == nil || *events[0].PayloadJSON != `{"reason":"budget_exceeded"}` {
		t.Fatalf("events[0].PayloadJSON = %#v, want budget payload", events[0].PayloadJSON)
	}
}

func TestListIngestionFailureGroupsAggregatesByReason(t *testing.T) {
	t.Parallel()

	store := openTestLibraryStore(t)

	groups, err := store.ListIngestionFailureGroups(context.Background(), 10)
	if err != nil {
		t.Fatalf("list ingestion failure groups: %v", err)
	}
	if got, want := len(groups), 1; got != want {
		t.Fatalf("len(groups) = %d, want %d", got, want)
	}
	if got, want := groups[0].Reason, "budget exceeded"; got != want {
		t.Fatalf("groups[0].Reason = %q, want %q", got, want)
	}
	if got, want := groups[0].Count, 1; got != want {
		t.Fatalf("groups[0].Count = %d, want %d", got, want)
	}
	if groups[0].LatestJobID == nil || *groups[0].LatestJobID != "job-3" {
		t.Fatalf("groups[0].LatestJobID = %#v, want job-3", groups[0].LatestJobID)
	}
	if got, want := groups[0].LatestSource, "Anime Bad S01E03.mkv"; got != want {
		t.Fatalf("groups[0].LatestSource = %q, want %q", got, want)
	}
}

func openTestLibraryStore(t *testing.T) *Store {
	t.Helper()

	dbPath := filepath.Join(t.TempDir(), "library.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open temp sqlite db: %v", err)
	}

	schema := `
CREATE TABLE ingestion_jobs (
	job_id TEXT PRIMARY KEY,
	request_id TEXT NOT NULL DEFAULT '',
	source_path TEXT NOT NULL DEFAULT '',
	source_name TEXT NOT NULL DEFAULT '',
	detected_title TEXT NOT NULL DEFAULT '',
	matched_title TEXT NOT NULL DEFAULT '',
	media_type TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT '',
	tmdb_id INTEGER NULL,
	item_id TEXT NULL,
	destination_path TEXT NOT NULL DEFAULT '',
	failure_reason TEXT NOT NULL DEFAULT '',
	started_at TEXT NOT NULL DEFAULT '',
	finished_at TEXT NOT NULL DEFAULT ''
);
CREATE TABLE ingestion_job_events (
	id INTEGER PRIMARY KEY,
	job_id TEXT NOT NULL,
	level TEXT NOT NULL DEFAULT '',
	event_type TEXT NOT NULL DEFAULT '',
	message TEXT NOT NULL DEFAULT '',
	payload_json TEXT NULL,
	created_at TEXT NOT NULL DEFAULT ''
);`
	if _, err := db.Exec(schema); err != nil {
		t.Fatalf("create schema: %v", err)
	}

	if _, err := db.Exec(`
INSERT INTO ingestion_jobs (job_id, request_id, source_path, source_name, detected_title, matched_title, media_type, status, tmdb_id, item_id, destination_path, failure_reason, started_at, finished_at) VALUES
	('job-1', 'req-1', '/incoming/Movie One.mkv', 'Movie One.mkv', 'Movie One', 'Movie One', 'movie', 'preview', 1001, NULL, '', '', '2026-04-04 00:00:00', ''),
	('job-2', 'req-2', '/incoming/Show One S01E01.mkv', 'Show One S01E01.mkv', 'Show One', 'Show One', 'series', 'running', 1002, 'item-2', '/media/series/TV Shows/Show One/Season 01/Show One S01E01.mp4', '', '2026-04-04 04:00:00', ''),
	('job-3', 'req-3', '/incoming/Anime Bad S01E03.mkv', 'Anime Bad S01E03.mkv', 'Elementary', 'Elementary', 'series', 'failed', 1003, 'item-3', '/media/series/TV Shows/Elementary/Season 01/Elementary S01E03.mp4', 'budget exceeded', '2026-04-04 03:00:00', '2026-04-04 03:10:00'),
	('job-4', 'req-4', '/incoming/Elementary S01E04.mkv', 'Elementary S01E04.mkv', 'Elementary', 'Elementary', 'series', 'completed', 1004, 'item-4', '/media/series/TV Shows/Elementary/Season 01/Elementary S01E04.mp4', '', '2026-04-04 02:00:00', '2026-04-04 02:18:00'),
	('job-5', 'req-5', '/incoming/Elementary S01E05.mkv', 'Elementary S01E05.mkv', 'Elementary', 'Elementary', 'series', 'completed', 1005, 'item-5', '/media/series/TV Shows/Elementary/Season 01/Elementary S01E05.mp4', '', '2026-04-04 02:30:00', '2026-04-04 02:45:00');`); err != nil {
		t.Fatalf("insert ingestion jobs: %v", err)
	}

	if _, err := db.Exec(`
INSERT INTO ingestion_job_events (id, job_id, level, event_type, message, payload_json, created_at) VALUES
	(1, 'job-3', 'error', 'failed', 'delivery profile exceeded size budget', '{"reason":"budget_exceeded"}', '2026-04-04 03:10:00'),
	(2, 'job-3', 'info', 'start', 'starting transcode', NULL, '2026-04-04 03:00:00'),
	(3, 'job-5', 'info', 'completed', 'published item', NULL, '2026-04-04 02:45:00');`); err != nil {
		t.Fatalf("insert ingestion events: %v", err)
	}

	if err := db.Close(); err != nil {
		t.Fatalf("close temp sqlite db: %v", err)
	}

	store, err := Open(dbPath)
	if err != nil {
		t.Fatalf("open library store: %v", err)
	}

	t.Cleanup(func() {
		_ = store.Close()
	})

	return store
}
