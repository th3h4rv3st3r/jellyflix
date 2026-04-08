package legacyauth

import (
	"context"
	"crypto/sha1"
	"crypto/sha512"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/pbkdf2"
)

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

type ProfileImageRecord struct {
	Path         string
	LastModified *time.Time
	ETag         string
}

func (s *Store) ListUsers(ctx context.Context) ([]UserRecord, error) {
	if s == nil || s.db == nil {
		return nil, nil
	}

	return withReadOnlyDB(ctx, s, func(db *sql.DB) ([]UserRecord, error) {
		rows, err := db.QueryContext(
			ctx,
			`SELECT
				Id,
				Username,
				COALESCE(Password, ''),
				EnableAutoLogin,
				LastLoginDate,
				LastActivityDate,
				AudioLanguagePreference,
				COALESCE(AuthenticationProviderId, ''),
				CastReceiverId,
				DisplayCollectionsView,
				DisplayMissingEpisodes,
				EnableLocalPassword,
				EnableNextEpisodeAutoPlay,
				EnableUserPreferenceAccess,
				HidePlayedInLatest,
				InvalidLoginAttemptCount,
				LoginAttemptsBeforeLockout,
				MaxActiveSessions,
				MaxParentalRatingScore,
				MaxParentalRatingSubScore,
				COALESCE(PasswordResetProviderId, ''),
				PlayDefaultAudioTrack,
				RememberAudioSelections,
				RememberSubtitleSelections,
				RemoteClientBitrateLimit,
				SubtitleLanguagePreference,
				SubtitleMode,
				SyncPlayAccess
			FROM Users
			ORDER BY Username`,
		)
		if err != nil {
			return nil, fmt.Errorf("list users: %w", err)
		}
		defer rows.Close()

		users := make([]UserRecord, 0, 16)
		for rows.Next() {
			user, err := scanUserRecord(rows)
			if err != nil {
				return nil, err
			}
			users = append(users, user)
		}

		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("iterate users: %w", err)
		}

		if err := hydrateUserPermissions(ctx, db, users); err != nil {
			return nil, err
		}

		return users, nil
	})
}

func (s *Store) GetUserByID(ctx context.Context, userID string) (*UserRecord, error) {
	userID = strings.TrimSpace(userID)
	if s == nil || s.db == nil || userID == "" {
		return nil, nil
	}

	return withReadOnlyDB(ctx, s, func(db *sql.DB) (*UserRecord, error) {
		row := db.QueryRowContext(
			ctx,
			`SELECT
				Id,
				Username,
				COALESCE(Password, ''),
				EnableAutoLogin,
				LastLoginDate,
				LastActivityDate,
				AudioLanguagePreference,
				COALESCE(AuthenticationProviderId, ''),
				CastReceiverId,
				DisplayCollectionsView,
				DisplayMissingEpisodes,
				EnableLocalPassword,
				EnableNextEpisodeAutoPlay,
				EnableUserPreferenceAccess,
				HidePlayedInLatest,
				InvalidLoginAttemptCount,
				LoginAttemptsBeforeLockout,
				MaxActiveSessions,
				MaxParentalRatingScore,
				MaxParentalRatingSubScore,
				COALESCE(PasswordResetProviderId, ''),
				PlayDefaultAudioTrack,
				RememberAudioSelections,
				RememberSubtitleSelections,
				RemoteClientBitrateLimit,
				SubtitleLanguagePreference,
				SubtitleMode,
				SyncPlayAccess
			FROM Users
			WHERE Id = ?
			LIMIT 1`,
			userID,
		)

		user, err := scanUserRecord(row)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}

		users := []UserRecord{user}
		if err := hydrateUserPermissions(ctx, db, users); err != nil {
			return nil, err
		}
		user = users[0]

		return &user, nil
	})
}

func (s *Store) GetUserByUsername(ctx context.Context, username string) (*UserRecord, error) {
	username = strings.TrimSpace(username)
	if s == nil || s.db == nil || username == "" {
		return nil, nil
	}

	return withReadOnlyDB(ctx, s, func(db *sql.DB) (*UserRecord, error) {
		row := db.QueryRowContext(
			ctx,
			`SELECT
				Id,
				Username,
				COALESCE(Password, ''),
				EnableAutoLogin,
				LastLoginDate,
				LastActivityDate,
				AudioLanguagePreference,
				COALESCE(AuthenticationProviderId, ''),
				CastReceiverId,
				DisplayCollectionsView,
				DisplayMissingEpisodes,
				EnableLocalPassword,
				EnableNextEpisodeAutoPlay,
				EnableUserPreferenceAccess,
				HidePlayedInLatest,
				InvalidLoginAttemptCount,
				LoginAttemptsBeforeLockout,
				MaxActiveSessions,
				MaxParentalRatingScore,
				MaxParentalRatingSubScore,
				COALESCE(PasswordResetProviderId, ''),
				PlayDefaultAudioTrack,
				RememberAudioSelections,
				RememberSubtitleSelections,
				RemoteClientBitrateLimit,
				SubtitleLanguagePreference,
				SubtitleMode,
				SyncPlayAccess
			FROM Users
			WHERE lower(Username) = lower(?)
			LIMIT 1`,
			username,
		)

		user, err := scanUserRecord(row)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}

		users := []UserRecord{user}
		if err := hydrateUserPermissions(ctx, db, users); err != nil {
			return nil, err
		}
		user = users[0]

		return &user, nil
	})
}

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

func (s *Store) GetProfileImage(ctx context.Context, userID string) (*ProfileImageRecord, error) {
	userID = strings.TrimSpace(userID)
	if s == nil || s.db == nil || userID == "" {
		return nil, nil
	}

	return withReadOnlyDB(ctx, s, func(db *sql.DB) (*ProfileImageRecord, error) {
		row := db.QueryRowContext(
			ctx,
			`SELECT COALESCE(Path, ''), LastModified
			 FROM ImageInfos
			 WHERE UserId = ?
			 ORDER BY Id DESC
			 LIMIT 1`,
			userID,
		)

		var (
			rawPath         string
			lastModifiedRaw sql.NullString
		)
		if err := row.Scan(&rawPath, &lastModifiedRaw); errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		} else if err != nil {
			return nil, fmt.Errorf("load profile image: %w", err)
		}

		translatedPath := s.translateConfigPath(rawPath)
		if translatedPath == "" {
			return nil, nil
		}

		info, err := os.Stat(translatedPath)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil, nil
			}
			return nil, fmt.Errorf("stat profile image %s: %w", translatedPath, err)
		}

		lastModified := parseSQLiteTimestamp(lastModifiedRaw)
		if lastModified == nil {
			value := info.ModTime().UTC()
			lastModified = &value
		}

		return &ProfileImageRecord{
			Path:         translatedPath,
			LastModified: lastModified,
			ETag:         buildProfileImageTag(info),
		}, nil
	})
}

type userRowScanner interface {
	Scan(dest ...any) error
}

func scanUserRecord(scanner userRowScanner) (UserRecord, error) {
	var (
		user                       UserRecord
		password                   string
		enableAutoLogin            bool
		lastLoginRaw               sql.NullString
		lastActivityRaw            sql.NullString
		audioLanguagePreference    sql.NullString
		authenticationProviderID   string
		castReceiverID             sql.NullString
		displayCollectionsView     bool
		displayMissingEpisodes     bool
		enableLocalPassword        bool
		enableNextEpisodeAutoPlay  bool
		enableUserPreferenceAccess bool
		hidePlayedInLatest         bool
		invalidLoginAttemptCount   int
		loginAttemptsBeforeLockout sql.NullInt64
		maxActiveSessions          int
		maxParentalRatingScore     sql.NullInt64
		maxParentalRatingSubScore  sql.NullInt64
		passwordResetProviderID    string
		playDefaultAudioTrack      bool
		rememberAudioSelections    bool
		rememberSubtitleSelections bool
		remoteClientBitrateLimit   sql.NullInt64
		subtitleLanguagePreference sql.NullString
		subtitleMode               int
		syncPlayAccess             int
	)

	if err := scanner.Scan(
		&user.ID,
		&user.Username,
		&password,
		&enableAutoLogin,
		&lastLoginRaw,
		&lastActivityRaw,
		&audioLanguagePreference,
		&authenticationProviderID,
		&castReceiverID,
		&displayCollectionsView,
		&displayMissingEpisodes,
		&enableLocalPassword,
		&enableNextEpisodeAutoPlay,
		&enableUserPreferenceAccess,
		&hidePlayedInLatest,
		&invalidLoginAttemptCount,
		&loginAttemptsBeforeLockout,
		&maxActiveSessions,
		&maxParentalRatingScore,
		&maxParentalRatingSubScore,
		&passwordResetProviderID,
		&playDefaultAudioTrack,
		&rememberAudioSelections,
		&rememberSubtitleSelections,
		&remoteClientBitrateLimit,
		&subtitleLanguagePreference,
		&subtitleMode,
		&syncPlayAccess,
	); err != nil {
		return UserRecord{}, err
	}

	user.HasPassword = strings.TrimSpace(password) != ""
	user.PasswordHash = strings.TrimSpace(password)
	user.EnableAutoLogin = enableAutoLogin
	user.LastLoginDate = parseSQLiteTimestamp(lastLoginRaw)
	user.LastActivityDate = parseSQLiteTimestamp(lastActivityRaw)
	user.AudioLanguagePreference = trimNullString(audioLanguagePreference)
	user.AuthenticationProviderID = strings.TrimSpace(authenticationProviderID)
	user.CastReceiverID = trimNullString(castReceiverID)
	user.DisplayCollectionsView = displayCollectionsView
	user.DisplayMissingEpisodes = displayMissingEpisodes
	user.EnableLocalPassword = enableLocalPassword
	user.EnableNextEpisodeAutoPlay = enableNextEpisodeAutoPlay
	user.EnableUserPreferenceAccess = enableUserPreferenceAccess
	user.HidePlayedInLatest = hidePlayedInLatest
	user.InvalidLoginAttemptCount = invalidLoginAttemptCount
	user.LoginAttemptsBeforeLockout = nullIntPtr(loginAttemptsBeforeLockout)
	user.MaxActiveSessions = maxActiveSessions
	user.MaxParentalRatingScore = nullIntPtr(maxParentalRatingScore)
	user.MaxParentalRatingSubScore = nullIntPtr(maxParentalRatingSubScore)
	user.PasswordResetProviderID = strings.TrimSpace(passwordResetProviderID)
	user.PlayDefaultAudioTrack = playDefaultAudioTrack
	user.RememberAudioSelections = rememberAudioSelections
	user.RememberSubtitleSelections = rememberSubtitleSelections
	user.RemoteClientBitrateLimit = nullIntPtr(remoteClientBitrateLimit)
	user.SubtitleLanguagePreference = trimNullString(subtitleLanguagePreference)
	user.SubtitleMode = subtitleMode
	user.SyncPlayAccess = syncPlayAccess
	user.Permissions = map[int]bool{}
	return user, nil
}

func hydrateUserPermissions(ctx context.Context, db *sql.DB, users []UserRecord) error {
	if len(users) == 0 {
		return nil
	}

	args := make([]any, 0, len(users))
	placeholders := make([]string, 0, len(users))
	indexByID := make(map[string]int, len(users))
	for i := range users {
		userID := strings.TrimSpace(users[i].ID)
		if userID == "" {
			continue
		}
		indexByID[userID] = i
		placeholders = append(placeholders, "?")
		args = append(args, userID)
		if users[i].Permissions == nil {
			users[i].Permissions = map[int]bool{}
		}
	}
	if len(args) == 0 {
		return nil
	}

	query := fmt.Sprintf(
		`SELECT UserId, Kind, Value
		 FROM Permissions
		 WHERE UserId IN (%s)`,
		strings.Join(placeholders, ","),
	)

	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("load user permissions: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var (
			userID string
			kind   int
			value  bool
		)
		if err := rows.Scan(&userID, &kind, &value); err != nil {
			return fmt.Errorf("scan user permission: %w", err)
		}

		index, ok := indexByID[strings.TrimSpace(userID)]
		if !ok {
			continue
		}
		if users[index].Permissions == nil {
			users[index].Permissions = map[int]bool{}
		}
		users[index].Permissions[kind] = value
	}

	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate user permissions: %w", err)
	}

	return nil
}

func nullIntPtr(value sql.NullInt64) *int {
	if !value.Valid {
		return nil
	}

	converted := int(value.Int64)
	return &converted
}

func trimNullString(value sql.NullString) *string {
	if !value.Valid {
		return nil
	}

	trimmed := strings.TrimSpace(value.String)
	if trimmed == "" {
		return nil
	}

	return &trimmed
}

type parsedPasswordHash struct {
	Algorithm  string
	Iterations int
	Salt       []byte
	Hash       []byte
}

func verifyPasswordHash(rawHash, password string) (bool, error) {
	parsed, err := parsePasswordHash(rawHash)
	if err != nil {
		return false, err
	}

	var factory func() hash.Hash
	switch parsed.Algorithm {
	case "PBKDF2":
		factory = sha1.New
	case "PBKDF2-SHA512":
		factory = sha512.New
	default:
		return false, fmt.Errorf("unsupported password hash algorithm %q", parsed.Algorithm)
	}

	derived := pbkdf2.Key([]byte(password), parsed.Salt, parsed.Iterations, len(parsed.Hash), factory)
	return subtle.ConstantTimeCompare(derived, parsed.Hash) == 1, nil
}

func parsePasswordHash(raw string) (*parsedPasswordHash, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("password hash is empty")
	}
	if !strings.HasPrefix(raw, "$") {
		return nil, errors.New("password hash must start with '$'")
	}

	segments := strings.Split(raw[1:], "$")
	if len(segments) < 3 || len(segments) > 4 {
		return nil, fmt.Errorf("unexpected password hash segment count %d", len(segments))
	}

	result := &parsedPasswordHash{
		Algorithm: strings.TrimSpace(segments[0]),
	}
	if result.Algorithm == "" {
		return nil, errors.New("password hash algorithm is empty")
	}

	saltSegmentIndex := 1
	if strings.Contains(segments[1], "=") {
		params := strings.Split(segments[1], ",")
		for _, param := range params {
			key, value, ok := strings.Cut(strings.TrimSpace(param), "=")
			if !ok {
				return nil, fmt.Errorf("invalid password hash parameter %q", param)
			}
			if strings.EqualFold(strings.TrimSpace(key), "iterations") {
				iterations, err := parsePositiveInt(value)
				if err != nil {
					return nil, fmt.Errorf("invalid password hash iterations %q: %w", value, err)
				}
				result.Iterations = iterations
			}
		}
		saltSegmentIndex = 2
	}

	if result.Iterations <= 0 {
		return nil, errors.New("password hash iterations are missing")
	}
	if len(segments) <= saltSegmentIndex+1 {
		return nil, errors.New("password hash is missing salt or hash")
	}

	salt, err := decodeHexSegment(segments[saltSegmentIndex])
	if err != nil {
		return nil, fmt.Errorf("decode password hash salt: %w", err)
	}
	hashBytes, err := decodeHexSegment(segments[saltSegmentIndex+1])
	if err != nil {
		return nil, fmt.Errorf("decode password hash bytes: %w", err)
	}

	result.Salt = salt
	result.Hash = hashBytes
	return result, nil
}

func decodeHexSegment(value string) ([]byte, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, errors.New("hex segment is empty")
	}
	decoded, err := hex.DecodeString(value)
	if err != nil {
		return nil, err
	}
	return decoded, nil
}

func parsePositiveInt(value string) (int, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, errors.New("value is empty")
	}

	iterations, err := strconv.Atoi(value)
	if err != nil {
		return 0, err
	}
	if iterations <= 0 {
		return 0, errors.New("value must be positive")
	}
	return iterations, nil
}

func parseSQLiteTimestamp(value sql.NullString) *time.Time {
	if !value.Valid {
		return nil
	}

	raw := strings.TrimSpace(value.String)
	if raw == "" {
		return nil
	}

	layouts := []string{
		time.RFC3339Nano,
		"2006-01-02 15:04:05.9999999",
		"2006-01-02 15:04:05.999999",
		"2006-01-02 15:04:05",
	}

	for _, layout := range layouts {
		if parsed, err := time.Parse(layout, raw); err == nil {
			utc := parsed.UTC()
			return &utc
		}
	}

	return nil
}

func buildProfileImageTag(info os.FileInfo) string {
	return fmt.Sprintf("%x-%x", info.Size(), info.ModTime().UTC().UnixNano())
}
