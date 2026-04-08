package userstate

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func TestSetPlayedStateUpdatesResolvedPlaceholderRows(t *testing.T) {
	t.Parallel()

	store, dbPath := openPlaybackTestStore(t)
	userID := "11111111-1111-1111-1111-111111111111"
	itemID := "22222222-2222-2222-2222-222222222222"
	customKey := "72775001001"

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open sqlite for seed: %v", err)
	}

	if _, err := db.Exec(`
INSERT INTO UserData (ItemId, UserId, CustomDataKey, AudioStreamIndex, LastPlayedDate, PlayCount, PlaybackPositionTicks, Played, SubtitleStreamIndex)
VALUES
	(?, ?, ?, 1, '2026-04-03 10:00:00', 5, 0, 1, 2),
	(?, ?, ?, 1, '2026-04-03 10:00:00', 5, 0, 1, 2)`,
		placeholderItemID, canonicalGUID(userID), customKey,
		canonicalGUID(itemID), canonicalGUID(userID), customKey,
	); err != nil {
		t.Fatalf("seed user data: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close sqlite after seed: %v", err)
	}

	changedAt := time.Date(2026, 4, 4, 15, 30, 0, 0, time.UTC)
	if err := store.SetPlayedState(context.Background(), userID, itemID, false, changedAt); err != nil {
		t.Fatalf("set played state: %v", err)
	}

	verifyDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open sqlite for verify: %v", err)
	}
	defer verifyDB.Close()

	rows, err := verifyDB.Query(`SELECT ItemId, CustomDataKey, PlayCount, PlaybackPositionTicks, Played, LastPlayedDate FROM UserData WHERE UserId = ? ORDER BY ItemId`, canonicalGUID(userID))
	if err != nil {
		t.Fatalf("query user data: %v", err)
	}
	defer rows.Close()

	count := 0
	for rows.Next() {
		var (
			rowItemID         string
			rowCustomKey      string
			playCount         int
			playbackPosition  int64
			played            int
			lastPlayedDateRaw string
		)
		if err := rows.Scan(&rowItemID, &rowCustomKey, &playCount, &playbackPosition, &played, &lastPlayedDateRaw); err != nil {
			t.Fatalf("scan user data: %v", err)
		}

		count++
		if rowCustomKey != customKey {
			t.Fatalf("CustomDataKey = %q, want %q", rowCustomKey, customKey)
		}
		if playCount != 0 {
			t.Fatalf("PlayCount = %d, want 0", playCount)
		}
		if playbackPosition != 0 {
			t.Fatalf("PlaybackPositionTicks = %d, want 0", playbackPosition)
		}
		if played != 0 {
			t.Fatalf("Played = %d, want 0", played)
		}
		if parsed, ok := parseLegacyTimestamp(lastPlayedDateRaw); !ok || !parsed.Equal(changedAt) {
			t.Fatalf("LastPlayedDate = %q, want %v", lastPlayedDateRaw, changedAt)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate user data rows: %v", err)
	}
	if count != 2 {
		t.Fatalf("row count = %d, want 2", count)
	}
}

func TestSetPlayedStatesUpdatesMultipleItems(t *testing.T) {
	t.Parallel()

	store, dbPath := openPlaybackTestStore(t)
	userID := canonicalGUID("11111111-1111-1111-1111-111111111111")
	itemA := canonicalGUID("aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa")
	itemB := canonicalGUID("bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb")

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open sqlite for seed: %v", err)
	}

	if _, err := db.Exec(`
INSERT INTO UserData (ItemId, UserId, CustomDataKey, AudioStreamIndex, LastPlayedDate, PlayCount, PlaybackPositionTicks, Played, SubtitleStreamIndex)
VALUES
	(?, ?, ?, 1, '2026-04-03 10:00:00', 0, 0, 0, 2),
	(?, ?, ?, 1, '2026-04-03 10:00:00', 0, 0, 0, 2)`,
		itemA, userID, strings.ToLower(strings.ReplaceAll(itemA, "-", "")),
		itemB, userID, strings.ToLower(strings.ReplaceAll(itemB, "-", "")),
	); err != nil {
		t.Fatalf("seed batch user data: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close sqlite after batch seed: %v", err)
	}

	changedAt := time.Date(2026, 4, 4, 15, 45, 0, 0, time.UTC)
	if err := store.SetPlayedStates(context.Background(), userID, []string{itemA, itemB}, true, changedAt); err != nil {
		t.Fatalf("set played states: %v", err)
	}

	verifyDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open sqlite for batch verify: %v", err)
	}
	defer verifyDB.Close()

	rows, err := verifyDB.Query(`SELECT ItemId, PlayCount, PlaybackPositionTicks, Played, LastPlayedDate FROM UserData WHERE UserId = ? ORDER BY ItemId`, userID)
	if err != nil {
		t.Fatalf("query batch user data: %v", err)
	}
	defer rows.Close()

	updated := 0
	for rows.Next() {
		var (
			rowItemID         string
			playCount         int
			playbackPosition  int64
			played            int
			lastPlayedDateRaw string
		)
		if err := rows.Scan(&rowItemID, &playCount, &playbackPosition, &played, &lastPlayedDateRaw); err != nil {
			t.Fatalf("scan batch user data: %v", err)
		}
		updated++
		if rowItemID != itemA && rowItemID != itemB {
			t.Fatalf("unexpected ItemId %q", rowItemID)
		}
		if playCount != 1 {
			t.Fatalf("PlayCount = %d, want 1", playCount)
		}
		if playbackPosition != 0 {
			t.Fatalf("PlaybackPositionTicks = %d, want 0", playbackPosition)
		}
		if played != 1 {
			t.Fatalf("Played = %d, want 1", played)
		}
		if parsed, ok := parseLegacyTimestamp(lastPlayedDateRaw); !ok || !parsed.Equal(changedAt) {
			t.Fatalf("LastPlayedDate = %q, want %v", lastPlayedDateRaw, changedAt)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate batch user data rows: %v", err)
	}
	if updated != 2 {
		t.Fatalf("updated rows = %d, want 2", updated)
	}
}

func openPlaybackTestStore(t *testing.T) (*Store, string) {
	t.Helper()

	dbPath := filepath.Join(t.TempDir(), "userstate.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open temp sqlite db: %v", err)
	}

	schema := `
CREATE TABLE UserData (
	ItemId TEXT NOT NULL,
	UserId TEXT NOT NULL,
	CustomDataKey TEXT NOT NULL,
	AudioStreamIndex INTEGER NULL,
	IsFavorite INTEGER NOT NULL DEFAULT 0,
	LastPlayedDate TEXT NULL DEFAULT '',
	Likes INTEGER NULL,
	PlayCount INTEGER NOT NULL DEFAULT 0,
	PlaybackPositionTicks INTEGER NOT NULL DEFAULT 0,
	Played INTEGER NOT NULL DEFAULT 0,
	Rating REAL NULL,
	SubtitleStreamIndex INTEGER NULL,
	RetentionDate TEXT NULL,
	UNIQUE(ItemId, UserId, CustomDataKey)
);`
	if _, err := db.Exec(schema); err != nil {
		t.Fatalf("create schema: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close temp sqlite db: %v", err)
	}

	store, err := Open(dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() {
		_ = store.Close()
	})
	return store, dbPath
}
