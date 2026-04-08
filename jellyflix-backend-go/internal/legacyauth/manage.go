package legacyauth

import (
	"context"
	"crypto/rand"
	"crypto/sha512"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/crypto/pbkdf2"
)

const (
	adminPermissionKind      = 0
	passwordHashAlgorithm    = "PBKDF2-SHA512"
	passwordHashIterations   = 210000
	passwordHashOutputLength = 32
)

var (
	ErrDuplicateUsername       = errors.New("duplicate username")
	ErrCurrentPasswordInvalid  = errors.New("current password is invalid")
	ErrNewPasswordRequired     = errors.New("new password is required")
	ErrUnsupportedProfileImage = errors.New("unsupported profile image type")
	ErrDeleteLastAdministrator = errors.New("cannot delete the last administrator")
)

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

func (s *Store) UpdateUserProfile(ctx context.Context, userID string, update UserProfileUpdate) (*UserRecord, error) {
	userID = strings.TrimSpace(userID)
	username := strings.TrimSpace(update.Username)
	if s == nil || s.db == nil || userID == "" {
		return nil, nil
	}
	if username == "" {
		return nil, errors.New("username is required")
	}

	_, err := withWriteDB(ctx, s, func(db *sql.DB) (struct{}, error) {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return struct{}{}, fmt.Errorf("begin update user profile tx: %w", err)
		}
		defer rollback(tx)

		var existingUserID string
		err = tx.QueryRowContext(
			ctx,
			`SELECT Id
			 FROM Users
			 WHERE lower(Username) = lower(?)
			   AND Id <> ?
			 LIMIT 1`,
			username,
			userID,
		).Scan(&existingUserID)
		if err == nil {
			return struct{}{}, fmt.Errorf("%w: %q", ErrDuplicateUsername, username)
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return struct{}{}, fmt.Errorf("check duplicate username: %w", err)
		}

		result, err := tx.ExecContext(
			ctx,
			`UPDATE Users
			 SET Username = ?,
			     LastActivityDate = ?,
			     RowVersion = RowVersion + 1
			 WHERE Id = ?`,
			username,
			time.Now().UTC().Format(time.RFC3339Nano),
			userID,
		)
		if err != nil {
			return struct{}{}, fmt.Errorf("update username: %w", err)
		}
		rowsAffected, err := result.RowsAffected()
		if err != nil {
			return struct{}{}, fmt.Errorf("rows affected update username: %w", err)
		}
		if rowsAffected == 0 {
			return struct{}{}, sql.ErrNoRows
		}

		if err := tx.Commit(); err != nil {
			return struct{}{}, fmt.Errorf("commit update user profile tx: %w", err)
		}
		return struct{}{}, nil
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}

	return s.GetUserByID(ctx, userID)
}

func (s *Store) UpdateUserConfiguration(ctx context.Context, userID string, update UserConfigurationUpdate) (*UserRecord, error) {
	userID = strings.TrimSpace(userID)
	if s == nil || s.db == nil || userID == "" {
		return nil, nil
	}

	_, err := withWriteDB(ctx, s, func(db *sql.DB) (struct{}, error) {
		result, err := db.ExecContext(
			ctx,
			`UPDATE Users
			 SET AudioLanguagePreference = ?,
			     DisplayCollectionsView = ?,
			     DisplayMissingEpisodes = ?,
			     EnableLocalPassword = ?,
			     EnableNextEpisodeAutoPlay = ?,
			     HidePlayedInLatest = ?,
			     PlayDefaultAudioTrack = ?,
			     RememberAudioSelections = ?,
			     RememberSubtitleSelections = ?,
			     SubtitleLanguagePreference = ?,
			     SubtitleMode = ?,
			     LastActivityDate = ?,
			     RowVersion = RowVersion + 1
			 WHERE Id = ?`,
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
			return struct{}{}, fmt.Errorf("update user configuration: %w", err)
		}

		rowsAffected, err := result.RowsAffected()
		if err != nil {
			return struct{}{}, fmt.Errorf("rows affected update user configuration: %w", err)
		}
		if rowsAffected == 0 {
			return struct{}{}, sql.ErrNoRows
		}
		return struct{}{}, nil
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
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
			return ErrCurrentPasswordInvalid
		}
	}

	encodedPassword, err := encodePasswordHash(newPassword)
	if err != nil {
		return err
	}

	_, err = withWriteDB(ctx, s, func(db *sql.DB) (struct{}, error) {
		result, err := db.ExecContext(
			ctx,
			`UPDATE Users
			 SET Password = ?,
			     MustUpdatePassword = 0,
			     EnableLocalPassword = 1,
			     InvalidLoginAttemptCount = 0,
			     LastActivityDate = ?,
			     RowVersion = RowVersion + 1
			 WHERE Id = ?`,
			encodedPassword,
			time.Now().UTC().Format(time.RFC3339Nano),
			userID,
		)
		if err != nil {
			return struct{}{}, fmt.Errorf("update user password: %w", err)
		}
		rowsAffected, err := result.RowsAffected()
		if err != nil {
			return struct{}{}, fmt.Errorf("rows affected update user password: %w", err)
		}
		if rowsAffected == 0 {
			return struct{}{}, sql.ErrNoRows
		}
		return struct{}{}, nil
	})
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	return nil
}

func (s *Store) UpsertProfileImage(ctx context.Context, userID, filename, contentType string, data []byte) (*ProfileImageRecord, error) {
	userID = strings.TrimSpace(userID)
	if s == nil || s.db == nil || userID == "" {
		return nil, nil
	}
	if len(data) == 0 {
		return nil, errors.New("profile image payload is empty")
	}

	extension, err := resolveImageExtension(filename, contentType)
	if err != nil {
		return nil, err
	}

	fsPath, dbPath := s.profileImagePaths(userID, extension)
	if fsPath == "" || dbPath == "" {
		return nil, errors.New("profile image root is not configured")
	}

	if err := os.MkdirAll(filepath.Dir(fsPath), 0o775); err != nil {
		return nil, fmt.Errorf("create profile image dir: %w", err)
	}

	tmpPath := fsPath + ".tmp"
	if err := os.WriteFile(tmpPath, data, 0o664); err != nil {
		return nil, fmt.Errorf("write profile image temp file: %w", err)
	}
	if err := os.Rename(tmpPath, fsPath); err != nil {
		_ = os.Remove(tmpPath)
		return nil, fmt.Errorf("rename profile image: %w", err)
	}

	if err := removeOtherProfileImages(filepath.Dir(fsPath), filepath.Base(fsPath)); err != nil {
		return nil, err
	}

	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err = withWriteDB(ctx, s, func(db *sql.DB) (struct{}, error) {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return struct{}{}, fmt.Errorf("begin profile image tx: %w", err)
		}
		defer rollback(tx)

		if _, err := tx.ExecContext(ctx, `DELETE FROM ImageInfos WHERE UserId = ?`, userID); err != nil {
			return struct{}{}, fmt.Errorf("clear existing profile image rows: %w", err)
		}

		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO ImageInfos (LastModified, Path, UserId) VALUES (?, ?, ?)`,
			now,
			dbPath,
			userID,
		); err != nil {
			return struct{}{}, fmt.Errorf("insert profile image row: %w", err)
		}

		if _, err := tx.ExecContext(
			ctx,
			`UPDATE Users
			 SET LastActivityDate = ?,
			     RowVersion = RowVersion + 1
			 WHERE Id = ?`,
			now,
			userID,
		); err != nil {
			return struct{}{}, fmt.Errorf("touch user after image update: %w", err)
		}

		if err := tx.Commit(); err != nil {
			return struct{}{}, fmt.Errorf("commit profile image tx: %w", err)
		}
		return struct{}{}, nil
	})
	if err != nil {
		return nil, err
	}

	return s.GetProfileImage(ctx, userID)
}

func (s *Store) DeleteProfileImage(ctx context.Context, userID string) error {
	userID = strings.TrimSpace(userID)
	if s == nil || s.db == nil || userID == "" {
		return nil
	}

	image, err := s.GetProfileImage(ctx, userID)
	if err != nil {
		return err
	}

	_, err = withWriteDB(ctx, s, func(db *sql.DB) (struct{}, error) {
		result, err := db.ExecContext(ctx, `DELETE FROM ImageInfos WHERE UserId = ?`, userID)
		if err != nil {
			return struct{}{}, fmt.Errorf("delete profile image rows: %w", err)
		}
		if _, err := result.RowsAffected(); err != nil {
			return struct{}{}, fmt.Errorf("rows affected delete profile image rows: %w", err)
		}
		if _, err := db.ExecContext(
			ctx,
			`UPDATE Users
			 SET LastActivityDate = ?,
			     RowVersion = RowVersion + 1
			 WHERE Id = ?`,
			time.Now().UTC().Format(time.RFC3339Nano),
			userID,
		); err != nil {
			return struct{}{}, fmt.Errorf("touch user after image delete: %w", err)
		}
		return struct{}{}, nil
	})
	if err != nil {
		return err
	}

	if image != nil && strings.TrimSpace(image.Path) != "" {
		if removeErr := os.Remove(image.Path); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			return fmt.Errorf("remove profile image file: %w", removeErr)
		}
	}
	return nil
}

func (s *Store) CountAdministrators(ctx context.Context) (int, error) {
	if s == nil || s.db == nil {
		return 0, nil
	}

	return withReadOnlyDB(ctx, s, func(db *sql.DB) (int, error) {
		var count int
		if err := db.QueryRowContext(
			ctx,
			`SELECT COUNT(*)
			 FROM Permissions
			 WHERE Kind = ?
			   AND Value = 1`,
			adminPermissionKind,
		).Scan(&count); err != nil {
			return 0, fmt.Errorf("count administrators: %w", err)
		}
		return count, nil
	})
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

	image, err := s.GetProfileImage(ctx, userID)
	if err != nil {
		return err
	}

	_, err = withWriteDB(ctx, s, func(db *sql.DB) (struct{}, error) {
		result, err := db.ExecContext(ctx, `DELETE FROM Users WHERE Id = ?`, userID)
		if err != nil {
			return struct{}{}, fmt.Errorf("delete user: %w", err)
		}
		rowsAffected, err := result.RowsAffected()
		if err != nil {
			return struct{}{}, fmt.Errorf("rows affected delete user: %w", err)
		}
		if rowsAffected == 0 {
			return struct{}{}, sql.ErrNoRows
		}
		return struct{}{}, nil
	})
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}

	if image != nil && strings.TrimSpace(image.Path) != "" {
		_ = os.Remove(image.Path)
	}
	return nil
}

func encodePasswordHash(password string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate password salt: %w", err)
	}

	hash := pbkdf2.Key([]byte(password), salt, passwordHashIterations, passwordHashOutputLength, sha512.New)
	return fmt.Sprintf(
		"$%s$iterations=%d$%s$%s",
		passwordHashAlgorithm,
		passwordHashIterations,
		strings.ToUpper(hex.EncodeToString(salt)),
		strings.ToUpper(hex.EncodeToString(hash)),
	), nil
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

func resolveImageExtension(filename, contentType string) (string, error) {
	lowerName := strings.ToLower(strings.TrimSpace(filename))
	lowerContentType := strings.ToLower(strings.TrimSpace(contentType))

	switch {
	case strings.HasSuffix(lowerName, ".png"), lowerContentType == "image/png":
		return ".png", nil
	case strings.HasSuffix(lowerName, ".webp"), lowerContentType == "image/webp":
		return ".webp", nil
	case strings.HasSuffix(lowerName, ".gif"), lowerContentType == "image/gif":
		return ".gif", nil
	case strings.HasSuffix(lowerName, ".jpg"),
		strings.HasSuffix(lowerName, ".jpeg"),
		lowerContentType == "image/jpeg",
		lowerContentType == "image/jpg",
		lowerContentType == "image/pjpeg":
		return ".jpg", nil
	default:
		return "", fmt.Errorf("%w %q", ErrUnsupportedProfileImage, contentType)
	}
}

func (s *Store) profileImagePaths(userID, extension string) (string, string) {
	rootPath := strings.TrimSpace(filepath.Dir(s.path))
	if rootPath == "" {
		return "", ""
	}

	normalizedUserID := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(userID), " ", "-"))
	relativePath := filepath.ToSlash(filepath.Join("data", "user-images", normalizedUserID, "primary"+extension))
	filesystemPath := filepath.Join(rootPath, "user-images", normalizedUserID, "primary"+extension)
	databasePath := "/config/" + relativePath
	return filesystemPath, databasePath
}

func removeOtherProfileImages(directory, keepFilename string) error {
	entries, err := os.ReadDir(directory)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("read profile image dir %s: %w", directory, err)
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
			return fmt.Errorf("remove stale profile image %s: %w", entry.Name(), err)
		}
	}
	return nil
}

func boolToInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func rollback(tx *sql.Tx) {
	if tx != nil {
		_ = tx.Rollback()
	}
}
