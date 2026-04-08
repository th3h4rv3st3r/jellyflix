package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

func main() {
	if len(os.Args) < 3 {
		fmt.Fprintf(os.Stderr, "Usage: %s <legacy-jellyfin.db> <new-auth.db>\n", os.Args[0])
		os.Exit(1)
	}

	legacyPath := os.Args[1]
	authPath := os.Args[2]

	legacy, err := sql.Open("sqlite", legacyPath+"?mode=ro")
	if err != nil {
		log.Fatalf("open legacy db: %v", err)
	}
	defer legacy.Close()

	auth, err := sql.Open("sqlite", authPath)
	if err != nil {
		log.Fatalf("open auth db: %v", err)
	}
	defer auth.Close()

	ctx := context.Background()

	// Create schema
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
	if _, err := auth.ExecContext(ctx, schema); err != nil {
		log.Fatalf("create schema: %v", err)
	}

	// Migrate users
	rows, err := legacy.QueryContext(ctx, `SELECT
		Id, Username, COALESCE(Password,''), EnableAutoLogin,
		LastLoginDate, LastActivityDate, AudioLanguagePreference,
		COALESCE(AuthenticationProviderId,''), CastReceiverId,
		DisplayCollectionsView, DisplayMissingEpisodes,
		EnableLocalPassword, EnableNextEpisodeAutoPlay,
		EnableUserPreferenceAccess, HidePlayedInLatest,
		InvalidLoginAttemptCount, LoginAttemptsBeforeLockout,
		MaxActiveSessions, MaxParentalRatingScore,
		MaxParentalRatingSubScore,
		COALESCE(PasswordResetProviderId,''),
		PlayDefaultAudioTrack, RememberAudioSelections,
		RememberSubtitleSelections, RemoteClientBitrateLimit,
		SubtitleLanguagePreference, SubtitleMode, SyncPlayAccess
		FROM Users`)
	if err != nil {
		log.Fatalf("query users: %v", err)
	}
	defer rows.Close()

	userCount := 0
	for rows.Next() {
		var (
			id, username, pw, authProviderID, pwResetProviderID                        string
			enableAutoLogin, displayCollectionsView, displayMissingEpisodes            bool
			enableLocalPassword, enableNextEpisodeAutoPlay, enableUserPreferenceAccess bool
			hidePlayedInLatest, playDefaultAudioTrack, rememberAudio, rememberSubtitle bool
			invalidLoginAttemptCount, maxActiveSessions, subtitleMode, syncPlayAccess  int
			lastLogin, lastActivity, audioLang, castRecv, subLang                      sql.NullString
			loginLockout, maxRating, maxSubRating, bitrateLimit                        sql.NullInt64
		)
		if err := rows.Scan(
			&id, &username, &pw, &enableAutoLogin,
			&lastLogin, &lastActivity, &audioLang,
			&authProviderID, &castRecv,
			&displayCollectionsView, &displayMissingEpisodes,
			&enableLocalPassword, &enableNextEpisodeAutoPlay,
			&enableUserPreferenceAccess, &hidePlayedInLatest,
			&invalidLoginAttemptCount, &loginLockout,
			&maxActiveSessions, &maxRating, &maxSubRating,
			&pwResetProviderID,
			&playDefaultAudioTrack, &rememberAudio,
			&rememberSubtitle, &bitrateLimit,
			&subLang, &subtitleMode, &syncPlayAccess,
		); err != nil {
			log.Printf("scan user %s: %v", id, err)
			continue
		}

		_, err := auth.ExecContext(ctx, `INSERT OR REPLACE INTO users (
			id, username, password, enable_auto_login,
			last_login_date, last_activity_date, audio_language_pref,
			auth_provider_id, cast_receiver_id,
			display_collections_view, display_missing_episodes,
			enable_local_password, enable_next_episode_autoplay,
			enable_user_preference_access, hide_played_in_latest,
			invalid_login_attempt_count, login_attempts_before_lockout,
			max_active_sessions, max_parental_rating_score,
			max_parental_rating_sub_score,
			password_reset_provider_id,
			play_default_audio_track, remember_audio_selections,
			remember_subtitle_selections, remote_client_bitrate_limit,
			subtitle_language_pref, subtitle_mode, sync_play_access
		) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			id, username, pw, enableAutoLogin,
			nullStr(lastLogin), nullStr(lastActivity), nullStr(audioLang),
			authProviderID, nullStr(castRecv),
			btoi(displayCollectionsView), btoi(displayMissingEpisodes),
			btoi(enableLocalPassword), btoi(enableNextEpisodeAutoPlay),
			btoi(enableUserPreferenceAccess), btoi(hidePlayedInLatest),
			invalidLoginAttemptCount, nullInt(loginLockout),
			maxActiveSessions, nullInt(maxRating), nullInt(maxSubRating),
			pwResetProviderID,
			btoi(playDefaultAudioTrack), btoi(rememberAudio),
			btoi(rememberSubtitle), nullInt(bitrateLimit),
			nullStr(subLang), subtitleMode, syncPlayAccess,
		)
		if err != nil {
			log.Printf("insert user %s (%s): %v", id, username, err)
			continue
		}
		userCount++
	}

	// Migrate permissions
	permRows, err := legacy.QueryContext(ctx, `SELECT UserId, Kind, Value FROM Permissions`)
	if err != nil {
		log.Printf("query permissions: %v", err)
	} else {
		permCount := 0
		for permRows.Next() {
			var uid string
			var kind int
			var value bool
			if err := permRows.Scan(&uid, &kind, &value); err != nil {
				log.Printf("scan permission: %v", err)
				continue
			}
			_, err := auth.ExecContext(ctx,
				`INSERT OR REPLACE INTO permissions (user_id, kind, value) VALUES (?,?,?)`,
				uid, kind, btoi(value))
			if err != nil {
				log.Printf("insert permission %s kind=%d: %v", uid, kind, err)
				continue
			}
			permCount++
		}
		permRows.Close()
		log.Printf("Migrated %d permissions", permCount)
	}

	// Migrate devices
	devRows, err := legacy.QueryContext(ctx, `SELECT
		UserId, AccessToken, COALESCE(DeviceId,''), COALESCE(DeviceName,''),
		COALESCE(AppName,''), COALESCE(AppVersion,''), COALESCE(IsActive,1),
		COALESCE(DateCreated,''), COALESCE(DateModified,''), COALESCE(DateLastActivity,'')
		FROM Devices`)
	if err != nil {
		log.Printf("query devices: %v", err)
	} else {
		devCount := 0
		for devRows.Next() {
			var uid, token, devID, devName, appName, appVer string
			var isActive int
			var created, modified, lastAct sql.NullString
			if err := devRows.Scan(&uid, &token, &devID, &devName, &appName, &appVer, &isActive, &created, &modified, &lastAct); err != nil {
				log.Printf("scan device: %v", err)
				continue
			}
			_, err := auth.ExecContext(ctx, `INSERT INTO devices
				(user_id, access_token, device_id, device_name, app_name, app_version, is_active, date_created, date_modified, date_last_activity)
				VALUES (?,?,?,?,?,?,?,?,?,?)`,
				uid, token, devID, devName, appName, appVer, isActive,
				nullStr(created), nullStr(modified), nullStr(lastAct))
			if err != nil {
				log.Printf("insert device %s: %v", token, err)
				continue
			}
			devCount++
		}
		devRows.Close()
		log.Printf("Migrated %d devices", devCount)
	}

	// Migrate API keys
	keyRows, err := legacy.QueryContext(ctx, `SELECT Name, AccessToken FROM ApiKeys`)
	if err != nil {
		log.Printf("query api keys: %v", err)
	} else {
		keyCount := 0
		for keyRows.Next() {
			var name, token string
			if err := keyRows.Scan(&name, &token); err != nil {
				log.Printf("scan api key: %v", err)
				continue
			}
			_, err := auth.ExecContext(ctx, `INSERT OR REPLACE INTO api_keys (name, access_token) VALUES (?,?)`, name, token)
			if err != nil {
				log.Printf("insert api key %s: %v", name, err)
				continue
			}
			keyCount++
		}
		keyRows.Close()
		log.Printf("Migrated %d API keys", keyCount)
	}

	log.Printf("Migration complete: %d users", userCount)
	log.Printf("Auth database written to: %s", authPath)
}

func nullStr(v sql.NullString) *string {
	if !v.Valid || v.String == "" {
		return nil
	}
	s := strings.TrimSpace(v.String)
	return &s
}

func nullInt(v sql.NullInt64) *int {
	if !v.Valid {
		return nil
	}
	i := int(v.Int64)
	return &i
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

func init() {
	// Ensure time.Local is UTC for consistent timestamp handling
	time.Local = time.UTC
}
