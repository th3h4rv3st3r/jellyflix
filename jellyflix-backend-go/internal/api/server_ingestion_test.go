package api

import (
	"database/sql"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jellyflix/jellyflix-backend-go/internal/branding"
	"github.com/jellyflix/jellyflix-backend-go/internal/config"
	"github.com/jellyflix/jellyflix-backend-go/internal/legacyauth"
	"github.com/jellyflix/jellyflix-backend-go/internal/librarydb"
	_ "modernc.org/sqlite"
)

func TestHandleIngestionSummaryRequiresAdministrator(t *testing.T) {
	t.Parallel()

	server := newTestIngestionServer(t)
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/Ingestion/Summary", nil)
	request.Header.Set("X-Emby-Token", "member-device-token")

	server.Handler().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusForbidden {
		t.Fatalf("expected status 403, got %d", recorder.Code)
	}
}

func TestHandleIngestionSummaryAllowsAdministrator(t *testing.T) {
	t.Parallel()

	server := newTestIngestionServer(t)
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/Ingestion/Summary", nil)
	request.Header.Set("X-Emby-Token", "admin-device-token")

	server.Handler().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", recorder.Code)
	}
	if !strings.Contains(recorder.Body.String(), `"Running":1`) {
		t.Fatalf("expected running summary payload, got %s", recorder.Body.String())
	}
	if !strings.Contains(recorder.Body.String(), `"ApplyTotal":3`) {
		t.Fatalf("expected apply total in summary payload, got %s", recorder.Body.String())
	}
}

func TestHandleIngestionJobsAllowsAPIKey(t *testing.T) {
	t.Parallel()

	server := newTestIngestionServer(t)
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/Ingestion/Jobs?Status=running", nil)
	request.Header.Set("X-Emby-Token", "ops-api-token")

	server.Handler().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", recorder.Code)
	}
	if !strings.Contains(recorder.Body.String(), `"JobId":"job-running"`) {
		t.Fatalf("expected running job payload, got %s", recorder.Body.String())
	}
}

func TestHandleIngestionFailuresAllowsAdministrator(t *testing.T) {
	t.Parallel()

	server := newTestIngestionServer(t)
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/Ingestion/Failures", nil)
	request.Header.Set("X-Emby-Token", "admin-device-token")

	server.Handler().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", recorder.Code)
	}
	if !strings.Contains(recorder.Body.String(), `"Reason":"budget exceeded"`) {
		t.Fatalf("expected grouped failure reason, got %s", recorder.Body.String())
	}
}

func newTestIngestionServer(t *testing.T) *Server {
	t.Helper()

	root := t.TempDir()
	authStore := openTestIngestionAuthStore(t, filepath.Join(root, "legacy-auth.db"))
	libraryStore := openTestIngestionLibraryStore(t, filepath.Join(root, "library.db"))

	t.Cleanup(func() {
		_ = authStore.Close()
		_ = libraryStore.Close()
	})

	return New(
		config.Config{ServerID: "server-id", ServerName: "Rembrandt"},
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		&branding.Provider{},
		libraryStore,
		stubCatalogReader{},
		authStore,
		nil,
		nil,
		nil,
		nil,
	)
}

func openTestIngestionAuthStore(t *testing.T, dbPath string) *legacyauth.Store {
	t.Helper()

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open temp auth db: %v", err)
	}

	schema := `
CREATE TABLE Users (
	Id TEXT PRIMARY KEY,
	Username TEXT NOT NULL,
	AudioLanguagePreference TEXT NULL DEFAULT '',
	AuthenticationProviderId TEXT NOT NULL DEFAULT 'Jellyfin.Server.Implementations.Users.DefaultAuthenticationProvider',
	CastReceiverId TEXT NULL DEFAULT '',
	DisplayCollectionsView INTEGER NOT NULL DEFAULT 0,
	DisplayMissingEpisodes INTEGER NOT NULL DEFAULT 0,
	Password TEXT NULL DEFAULT '',
	EnableAutoLogin INTEGER NOT NULL DEFAULT 0,
	EnableLocalPassword INTEGER NOT NULL DEFAULT 0,
	EnableNextEpisodeAutoPlay INTEGER NOT NULL DEFAULT 1,
	EnableUserPreferenceAccess INTEGER NOT NULL DEFAULT 1,
	HidePlayedInLatest INTEGER NOT NULL DEFAULT 1,
	InvalidLoginAttemptCount INTEGER NOT NULL DEFAULT 0,
	LastLoginDate TEXT NULL DEFAULT '',
	LastActivityDate TEXT NULL DEFAULT '',
	LoginAttemptsBeforeLockout INTEGER NULL DEFAULT NULL,
	MaxActiveSessions INTEGER NOT NULL DEFAULT 0,
	MaxParentalRatingScore INTEGER NULL DEFAULT NULL,
	MaxParentalRatingSubScore INTEGER NULL DEFAULT NULL,
	PasswordResetProviderId TEXT NOT NULL DEFAULT 'Jellyfin.Server.Implementations.Users.DefaultPasswordResetProvider',
	PlayDefaultAudioTrack INTEGER NOT NULL DEFAULT 1,
	RememberAudioSelections INTEGER NOT NULL DEFAULT 1,
	RememberSubtitleSelections INTEGER NOT NULL DEFAULT 1,
	RemoteClientBitrateLimit INTEGER NULL DEFAULT NULL,
	SubtitleLanguagePreference TEXT NULL DEFAULT '',
	SubtitleMode INTEGER NOT NULL DEFAULT 0,
	SyncPlayAccess INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE Devices (
	Id INTEGER PRIMARY KEY,
	UserId TEXT NOT NULL,
	AccessToken TEXT NOT NULL,
	AppName TEXT NOT NULL DEFAULT '',
	AppVersion TEXT NOT NULL DEFAULT '',
	DeviceName TEXT NOT NULL DEFAULT '',
	DeviceId TEXT NOT NULL DEFAULT '',
	IsActive INTEGER NOT NULL DEFAULT 1,
	DateCreated TEXT NOT NULL DEFAULT '',
	DateModified TEXT NOT NULL DEFAULT '',
	DateLastActivity TEXT NOT NULL DEFAULT ''
);
CREATE TABLE ApiKeys (
	Id INTEGER PRIMARY KEY,
	DateCreated TEXT NOT NULL DEFAULT '',
	DateLastActivity TEXT NOT NULL DEFAULT '',
	Name TEXT NOT NULL,
	AccessToken TEXT NOT NULL
);
CREATE TABLE Permissions (
	Id INTEGER PRIMARY KEY,
	Kind INTEGER NOT NULL,
	UserId TEXT NULL,
	Value INTEGER NOT NULL DEFAULT 0
);`
	if _, err := db.Exec(schema); err != nil {
		t.Fatalf("create auth schema: %v", err)
	}

	if _, err := db.Exec(`
INSERT INTO Users (Id, Username) VALUES
	('user-admin', 'admin'),
	('user-member', 'member');
INSERT INTO Devices (UserId, AccessToken, AppName, DeviceName, DeviceId, DateLastActivity) VALUES
	('user-admin', 'admin-device-token', 'Swiftfin', 'iPhone', 'device-1', '2026-04-04 12:00:00'),
	('user-member', 'member-device-token', 'Swiftfin', 'iPhone', 'device-2', '2026-04-04 12:01:00');
INSERT INTO ApiKeys (Name, AccessToken) VALUES
	('ops', 'ops-api-token');
INSERT INTO Permissions (Kind, UserId, Value) VALUES
	(0, 'user-admin', 1),
	(0, 'user-member', 0);`); err != nil {
		t.Fatalf("seed auth db: %v", err)
	}

	if err := db.Close(); err != nil {
		t.Fatalf("close temp auth db: %v", err)
	}

	store, err := legacyauth.Open(dbPath, "")
	if err != nil {
		t.Fatalf("open auth store: %v", err)
	}

	return store
}

func openTestIngestionLibraryStore(t *testing.T, dbPath string) *librarydb.Store {
	t.Helper()

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open temp library db: %v", err)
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
		t.Fatalf("create library schema: %v", err)
	}

	if _, err := db.Exec(`
INSERT INTO ingestion_jobs (job_id, request_id, source_path, source_name, detected_title, matched_title, media_type, status, destination_path, started_at, finished_at) VALUES
	('job-running', 'req-1', '/incoming/Show.mkv', 'Show.mkv', 'Show', 'Show', 'series', 'running', '/media/series/TV Shows/Show/Season 01/Show S01E01.mp4', '2026-04-04 12:00:00', ''),
	('job-completed', 'req-2', '/incoming/Movie.mkv', 'Movie.mkv', 'Movie', 'Movie', 'movie', 'completed', '/media/movies/Movies/Movie (2026)/Movie.mp4', '2026-04-04 11:00:00', '2026-04-04 11:15:00'),
	('job-failed', 'req-3', '/incoming/Bad.mkv', 'Bad.mkv', 'Bad', 'Bad', 'series', 'failed', '', '2026-04-04 10:00:00', '2026-04-04 10:10:00');
UPDATE ingestion_jobs
   SET failure_reason = 'budget exceeded'
 WHERE job_id = 'job-failed';`); err != nil {
		t.Fatalf("seed library db: %v", err)
	}

	if err := db.Close(); err != nil {
		t.Fatalf("close temp library db: %v", err)
	}

	store, err := librarydb.Open(dbPath)
	if err != nil {
		t.Fatalf("open library store: %v", err)
	}

	return store
}
