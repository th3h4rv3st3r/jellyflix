package authstore

import (
	"context"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha512"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"math"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jellyflix/jellyflix-backend-go/internal/sqliteutil"
	"golang.org/x/crypto/pbkdf2"
)

// Principal represents an authenticated session.
type Principal struct {
	UserID    string
	Username  string
	Token     string
	Source    string
	SessionID string
	DeviceID  string
	Device    string
	Client    string
	Version   string
}

// UserRecord mirrors the Jellyfin user model with all configuration fields.
type UserRecord struct {
	ID                         string
	Username                   string
	PasswordHash               string
	HasPassword                bool
	EnableAutoLogin            bool
	LastLoginDate              *time.Time
	LastActivityDate           *time.Time
	AudioLanguagePreference    *string
	AuthenticationProviderID   string
	CastReceiverID             *string
	DisplayCollectionsView     bool
	DisplayMissingEpisodes     bool
	EnableLocalPassword        bool
	EnableNextEpisodeAutoPlay  bool
	EnableUserPreferenceAccess bool
	HidePlayedInLatest         bool
	InvalidLoginAttemptCount   int
	LoginAttemptsBeforeLockout *int
	MaxActiveSessions          int
	MaxParentalRatingScore     *int
	MaxParentalRatingSubScore  *int
	PasswordResetProviderID    string
	PlayDefaultAudioTrack      bool
	RememberAudioSelections    bool
	RememberSubtitleSelections bool
	RemoteClientBitrateLimit   *int
	SubtitleLanguagePreference *string
	SubtitleMode               int
	SyncPlayAccess             int
	Permissions                map[int]bool
}

type UserProfileUpdate struct {
	Username string
}

type UserConfigurationUpdate struct {
	AudioLanguagePreference    *string
	DisplayCollectionsView     bool
	DisplayMissingEpisodes     bool
	EnableLocalPassword        bool
	EnableNextEpisodeAutoPlay  bool
	HidePlayedInLatest         bool
	PlayDefaultAudioTrack      bool
	RememberAudioSelections    bool
	RememberSubtitleSelections bool
	SubtitleLanguagePreference *string
	SubtitleMode               int
}

type ProfileImageRecord struct {
	Path         string
	LastModified *time.Time
	ETag         string
}

// Store is a self-contained authentication database.
type Store struct {
	path string
	db   *sql.DB
}

const (
	adminPermissionKind    = 0
	passwordHashAlgorithm  = "PBKDF2-SHA512"
	passwordHashIterations = 210000
	passwordHashOutputLen  = 32

	writeDBMaxAttempts = 12
	writeDBBaseDelay   = 100 * time.Millisecond
	writeDBMaxDelay    = 750 * time.Millisecond
	writeDBBusyTimeout = 15000
)

var (
	ErrDuplicateUsername       = errors.New("duplicate username")
	ErrPasswordInvalid         = errors.New("current password is invalid")
	ErrCurrentPasswordInvalid  = ErrPasswordInvalid
	ErrNewPasswordRequired     = errors.New("new password is required")
	ErrDeleteLastAdministrator = errors.New("cannot delete the last administrator")
	ErrUnsupportedProfileImage = errors.New("unsupported profile image type")
)

// Open creates or opens the auth database.
// If path is empty, returns nil (no error) so the caller can handle gracefully.
func Open(path string) (*Store, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, nil
	}

	db, err := sqliteutil.Open(path, sqliteutil.OpenOptions{
		BusyTimeoutMS: writeDBBusyTimeout,
		JournalMode:   "WAL",
		Synchronous:   "NORMAL",
		MaxOpenConns:  1,
		MaxIdleConns:  1,
	})
	if err != nil {
		return nil, fmt.Errorf("open auth db: %w", err)
	}

	s := &Store{path: path, db: db}
	if err := s.initSchema(); err != nil {
		db.Close()
		return nil, fmt.Errorf("init auth schema: %w", err)
	}

	return s, nil
}

func (s *Store) initSchema() error {
	schema := `
	CREATE TABLE IF NOT EXISTS users (
		id              TEXT PRIMARY KEY,
		username        TEXT NOT NULL UNIQUE,
		password        TEXT NOT NULL DEFAULT '',
		enable_auto_login INTEGER NOT NULL DEFAULT 0,
		last_login_date TEXT,
		last_activity_date TEXT,
		audio_language_pref TEXT,
		auth_provider_id   TEXT NOT NULL DEFAULT '',
		cast_receiver_id   TEXT,
		display_collections_view INTEGER NOT NULL DEFAULT 0,
		display_missing_episodes INTEGER NOT NULL DEFAULT 0,
		enable_local_password    INTEGER NOT NULL DEFAULT 0,
		enable_next_episode_autoplay INTEGER NOT NULL DEFAULT 0,
		enable_user_preference_access INTEGER NOT NULL DEFAULT 0,
		hide_played_in_latest    INTEGER NOT NULL DEFAULT 0,
		invalid_login_attempt_count INTEGER NOT NULL DEFAULT 0,
		login_attempts_before_lockout INTEGER,
		max_active_sessions      INTEGER NOT NULL DEFAULT 0,
		max_parental_rating_score INTEGER,
		max_parental_rating_sub_score INTEGER,
		password_reset_provider_id TEXT NOT NULL DEFAULT '',
		play_default_audio_track INTEGER NOT NULL DEFAULT 0,
		remember_audio_selections INTEGER NOT NULL DEFAULT 0,
		remember_subtitle_selections INTEGER NOT NULL DEFAULT 0,
		remote_client_bitrate_limit INTEGER,
		subtitle_language_pref   TEXT,
		subtitle_mode            INTEGER NOT NULL DEFAULT 0,
		sync_play_access         INTEGER NOT NULL DEFAULT 0,
		row_version              INTEGER NOT NULL DEFAULT 1
	);

	CREATE TABLE IF NOT EXISTS devices (
		id              INTEGER PRIMARY KEY AUTOINCREMENT,
		user_id         TEXT NOT NULL REFERENCES users(id),
		access_token    TEXT NOT NULL,
		device_id       TEXT NOT NULL DEFAULT '',
		device_name     TEXT NOT NULL DEFAULT '',
		app_name        TEXT NOT NULL DEFAULT '',
		app_version     TEXT NOT NULL DEFAULT '',
		is_active       INTEGER NOT NULL DEFAULT 1,
		date_created    TEXT NOT NULL,
		date_modified   TEXT NOT NULL,
		date_last_activity TEXT NOT NULL
	);
	CREATE INDEX IF NOT EXISTS idx_devices_token ON devices(access_token);

	CREATE TABLE IF NOT EXISTS api_keys (
		id            INTEGER PRIMARY KEY AUTOINCREMENT,
		name          TEXT NOT NULL,
		access_token  TEXT NOT NULL UNIQUE
	);

	CREATE TABLE IF NOT EXISTS permissions (
		user_id TEXT NOT NULL REFERENCES users(id),
		kind    INTEGER NOT NULL,
		value   INTEGER NOT NULL DEFAULT 0,
		PRIMARY KEY (user_id, kind)
	);
	`
	_, err := s.db.Exec(schema)
	return err
}

func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// DBPath returns the path to the auth database.
func (s *Store) DBPath() string {
	if s == nil {
		return ""
	}
	return s.path
}

// ---- Authentication ----

func (s *Store) AuthenticateUsernamePassword(ctx context.Context, username, password string) (*UserRecord, error) {
	user, err := s.GetUserByUsername(ctx, username)
	if err != nil || user == nil {
		return user, err
	}
	if user.PasswordHash == "" {
		if strings.TrimSpace(password) == "" {
			return user, nil
		}
		return nil, nil
	}
	ok, err := verifyPasswordHash(user.PasswordHash, password)
	if err != nil {
		return nil, fmt.Errorf("verify password hash for %s: %w", user.Username, err)
	}
	if !ok {
		return nil, nil
	}
	return user, nil
}

func (s *Store) AuthenticateToken(ctx context.Context, token string) (*Principal, error) {
	token = strings.TrimSpace(token)
	if s == nil || s.db == nil || token == "" {
		return nil, nil
	}

	if p, err := lookupDeviceToken(ctx, s.db, token); err != nil {
		return nil, err
	} else if p != nil {
		return p, nil
	}
	if p, err := lookupAPIKey(ctx, s.db, token); err != nil {
		return nil, err
	} else if p != nil {
		return p, nil
	}
	return nil, nil
}

func (s *Store) RegisterDeviceToken(ctx context.Context, userID, token, deviceName, deviceID, appName, appVersion string) error {
	if s == nil || s.db == nil {
		return errors.New("auth store is not available")
	}
	now := time.Now().UTC().Format("2006-01-02 15:04:05")
	_, err := s.execWithRetry(ctx,
		`INSERT INTO devices (user_id, access_token, device_name, device_id, app_name, app_version, is_active, date_created, date_modified, date_last_activity)
		 VALUES (?, ?, ?, ?, ?, ?, 1, ?, ?, ?)`,
		userID, token, deviceName, deviceID, appName, appVersion, now, now, now,
	)
	if err != nil {
		return fmt.Errorf("register device token: %w", err)
	}
	return nil
}

// ---- User Queries ----

func (s *Store) ListUsers(ctx context.Context) ([]UserRecord, error) {
	if s == nil || s.db == nil {
		return nil, nil
	}
	rows, err := s.db.QueryContext(ctx, `SELECT
		id, username, COALESCE(password,''), enable_auto_login,
		last_login_date, last_activity_date, audio_language_pref,
		COALESCE(auth_provider_id,''), cast_receiver_id,
		display_collections_view, display_missing_episodes,
		enable_local_password, enable_next_episode_autoplay,
		enable_user_preference_access, hide_played_in_latest,
		invalid_login_attempt_count, login_attempts_before_lockout,
		max_active_sessions, max_parental_rating_score,
		max_parental_rating_sub_score,
		COALESCE(password_reset_provider_id,''),
		play_default_audio_track, remember_audio_selections,
		remember_subtitle_selections, remote_client_bitrate_limit,
		subtitle_language_pref, subtitle_mode, sync_play_access
		FROM users ORDER BY username`)
	if err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}
	defer rows.Close()

	users := make([]UserRecord, 0, 16)
	for rows.Next() {
		u, err := scanUserRow(rows)
		if err != nil {
			return nil, err
		}
		users = append(users, u)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate users: %w", err)
	}
	if err := hydratePermissions(ctx, s.db, users); err != nil {
		return nil, err
	}
	return users, nil
}

func (s *Store) GetUserByID(ctx context.Context, userID string) (*UserRecord, error) {
	userID = strings.TrimSpace(userID)
	if s == nil || s.db == nil || userID == "" {
		return nil, nil
	}
	row := s.db.QueryRowContext(ctx, `SELECT
		id, username, COALESCE(password,''), enable_auto_login,
		last_login_date, last_activity_date, audio_language_pref,
		COALESCE(auth_provider_id,''), cast_receiver_id,
		display_collections_view, display_missing_episodes,
		enable_local_password, enable_next_episode_autoplay,
		enable_user_preference_access, hide_played_in_latest,
		invalid_login_attempt_count, login_attempts_before_lockout,
		max_active_sessions, max_parental_rating_score,
		max_parental_rating_sub_score,
		COALESCE(password_reset_provider_id,''),
		play_default_audio_track, remember_audio_selections,
		remember_subtitle_selections, remote_client_bitrate_limit,
		subtitle_language_pref, subtitle_mode, sync_play_access
		FROM users WHERE id = ? LIMIT 1`, userID)

	u, err := scanUserRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	users := []UserRecord{u}
	if err := hydratePermissions(ctx, s.db, users); err != nil {
		return nil, err
	}
	return &users[0], nil
}

func (s *Store) GetUserByUsername(ctx context.Context, username string) (*UserRecord, error) {
	username = strings.TrimSpace(username)
	if s == nil || s.db == nil || username == "" {
		return nil, nil
	}
	row := s.db.QueryRowContext(ctx, `SELECT
		id, username, COALESCE(password,''), enable_auto_login,
		last_login_date, last_activity_date, audio_language_pref,
		COALESCE(auth_provider_id,''), cast_receiver_id,
		display_collections_view, display_missing_episodes,
		enable_local_password, enable_next_episode_autoplay,
		enable_user_preference_access, hide_played_in_latest,
		invalid_login_attempt_count, login_attempts_before_lockout,
		max_active_sessions, max_parental_rating_score,
		max_parental_rating_sub_score,
		COALESCE(password_reset_provider_id,''),
		play_default_audio_track, remember_audio_selections,
		remember_subtitle_selections, remote_client_bitrate_limit,
		subtitle_language_pref, subtitle_mode, sync_play_access
		FROM users WHERE lower(username) = lower(?) LIMIT 1`, username)

	u, err := scanUserRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	users := []UserRecord{u}
	if err := hydratePermissions(ctx, s.db, users); err != nil {
		return nil, err
	}
	return &users[0], nil
}

func (s *Store) CountAdministrators(ctx context.Context) (int, error) {
	if s == nil || s.db == nil {
		return 0, nil
	}
	var count int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM permissions WHERE kind = ? AND value = 1`,
		adminPermissionKind,
	).Scan(&count); err != nil {
		return 0, fmt.Errorf("count administrators: %w", err)
	}
	return count, nil
}

// ---- User Management ----

func (s *Store) UpdateUserProfile(ctx context.Context, userID string, update UserProfileUpdate) (*UserRecord, error) {
	userID = strings.TrimSpace(userID)
	username := strings.TrimSpace(update.Username)
	if s == nil || s.db == nil || userID == "" || username == "" {
		return nil, nil
	}

	_, err := s.execWithRetry(ctx,
		`UPDATE users SET username = ?, last_activity_date = ?, row_version = row_version + 1 WHERE id = ?`,
		username, time.Now().UTC().Format(time.RFC3339Nano), userID,
	)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return nil, fmt.Errorf("%w: %q", ErrDuplicateUsername, username)
		}
		return nil, err
	}
	return s.GetUserByID(ctx, userID)
}

func (s *Store) CreateUser(ctx context.Context, username, password string, isAdministrator bool) (*UserRecord, error) {
	username = strings.TrimSpace(username)
	password = strings.TrimSpace(password)
	if s == nil || s.db == nil || username == "" {
		return nil, nil
	}
	if password == "" {
		return nil, ErrNewPasswordRequired
	}

	encoded, err := encodePasswordHash(password)
	if err != nil {
		return nil, err
	}

	userID := strings.ToUpper(uuid.NewString())
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err = s.execWithRetry(ctx,
		`INSERT INTO users (
			id, username, password, enable_auto_login, last_login_date, last_activity_date,
			auth_provider_id, display_collections_view, display_missing_episodes,
			enable_local_password, enable_next_episode_autoplay, enable_user_preference_access,
			hide_played_in_latest, invalid_login_attempt_count, max_active_sessions,
			password_reset_provider_id, play_default_audio_track, remember_audio_selections,
			remember_subtitle_selections, subtitle_mode, sync_play_access, row_version
		) VALUES (?, ?, ?, 0, NULL, ?, '', 1, 0, 1, 1, 1, 0, 0, 0, '', 0, 1, 1, 0, 0, 1)`,
		userID, username, encoded, now,
	)
	if err != nil {
		if strings.Contains(strings.ToUpper(err.Error()), "UNIQUE") {
			return nil, fmt.Errorf("%w: %q", ErrDuplicateUsername, username)
		}
		return nil, err
	}

	if isAdministrator {
		if _, err := s.execWithRetry(ctx,
			`INSERT OR REPLACE INTO permissions (user_id, kind, value) VALUES (?, ?, 1)`,
			userID, adminPermissionKind,
		); err != nil {
			return nil, err
		}
	}

	return s.GetUserByID(ctx, userID)
}

func (s *Store) UpdateUserConfiguration(ctx context.Context, userID string, update UserConfigurationUpdate) (*UserRecord, error) {
	userID = strings.TrimSpace(userID)
	if s == nil || s.db == nil || userID == "" {
		return nil, nil
	}

	_, err := s.execWithRetry(ctx,
		`UPDATE users SET
			audio_language_pref = ?,
			display_collections_view = ?,
			display_missing_episodes = ?,
			enable_local_password = ?,
			enable_next_episode_autoplay = ?,
			hide_played_in_latest = ?,
			play_default_audio_track = ?,
			remember_audio_selections = ?,
			remember_subtitle_selections = ?,
			subtitle_language_pref = ?,
			subtitle_mode = ?,
			last_activity_date = ?,
			row_version = row_version + 1
		 WHERE id = ?`,
		nullableStringValue(update.AudioLanguagePreference),
		boolToInt(update.DisplayCollectionsView),
		boolToInt(update.DisplayMissingEpisodes),
		boolToInt(update.EnableLocalPassword),
		boolToInt(update.EnableNextEpisodeAutoPlay),
		boolToInt(update.HidePlayedInLatest),
		boolToInt(update.PlayDefaultAudioTrack),
		boolToInt(update.RememberAudioSelections),
		boolToInt(update.RememberSubtitleSelections),
		nullableStringValue(update.SubtitleLanguagePreference),
		update.SubtitleMode,
		time.Now().UTC().Format(time.RFC3339Nano),
		userID,
	)
	if err != nil {
		return nil, err
	}
	return s.GetUserByID(ctx, userID)
}

func (s *Store) ChangePassword(ctx context.Context, userID, currentPassword, newPassword string, requireCurrent bool) error {
	userID = strings.TrimSpace(userID)
	if s == nil || s.db == nil || userID == "" {
		return nil
	}
	if strings.TrimSpace(newPassword) == "" {
		return ErrNewPasswordRequired
	}

	user, err := s.GetUserByID(ctx, userID)
	if err != nil {
		return err
	}
	if user == nil {
		return nil
	}
	if requireCurrent && strings.TrimSpace(user.PasswordHash) != "" {
		ok, err := verifyPasswordHash(user.PasswordHash, currentPassword)
		if err != nil {
			return fmt.Errorf("verify current password: %w", err)
		}
		if !ok {
			return ErrPasswordInvalid
		}
	}

	encoded, err := encodePasswordHash(newPassword)
	if err != nil {
		return err
	}
	_, err = s.execWithRetry(ctx,
		`UPDATE users SET password = ?, invalid_login_attempt_count = 0, last_activity_date = ?, row_version = row_version + 1 WHERE id = ?`,
		encoded, time.Now().UTC().Format(time.RFC3339Nano), userID,
	)
	return err
}

func (s *Store) DeleteUser(ctx context.Context, userID string) error {
	userID = strings.TrimSpace(userID)
	if s == nil || s.db == nil || userID == "" {
		return nil
	}

	user, err := s.GetUserByID(ctx, userID)
	if err != nil {
		return err
	}
	if user == nil {
		return nil
	}
	if user.Permissions != nil && user.Permissions[adminPermissionKind] {
		adminCount, err := s.CountAdministrators(ctx)
		if err != nil {
			return err
		}
		if adminCount <= 1 {
			return ErrDeleteLastAdministrator
		}
	}

	_, err = s.execWithRetry(ctx, `DELETE FROM users WHERE id = ?`, userID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	return nil
}

func (s *Store) GetProfileImage(ctx context.Context, userID string) (*ProfileImageRecord, error) {
	userID = strings.TrimSpace(userID)
	if s == nil || s.db == nil || userID == "" {
		return nil, nil
	}
	base := strings.TrimSpace(filepath.Dir(s.path))
	if base == "" {
		return nil, nil
	}
	dir := filepath.Join(base, "user-images", strings.ToLower(strings.ReplaceAll(userID, " ", "-")))
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		info, err := os.Stat(path)
		if err != nil {
			continue
		}
		modified := info.ModTime().UTC()
		return &ProfileImageRecord{Path: path, LastModified: &modified, ETag: buildProfileImageTag(info)}, nil
	}
	return nil, nil
}

func (s *Store) UpsertProfileImage(ctx context.Context, userID, filename, contentType string, data []byte) (*ProfileImageRecord, error) {
	userID = strings.TrimSpace(userID)
	if s == nil || s.db == nil || userID == "" {
		return nil, nil
	}
	ext, err := resolveImageExtension(filename, contentType)
	if err != nil {
		return nil, err
	}
	base := strings.TrimSpace(filepath.Dir(s.path))
	if base == "" {
		return nil, nil
	}
	dir := filepath.Join(base, "user-images", strings.ToLower(strings.ReplaceAll(userID, " ", "-")))
	if err := os.MkdirAll(dir, 0o775); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "primary"+ext)
	if err := os.WriteFile(path, data, 0o664); err != nil {
		return nil, err
	}
	if err := removeOtherProfileImages(dir, filepath.Base(path)); err != nil {
		return nil, err
	}
	return s.GetProfileImage(ctx, userID)
}

func (s *Store) DeleteProfileImage(ctx context.Context, userID string) error {
	image, err := s.GetProfileImage(ctx, userID)
	if err != nil || image == nil {
		return err
	}
	if err := os.Remove(image.Path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// ---- Helpers ----

func (s *Store) execWithRetry(ctx context.Context, query string, args ...interface{}) (sql.Result, error) {
	var lastErr error
	for attempt := 1; attempt <= writeDBMaxAttempts; attempt++ {
		result, err := s.db.ExecContext(ctx, query, args...)
		if err == nil {
			return result, nil
		}
		lastErr = err
		if !isSQLiteBusy(err) || attempt == writeDBMaxAttempts {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(writeRetryDelay(attempt)):
		}
	}
	return nil, lastErr
}

func isSQLiteBusy(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToUpper(err.Error())
	return strings.Contains(msg, "SQLITE_BUSY") || strings.Contains(msg, "DATABASE IS LOCKED")
}

func writeRetryDelay(attempt int) time.Duration {
	if attempt <= 0 {
		return writeDBBaseDelay
	}
	delay := time.Duration(math.Min(float64(writeDBBaseDelay)*math.Pow(1.6, float64(attempt-1)), float64(writeDBMaxDelay)))
	if delay < writeDBBaseDelay {
		return writeDBBaseDelay
	}
	return delay
}

func lookupDeviceToken(ctx context.Context, db *sql.DB, token string) (*Principal, error) {
	row := db.QueryRowContext(ctx,
		`SELECT d.user_id, COALESCE(u.username,''), d.access_token,
		        COALESCE(d.device_id,''), COALESCE(d.device_name,''),
		        COALESCE(d.app_name,''), COALESCE(d.app_version,'')
		 FROM devices d
		 LEFT JOIN users u ON u.id = d.user_id
		 WHERE d.access_token = ?
		 ORDER BY d.date_last_activity DESC, d.id DESC
		 LIMIT 1`, token)

	var p Principal
	if err := row.Scan(&p.UserID, &p.Username, &p.Token, &p.DeviceID, &p.Device, &p.Client, &p.Version); errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	} else if err != nil {
		return nil, fmt.Errorf("lookup device token: %w", err)
	}
	p.Source = "device"
	return &p, nil
}

func lookupAPIKey(ctx context.Context, db *sql.DB, token string) (*Principal, error) {
	row := db.QueryRowContext(ctx, `SELECT name, access_token FROM api_keys WHERE access_token = ? LIMIT 1`, token)
	var name, accessToken string
	if err := row.Scan(&name, &accessToken); errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	} else if err != nil {
		return nil, fmt.Errorf("lookup api key: %w", err)
	}
	return &Principal{Username: name, Token: accessToken, Source: "api_key"}, nil
}

// ---- Password helpers (same as legacyauth, pure Go) ----

type parsedHash struct {
	Algorithm  string
	Iterations int
	Salt       []byte
	Hash       []byte
}

func verifyPasswordHash(raw, password string) (bool, error) {
	p, err := parseHash(raw)
	if err != nil {
		return false, err
	}
	var factory func() hash.Hash
	switch p.Algorithm {
	case "PBKDF2":
		factory = sha1.New
	case "PBKDF2-SHA512":
		factory = sha512.New
	default:
		return false, fmt.Errorf("unsupported algorithm %q", p.Algorithm)
	}
	derived := pbkdf2.Key([]byte(password), p.Salt, p.Iterations, len(p.Hash), factory)
	return subtle.ConstantTimeCompare(derived, p.Hash) == 1, nil
}

func parseHash(raw string) (*parsedHash, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || !strings.HasPrefix(raw, "$") {
		return nil, errors.New("invalid password hash format")
	}
	segs := strings.Split(raw[1:], "$")
	if len(segs) < 3 || len(segs) > 4 {
		return nil, fmt.Errorf("unexpected segment count %d", len(segs))
	}
	r := &parsedHash{Algorithm: strings.TrimSpace(segs[0])}
	saltIdx := 1
	if strings.Contains(segs[1], "=") {
		for _, param := range strings.Split(segs[1], ",") {
			k, v, ok := strings.Cut(strings.TrimSpace(param), "=")
			if ok && strings.EqualFold(strings.TrimSpace(k), "iterations") {
				it, err := strconv.Atoi(v)
				if err != nil {
					return nil, fmt.Errorf("invalid iterations %q", v)
				}
				r.Iterations = it
			}
		}
		saltIdx = 2
	}
	if r.Iterations <= 0 {
		return nil, errors.New("missing iterations")
	}
	if len(segs) <= saltIdx+1 {
		return nil, errors.New("missing salt or hash")
	}
	salt, err := hex.DecodeString(segs[saltIdx])
	if err != nil {
		return nil, fmt.Errorf("decode salt: %w", err)
	}
	h, err := hex.DecodeString(segs[saltIdx+1])
	if err != nil {
		return nil, fmt.Errorf("decode hash: %w", err)
	}
	r.Salt = salt
	r.Hash = h
	return r, nil
}

func encodePasswordHash(password string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate salt: %w", err)
	}
	h := pbkdf2.Key([]byte(password), salt, passwordHashIterations, passwordHashOutputLen, sha512.New)
	return fmt.Sprintf("$%s$iterations=%d$%s$%s",
		passwordHashAlgorithm, passwordHashIterations,
		strings.ToUpper(hex.EncodeToString(salt)),
		strings.ToUpper(hex.EncodeToString(h))), nil
}

// ---- Row scanning ----

type rowScanner interface{ Scan(...any) error }

func scanUserRow(scanner rowScanner) (UserRecord, error) {
	var (
		u                                                   UserRecord
		pw                                                  string
		lastLogin, lastActivity                             sql.NullString
		audioLang, castRecv                                 sql.NullString
		loginLockout, maxRating, maxSubRating, bitrateLimit sql.NullInt64
		subLang                                             sql.NullString
	)
	if err := scanner.Scan(
		&u.ID, &u.Username, &pw, &u.EnableAutoLogin,
		&lastLogin, &lastActivity, &audioLang,
		&u.AuthenticationProviderID, &castRecv,
		&u.DisplayCollectionsView, &u.DisplayMissingEpisodes,
		&u.EnableLocalPassword, &u.EnableNextEpisodeAutoPlay,
		&u.EnableUserPreferenceAccess, &u.HidePlayedInLatest,
		&u.InvalidLoginAttemptCount, &loginLockout,
		&u.MaxActiveSessions, &maxRating, &maxSubRating,
		&u.PasswordResetProviderID,
		&u.PlayDefaultAudioTrack, &u.RememberAudioSelections,
		&u.RememberSubtitleSelections, &bitrateLimit,
		&subLang, &u.SubtitleMode, &u.SyncPlayAccess,
	); err != nil {
		return UserRecord{}, err
	}
	u.HasPassword = strings.TrimSpace(pw) != ""
	u.PasswordHash = strings.TrimSpace(pw)
	u.LastLoginDate = parseTS(lastLogin)
	u.LastActivityDate = parseTS(lastActivity)
	u.AudioLanguagePreference = nullStr(audioLang)
	u.CastReceiverID = nullStr(castRecv)
	u.LoginAttemptsBeforeLockout = nullInt(loginLockout)
	u.MaxParentalRatingScore = nullInt(maxRating)
	u.MaxParentalRatingSubScore = nullInt(maxSubRating)
	u.RemoteClientBitrateLimit = nullInt(bitrateLimit)
	u.SubtitleLanguagePreference = nullStr(subLang)
	u.Permissions = map[int]bool{}
	return u, nil
}

func hydratePermissions(ctx context.Context, db *sql.DB, users []UserRecord) error {
	if len(users) == 0 {
		return nil
	}
	args := make([]any, 0, len(users))
	ph := make([]string, 0, len(users))
	idx := make(map[string]int, len(users))
	for i := range users {
		uid := strings.TrimSpace(users[i].ID)
		if uid == "" {
			continue
		}
		idx[uid] = i
		ph = append(ph, "?")
		args = append(args, uid)
		if users[i].Permissions == nil {
			users[i].Permissions = map[int]bool{}
		}
	}
	if len(args) == 0 {
		return nil
	}
	rows, err := db.QueryContext(ctx,
		fmt.Sprintf(`SELECT user_id, kind, value FROM permissions WHERE user_id IN (%s)`, strings.Join(ph, ",")),
		args...)
	if err != nil {
		return fmt.Errorf("load permissions: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var uid string
		var kind int
		var value bool
		if err := rows.Scan(&uid, &kind, &value); err != nil {
			return fmt.Errorf("scan permission: %w", err)
		}
		if i, ok := idx[strings.TrimSpace(uid)]; ok {
			users[i].Permissions[kind] = value
		}
	}
	return rows.Err()
}

func parseTS(v sql.NullString) *time.Time {
	if !v.Valid || v.String == "" {
		return nil
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05.9999999", "2006-01-02 15:04:05"} {
		if t, err := time.Parse(layout, v.String); err == nil {
			utc := t.UTC()
			return &utc
		}
	}
	return nil
}

func nullStr(v sql.NullString) *string {
	if !v.Valid {
		return nil
	}
	s := strings.TrimSpace(v.String)
	if s == "" {
		return nil
	}
	return &s
}

func nullInt(v sql.NullInt64) *int {
	if !v.Valid {
		return nil
	}
	i := int(v.Int64)
	return &i
}

func nullableStringValue(value *string) any {
	if value == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*value)
	if trimmed == "" {
		return nil
	}
	return trimmed
}

func boolToInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func buildProfileImageTag(info os.FileInfo) string {
	return fmt.Sprintf("%x-%x", info.Size(), info.ModTime().UTC().UnixNano())
}

func resolveImageExtension(filename, contentType string) (string, error) {
	lowerName := strings.ToLower(strings.TrimSpace(filename))
	lowerContentType := strings.ToLower(strings.TrimSpace(contentType))
	if lowerContentType != "" {
		if exts, _ := mime.ExtensionsByType(lowerContentType); len(exts) > 0 {
			switch exts[0] {
			case ".png", ".webp", ".gif", ".jpg", ".jpeg":
				if exts[0] == ".jpeg" {
					return ".jpg", nil
				}
				return exts[0], nil
			}
		}
	}
	switch {
	case strings.HasSuffix(lowerName, ".png"):
		return ".png", nil
	case strings.HasSuffix(lowerName, ".webp"):
		return ".webp", nil
	case strings.HasSuffix(lowerName, ".gif"):
		return ".gif", nil
	case strings.HasSuffix(lowerName, ".jpg"), strings.HasSuffix(lowerName, ".jpeg"):
		return ".jpg", nil
	default:
		return "", ErrUnsupportedProfileImage
	}
}

func removeOtherProfileImages(directory, keepFilename string) error {
	entries, err := os.ReadDir(directory)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	keepFilename = strings.ToLower(strings.TrimSpace(keepFilename))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if strings.ToLower(strings.TrimSpace(entry.Name())) == keepFilename {
			continue
		}
		if err := os.Remove(filepath.Join(directory, entry.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func ExtractToken(r *http.Request) string {
	tokens := ExtractTokens(r)
	if len(tokens) == 0 {
		return ""
	}
	return tokens[0]
}

func ExtractTokens(r *http.Request) []string {
	if r == nil {
		return nil
	}
	cookieToken := ""
	if cookie, err := r.Cookie("jellyflix_auth"); err == nil {
		cookieToken = strings.TrimSpace(cookie.Value)
	}
	candidates := []string{
		r.URL.Query().Get("api_key"),
		r.URL.Query().Get("ApiKey"),
		r.Header.Get("X-Emby-Token"),
		r.Header.Get("X-MediaBrowser-Token"),
		extractAuthorizationToken(r.Header.Get("X-Emby-Authorization")),
		extractAuthorizationToken(r.Header.Get("Authorization")),
		cookieToken,
	}
	tokens := make([]string, 0, len(candidates))
	seen := make(map[string]struct{}, len(candidates))
	for _, candidate := range candidates {
		token := strings.TrimSpace(candidate)
		if token == "" {
			continue
		}
		if _, exists := seen[token]; exists {
			continue
		}
		seen[token] = struct{}{}
		tokens = append(tokens, token)
	}
	return tokens
}

func extractAuthorizationToken(header string) string {
	header = strings.TrimSpace(header)
	if header == "" {
		return ""
	}
	parts := strings.Split(header, " ")
	if len(parts) < 2 {
		return ""
	}
	scheme := strings.ToLower(strings.TrimSpace(parts[0]))
	if scheme != "mediabrowser" && scheme != "emby" {
		return ""
	}
	params := strings.Join(parts[1:], " ")
	for _, part := range strings.Split(params, ",") {
		part = strings.TrimSpace(part)
		if !strings.Contains(part, "=") {
			continue
		}
		key, value, _ := strings.Cut(part, "=")
		if strings.EqualFold(strings.TrimSpace(key), "token") {
			return strings.TrimSpace(strings.Trim(value, `"`))
		}
	}
	return ""
}
