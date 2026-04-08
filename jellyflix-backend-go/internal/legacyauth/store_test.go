package legacyauth

import (
	"context"
	"crypto/sha1"
	"crypto/sha512"
	"database/sql"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/pbkdf2"
	_ "modernc.org/sqlite"
)

func TestExtractTokenReadsCommonJellyfinSources(t *testing.T) {
	t.Parallel()

	req, err := http.NewRequest(http.MethodGet, "http://example.test/items?api_key=query-token", nil)
	if err != nil {
		t.Fatalf("create request: %v", err)
	}
	req.Header.Set("X-Emby-Token", "header-token")

	if got := ExtractToken(req); got != "query-token" {
		t.Fatalf("expected query token, got %q", got)
	}

	req.URL.RawQuery = ""
	if got := ExtractToken(req); got != "header-token" {
		t.Fatalf("expected header token, got %q", got)
	}

	req.Header.Del("X-Emby-Token")
	req.Header.Set("Authorization", `MediaBrowser Token="auth-token", Client="test"`)
	if got := ExtractToken(req); got != "auth-token" {
		t.Fatalf("expected authorization token, got %q", got)
	}
}

func TestAuthenticateTokenReturnsDevicePrincipalWithoutRequiringActiveFlag(t *testing.T) {
	t.Parallel()

	store := openTestStore(t)
	principal, err := store.AuthenticateToken(context.Background(), "device-token-inactive")
	if err != nil {
		t.Fatalf("authenticate token: %v", err)
	}
	if principal == nil {
		t.Fatal("expected principal, got nil")
	}
	if principal.Source != "device" {
		t.Fatalf("expected device principal, got %q", principal.Source)
	}
	if principal.Username != "luis" {
		t.Fatalf("expected username luis, got %q", principal.Username)
	}
}

func TestAuthenticateTokenPrefersNewestMatchingDeviceToken(t *testing.T) {
	t.Parallel()

	store := openTestStore(t)
	principal, err := store.AuthenticateToken(context.Background(), "device-token-shared")
	if err != nil {
		t.Fatalf("authenticate token: %v", err)
	}
	if principal == nil {
		t.Fatal("expected principal, got nil")
	}
	if principal.Username != "ana" {
		t.Fatalf("expected newest device owner ana, got %q", principal.Username)
	}
}

func TestAuthenticateTokenFallsBackToAPIKey(t *testing.T) {
	t.Parallel()

	store := openTestStore(t)
	principal, err := store.AuthenticateToken(context.Background(), "api-token")
	if err != nil {
		t.Fatalf("authenticate token: %v", err)
	}
	if principal == nil {
		t.Fatal("expected principal, got nil")
	}
	if principal.Source != "api_key" {
		t.Fatalf("expected api_key principal, got %q", principal.Source)
	}
	if principal.Username != "ops" {
		t.Fatalf("expected api key owner name ops, got %q", principal.Username)
	}
}

func openTestStore(t *testing.T) *Store {
	t.Helper()

	root := t.TempDir()
	dbPath := filepath.Join(root, "legacy-auth.db")

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open temp sqlite db: %v", err)
	}
	defer db.Close()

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
	AppName TEXT NOT NULL,
	AppVersion TEXT NOT NULL,
	DeviceName TEXT NOT NULL,
	DeviceId TEXT NOT NULL,
	IsActive INTEGER NOT NULL DEFAULT 1,
	DateCreated TEXT NOT NULL,
	DateModified TEXT NOT NULL,
	DateLastActivity TEXT NOT NULL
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
);
`
	if _, err := db.Exec(schema); err != nil {
		t.Fatalf("create schema: %v", err)
	}

	if _, err := db.Exec(
		`INSERT INTO Users (Id, Username, Password, EnableAutoLogin, LastLoginDate, LastActivityDate) VALUES 
		('user-1', 'luis', ?, 0, '2026-04-03 09:00:00', '2026-04-03 11:00:00'),
		('user-2', 'ana', '', 1, '', '2026-04-03 12:00:00')`,
		testPasswordHash("PBKDF2-SHA512", "secret-123", []byte("testsalt-1234567"), 210000),
	); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO Devices (UserId, AccessToken, AppName, AppVersion, DeviceName, DeviceId, IsActive, DateCreated, DateModified, DateLastActivity)
		VALUES ('user-1', 'device-token-active', 'Jellyfin Mobile', '1.0.0', 'Pixel', 'device-1', 1, '2026-04-03 09:00:00', '2026-04-03 09:00:00', '2026-04-03 09:00:00')`); err != nil {
		t.Fatalf("insert active device token: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO Devices (UserId, AccessToken, AppName, AppVersion, DeviceName, DeviceId, IsActive, DateCreated, DateModified, DateLastActivity)
		VALUES ('user-1', 'device-token-inactive', 'Jellyfin Mobile', '1.0.0', 'Pixel', 'device-2', 0, '2026-04-03 09:10:00', '2026-04-03 09:10:00', '2026-04-03 09:10:00')`); err != nil {
		t.Fatalf("insert inactive device token: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO Devices (UserId, AccessToken, AppName, AppVersion, DeviceName, DeviceId, IsActive, DateCreated, DateModified, DateLastActivity)
		VALUES ('user-1', 'device-token-shared', 'Jellyfin Mobile', '1.0.0', 'Pixel', 'device-3', 0, '2026-04-03 10:00:00', '2026-04-03 10:00:00', '2026-04-03 10:00:00')`); err != nil {
		t.Fatalf("insert old shared token: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO Devices (UserId, AccessToken, AppName, AppVersion, DeviceName, DeviceId, IsActive, DateCreated, DateModified, DateLastActivity)
		VALUES ('user-2', 'device-token-shared', 'Jellyfin Mobile', '1.0.0', 'Galaxy', 'device-4', 0, '2026-04-03 12:00:00', '2026-04-03 12:00:00', '2026-04-03 12:00:00')`); err != nil {
		t.Fatalf("insert newest shared token: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO ApiKeys (Name, AccessToken) VALUES ('ops', 'api-token')`); err != nil {
		t.Fatalf("insert api key: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO Permissions (Kind, UserId, Value) VALUES
		(7, 'user-1', 1),
		(15, 'user-1', 0),
		(1, 'user-2', 1)`); err != nil {
		t.Fatalf("insert permissions: %v", err)
	}

	store, err := Open(dbPath, "")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() {
		_ = store.Close()
		_ = os.Remove(dbPath)
	})

	return store
}

func TestListUsersReturnsSortedUsers(t *testing.T) {
	t.Parallel()

	store := openTestStore(t)
	users, err := store.ListUsers(context.Background())
	if err != nil {
		t.Fatalf("list users: %v", err)
	}
	if len(users) != 2 {
		t.Fatalf("expected 2 users, got %d", len(users))
	}
	if users[0].Username != "ana" || users[1].Username != "luis" {
		t.Fatalf("expected sorted users, got %+v", users)
	}
	if !users[1].Permissions[7] {
		t.Fatalf("expected luis to have media playback permission, got %+v", users[1].Permissions)
	}
	if users[1].AuthenticationProviderID == "" || users[1].PasswordResetProviderID == "" {
		t.Fatalf("expected provider ids to be loaded, got %+v", users[1])
	}
}

func TestAuthenticateUsernamePasswordAcceptsValidPassword(t *testing.T) {
	t.Parallel()

	store := openTestStore(t)
	user, err := store.AuthenticateUsernamePassword(context.Background(), "luis", "secret-123")
	if err != nil {
		t.Fatalf("authenticate username/password: %v", err)
	}
	if user == nil {
		t.Fatal("expected authenticated user, got nil")
	}
	if user.Username != "luis" {
		t.Fatalf("expected luis, got %q", user.Username)
	}
}

func TestAuthenticateUsernamePasswordRejectsWrongPassword(t *testing.T) {
	t.Parallel()

	store := openTestStore(t)
	user, err := store.AuthenticateUsernamePassword(context.Background(), "luis", "wrong-password")
	if err != nil {
		t.Fatalf("authenticate username/password: %v", err)
	}
	if user != nil {
		t.Fatalf("expected nil user, got %+v", user)
	}
}

func TestAuthenticateUsernamePasswordAcceptsPasswordlessUser(t *testing.T) {
	t.Parallel()

	store := openTestStore(t)
	user, err := store.AuthenticateUsernamePassword(context.Background(), "ana", "")
	if err != nil {
		t.Fatalf("authenticate username/password: %v", err)
	}
	if user == nil {
		t.Fatal("expected passwordless user authentication")
	}
	if user.Username != "ana" {
		t.Fatalf("expected ana, got %q", user.Username)
	}
}

func TestRegisterDeviceTokenUsesProductionRequiredColumns(t *testing.T) {
	t.Parallel()

	store := openTestStore(t)
	if err := store.RegisterDeviceToken(context.Background(), "user-1", "new-device-token", "iPhone 16", "device-5", "Jellyfin Mobile", "2.7.1"); err != nil {
		t.Fatalf("register device token: %v", err)
	}

	row := store.db.QueryRow(`SELECT AppName, AppVersion, DeviceName, DeviceId, DateCreated, DateModified, DateLastActivity FROM Devices WHERE AccessToken = ?`, "new-device-token")
	var (
		appName          string
		appVersion       string
		deviceName       string
		deviceID         string
		dateCreated      string
		dateModified     string
		dateLastActivity string
	)
	if err := row.Scan(&appName, &appVersion, &deviceName, &deviceID, &dateCreated, &dateModified, &dateLastActivity); err != nil {
		t.Fatalf("load registered device token: %v", err)
	}

	if appName != "Jellyfin Mobile" || appVersion != "2.7.1" {
		t.Fatalf("unexpected app metadata: %q %q", appName, appVersion)
	}
	if deviceName != "iPhone 16" || deviceID != "device-5" {
		t.Fatalf("unexpected device metadata: %q %q", deviceName, deviceID)
	}
	if dateCreated == "" || dateModified == "" || dateLastActivity == "" {
		t.Fatalf("expected device timestamps to be persisted, got created=%q modified=%q last=%q", dateCreated, dateModified, dateLastActivity)
	}
}

func TestExtractTokenReadsLegacyAuthorizationHeader(t *testing.T) {
	t.Parallel()

	req, err := http.NewRequest(http.MethodGet, "http://example.test/items", nil)
	if err != nil {
		t.Fatalf("create request: %v", err)
	}
	req.Header.Set("X-Emby-Authorization", `MediaBrowser Token="legacy-auth-token", Client="test"`)

	if got := ExtractToken(req); got != "legacy-auth-token" {
		t.Fatalf("expected legacy authorization token, got %q", got)
	}
}

func TestExtractTokenReadsAuthCookie(t *testing.T) {
	t.Parallel()

	req, err := http.NewRequest(http.MethodGet, "http://example.test/items", nil)
	if err != nil {
		t.Fatalf("create request: %v", err)
	}
	req.AddCookie(&http.Cookie{
		Name:  "jellyflix_auth",
		Value: "cookie-token",
	})

	if got := ExtractToken(req); got != "cookie-token" {
		t.Fatalf("expected auth cookie token, got %q", got)
	}
}

func TestExtractTokensReturnsOrderedDistinctCandidates(t *testing.T) {
	t.Parallel()

	req, err := http.NewRequest(http.MethodGet, "http://example.test/items?api_key=query-token", nil)
	if err != nil {
		t.Fatalf("create request: %v", err)
	}
	req.Header.Set("X-Emby-Token", "header-token")
	req.Header.Set("Authorization", `MediaBrowser Token="header-token", Client="test"`)
	req.AddCookie(&http.Cookie{
		Name:  "jellyflix_auth",
		Value: "cookie-token",
	})

	got := ExtractTokens(req)
	want := []string{"query-token", "header-token", "cookie-token"}
	if len(got) != len(want) {
		t.Fatalf("expected %d tokens, got %d: %#v", len(want), len(got), got)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("token[%d] = %q, want %q; full=%#v", index, got[index], want[index], got)
		}
	}
}

func testPasswordHash(algorithm, password string, salt []byte, iterations int) string {
	var hash []byte
	switch algorithm {
	case "PBKDF2-SHA512":
		hash = pbkdf2.Key([]byte(password), salt, iterations, 32, sha512.New)
	case "PBKDF2":
		hash = pbkdf2.Key([]byte(password), salt, iterations, 32, sha1.New)
	default:
		panic("unsupported test password hash algorithm")
	}

	return fmt.Sprintf(
		"$%s$iterations=%d$%s$%s",
		algorithm,
		iterations,
		strings.ToUpper(hex.EncodeToString(salt)),
		strings.ToUpper(hex.EncodeToString(hash)),
	)
}
