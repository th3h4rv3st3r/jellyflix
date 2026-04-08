package userstate

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func TestSetFavoriteStateAndListFavoriteItemIDs(t *testing.T) {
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
CREATE TABLE BaseItems (
	Id TEXT PRIMARY KEY,
	Type TEXT NOT NULL DEFAULT '',
	MediaType TEXT NOT NULL DEFAULT '',
	Name TEXT NOT NULL DEFAULT '',
	SeriesName TEXT NOT NULL DEFAULT '',
	ParentId TEXT NOT NULL DEFAULT '',
	SeriesId TEXT NOT NULL DEFAULT '',
	RunTimeTicks INTEGER NOT NULL DEFAULT 0,
	IsVirtualItem INTEGER NOT NULL DEFAULT 0
);
INSERT INTO BaseItems (Id, Type, MediaType, Name, IsVirtualItem) VALUES
	(?, 'Movie', 'Video', 'Movie A', 0),
	(?, 'Movie', 'Video', 'Movie B', 0);`,
		itemA,
		itemB,
	); err != nil {
		t.Fatalf("seed base items: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close sqlite after seed: %v", err)
	}

	if err := store.SetFavoriteState(context.Background(), userID, itemA, true); err != nil {
		t.Fatalf("set favorite itemA: %v", err)
	}
	if err := store.SetFavoriteState(context.Background(), userID, itemB, true); err != nil {
		t.Fatalf("set favorite itemB: %v", err)
	}
	if err := store.SetFavoriteState(context.Background(), userID, itemA, false); err != nil {
		t.Fatalf("unset favorite itemA: %v", err)
	}

	favorites, err := store.ListFavoriteItemIDs(context.Background(), userID)
	if err != nil {
		t.Fatalf("list favorite item ids: %v", err)
	}
	if len(favorites) != 1 || favorites[0] != itemB {
		t.Fatalf("favorites = %#v, want [%q]", favorites, itemB)
	}

	db, err = sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open sqlite for verify: %v", err)
	}
	defer db.Close()

	var isFavorite int
	if err := db.QueryRow(`SELECT IsFavorite FROM UserData WHERE UserId = ? AND ItemId = ?`, userID, itemB).Scan(&isFavorite); err != nil {
		t.Fatalf("query favorite state: %v", err)
	}
	if isFavorite != 1 {
		t.Fatalf("IsFavorite = %d, want 1", isFavorite)
	}
}

func TestSetFavoriteStateWithStrictLegacySchema(t *testing.T) {
	t.Parallel()

	store, dbPath := openStrictFavoriteTestStore(t)
	userID := canonicalGUID("11111111-1111-1111-1111-111111111111")
	itemID := canonicalGUID("aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa")

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open sqlite for seed: %v", err)
	}
	if _, err := db.Exec(`
CREATE TABLE BaseItems (
	Id TEXT PRIMARY KEY,
	Type TEXT NOT NULL DEFAULT '',
	MediaType TEXT NOT NULL DEFAULT '',
	Name TEXT NOT NULL DEFAULT '',
	SeriesName TEXT NOT NULL DEFAULT '',
	ParentId TEXT NOT NULL DEFAULT '',
	SeriesId TEXT NOT NULL DEFAULT '',
	RunTimeTicks INTEGER NOT NULL DEFAULT 0,
	IsVirtualItem INTEGER NOT NULL DEFAULT 0
);
INSERT INTO BaseItems (Id, Type, MediaType, Name, IsVirtualItem) VALUES
	(?, 'Movie', 'Video', 'Movie A', 0);`,
		itemID,
	); err != nil {
		t.Fatalf("seed base items: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close sqlite after seed: %v", err)
	}

	if err := store.SetFavoriteState(context.Background(), userID, itemID, true); err != nil {
		t.Fatalf("set favorite with strict schema: %v", err)
	}

	db, err = sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open sqlite for verify: %v", err)
	}
	defer db.Close()

	var (
		isFavorite            int
		playCount             int
		playbackPositionTicks int64
		played                int
	)
	if err := db.QueryRow(
		`SELECT IsFavorite, PlayCount, PlaybackPositionTicks, Played FROM UserData WHERE UserId = ? AND ItemId = ?`,
		userID,
		itemID,
	).Scan(&isFavorite, &playCount, &playbackPositionTicks, &played); err != nil {
		t.Fatalf("query favorite state with strict schema: %v", err)
	}
	if isFavorite != 1 {
		t.Fatalf("IsFavorite = %d, want 1", isFavorite)
	}
	if playCount != 0 || playbackPositionTicks != 0 || played != 0 {
		t.Fatalf("seeded playback columns = (%d, %d, %d), want (0, 0, 0)", playCount, playbackPositionTicks, played)
	}
}

func openStrictFavoriteTestStore(t *testing.T) (*Store, string) {
	t.Helper()

	dbPath := filepath.Join(t.TempDir(), "userstate-strict.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open strict sqlite db: %v", err)
	}

	schema := `
CREATE TABLE UserData (
	ItemId TEXT NOT NULL,
	UserId TEXT NOT NULL,
	CustomDataKey TEXT NOT NULL,
	AudioStreamIndex INTEGER NULL,
	IsFavorite INTEGER NOT NULL DEFAULT 0,
	LastPlayedDate TEXT NULL,
	Likes INTEGER NULL,
	PlayCount INTEGER NOT NULL,
	PlaybackPositionTicks INTEGER NOT NULL,
	Played INTEGER NOT NULL,
	Rating REAL NULL,
	SubtitleStreamIndex INTEGER NULL,
	RetentionDate TEXT NULL,
	UNIQUE(ItemId, UserId, CustomDataKey)
);`
	if _, err := db.Exec(schema); err != nil {
		t.Fatalf("create strict schema: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close strict sqlite db: %v", err)
	}

	store, err := Open(dbPath)
	if err != nil {
		t.Fatalf("open strict store: %v", err)
	}
	t.Cleanup(func() {
		_ = store.Close()
	})
	return store, dbPath
}
