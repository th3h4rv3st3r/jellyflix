package legacyauth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jellyflix/jellyflix-backend-go/internal/sqliteutil"
)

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

type Store struct {
	path       string
	configRoot string
	db         *sql.DB
}

const (
	writeDBMaxAttempts = 12
	writeDBBaseDelay   = 100 * time.Millisecond
	writeDBMaxDelay    = 750 * time.Millisecond
	writeDBBusyTimeout = 15000
)

func Open(path string, configRoot string) (*Store, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, nil
	}

	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("stat legacy auth db: %w", err)
	}

	db, err := sqliteutil.Open(path, sqliteutil.OpenOptions{
		BusyTimeoutMS: writeDBBusyTimeout,
		JournalMode:   "WAL",
		Synchronous:   "NORMAL",
		MaxOpenConns:  1,
		MaxIdleConns:  1,
	})
	if err != nil {
		return nil, fmt.Errorf("open legacy auth db: %w", err)
	}

	return &Store{
		path:       path,
		configRoot: strings.TrimSpace(configRoot),
		db:         db,
	}, nil
}

func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func (s *Store) AuthenticateRequest(r *http.Request) (*Principal, error) {
	if s == nil || s.db == nil {
		return nil, nil
	}

	return s.AuthenticateToken(r.Context(), ExtractToken(r))
}

func (s *Store) AuthenticateToken(ctx context.Context, token string) (*Principal, error) {
	token = strings.TrimSpace(token)
	if s == nil || s.db == nil || token == "" {
		return nil, nil
	}

	return withReadOnlyDB(ctx, s, func(db *sql.DB) (*Principal, error) {
		if principal, err := lookupDeviceToken(ctx, db, token); err != nil {
			return nil, err
		} else if principal != nil {
			return principal, nil
		}

		if principal, err := lookupAPIKey(ctx, db, token); err != nil {
			return nil, err
		} else if principal != nil {
			return principal, nil
		}

		return nil, nil
	})
}

func (s *Store) translateConfigPath(candidate string) string {
	candidate = strings.TrimSpace(candidate)
	if candidate == "" {
		return ""
	}

	if s == nil || strings.TrimSpace(s.configRoot) == "" {
		return filepath.Clean(candidate)
	}

	normalizedRoot := filepath.Clean(strings.TrimSpace(s.configRoot))
	normalizedCandidate := filepath.Clean(candidate)
	if filepath.IsAbs(normalizedCandidate) {
		if _, err := os.Stat(normalizedCandidate); err == nil {
			return normalizedCandidate
		}

		trimmed := strings.TrimLeft(strings.TrimPrefix(filepath.ToSlash(normalizedCandidate), "/"), "/")
		if trimmed != "" {
			translated := filepath.Join(normalizedRoot, filepath.FromSlash(trimmed))
			if _, err := os.Stat(translated); err == nil {
				return translated
			}
		}

		for _, prefix := range []string{"/config/", "/config", "/data/", "/data"} {
			trimmedPrefix := strings.TrimLeft(strings.TrimPrefix(filepath.ToSlash(normalizedCandidate), prefix), "/")
			if trimmedPrefix == filepath.ToSlash(normalizedCandidate) {
				continue
			}
			translated := filepath.Join(normalizedRoot, filepath.FromSlash(trimmedPrefix))
			if _, err := os.Stat(translated); err == nil {
				return translated
			}
		}
	}

	translated := filepath.Join(normalizedRoot, filepath.FromSlash(strings.TrimLeft(filepath.ToSlash(candidate), "/")))
	if _, err := os.Stat(translated); err == nil {
		return translated
	}

	return normalizedCandidate
}

func withReadOnlyDB[T any](ctx context.Context, store *Store, fn func(*sql.DB) (T, error)) (T, error) {
	var zero T

	if store == nil || store.db == nil {
		return zero, fmt.Errorf("legacy auth db is not configured")
	}
	return fn(store.db)
}

func withWriteDB[T any](ctx context.Context, store *Store, fn func(*sql.DB) (T, error)) (T, error) {
	var zero T
	var lastErr error

	if store == nil || store.db == nil {
		return zero, fmt.Errorf("legacy auth db is not configured")
	}

	for attempt := 1; attempt <= writeDBMaxAttempts; attempt++ {
		result, err := fn(store.db)
		if err == nil {
			return result, nil
		}

		lastErr = err
		if !isSQLiteBusyError(err) || attempt == writeDBMaxAttempts {
			return zero, err
		}

		select {
		case <-ctx.Done():
			return zero, ctx.Err()
		case <-time.After(writeDBRetryDelay(attempt)):
		}
	}

	return zero, lastErr
}

func writeDBRetryDelay(attempt int) time.Duration {
	if attempt <= 0 {
		return writeDBBaseDelay
	}

	delay := time.Duration(math.Min(float64(writeDBBaseDelay)*math.Pow(1.6, float64(attempt-1)), float64(writeDBMaxDelay)))
	if delay < writeDBBaseDelay {
		return writeDBBaseDelay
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

func lookupDeviceToken(ctx context.Context, db *sql.DB, token string) (*Principal, error) {
	row := db.QueryRowContext(
		ctx,
		`SELECT d.UserId,
		        COALESCE(u.Username, ''),
		        d.AccessToken,
		        COALESCE(d.DeviceId, ''),
		        COALESCE(d.DeviceName, ''),
		        COALESCE(d.AppName, ''),
		        COALESCE(d.AppVersion, '')
		 FROM Devices d
		 LEFT JOIN Users u ON u.Id = d.UserId
		 WHERE d.AccessToken = ?
		 ORDER BY d.DateLastActivity DESC, d.Id DESC
		 LIMIT 1`,
		token,
	)

	var principal Principal
	if err := row.Scan(
		&principal.UserID,
		&principal.Username,
		&principal.Token,
		&principal.DeviceID,
		&principal.Device,
		&principal.Client,
		&principal.Version,
	); errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	} else if err != nil {
		return nil, fmt.Errorf("lookup device token: %w", err)
	}

	principal.Source = "device"
	return &principal, nil
}

// RegisterDeviceToken inserts a new device token for app compatibility (iOS, Android, Tizen).
// Apps expect standard UUID tokens stored in the Devices table.
func (s *Store) RegisterDeviceToken(ctx context.Context, userID, token, deviceName, deviceID, appName, appVersion string) error {
	if s == nil || s.db == nil {
		return errors.New("legacy auth store is not available")
	}
	now := time.Now().UTC().Format("2006-01-02 15:04:05")
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO Devices (UserId, AccessToken, DeviceName, DeviceId, AppName, AppVersion, IsActive, DateCreated, DateModified, DateLastActivity)
		 VALUES (?, ?, ?, ?, ?, ?, 1, ?, ?, ?)`,
		userID, token, deviceName, deviceID, appName, appVersion, now, now, now,
	)
	if err != nil {
		return fmt.Errorf("register device token: %w", err)
	}
	return nil
}

func lookupAPIKey(ctx context.Context, db *sql.DB, token string) (*Principal, error) {
	row := db.QueryRowContext(
		ctx,
		`SELECT Name, AccessToken
		 FROM ApiKeys
		 WHERE AccessToken = ?
		 LIMIT 1`,
		token,
	)

	var name string
	var accessToken string
	if err := row.Scan(&name, &accessToken); errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	} else if err != nil {
		return nil, fmt.Errorf("lookup api key: %w", err)
	}

	return &Principal{
		Username: name,
		Token:    accessToken,
		Source:   "api_key",
	}, nil
}

func ExtractToken(r *http.Request) string {
	candidates := ExtractTokens(r)
	if len(candidates) == 0 {
		return ""
	}
	return candidates[0]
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
		key = strings.TrimSpace(strings.ToLower(key))
		value = strings.TrimSpace(strings.Trim(value, `"`))
		if key == "token" && value != "" {
			return value
		}
	}

	return ""
}
