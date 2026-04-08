package userstate

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func TestLoadFolderAggregatesCountsPlayedAndUnplayedDescendants(t *testing.T) {
	t.Parallel()

	dbPath := filepath.Join(t.TempDir(), "aggregate.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open sqlite db: %v", err)
	}

	schema := `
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
CREATE TABLE AncestorIds (
	ItemId TEXT NOT NULL,
	ParentItemId TEXT NOT NULL
);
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

	if _, err := db.Exec(`
INSERT INTO BaseItems (Id, Type, MediaType, Name, SeriesName, ParentId, SeriesId, RunTimeTicks, IsVirtualItem) VALUES
	('SERIES-1', 'MediaBrowser.Controller.Entities.TV.Series', 'Video', 'Series One', '', '', '', 0, 0),
	('SEASON-1', 'MediaBrowser.Controller.Entities.TV.Season', 'Video', 'Season 1', 'Series One', 'SERIES-1', 'SERIES-1', 0, 0),
	('EP-1', 'MediaBrowser.Controller.Entities.TV.Episode', 'Video', 'Episode 1', 'Series One', 'SEASON-1', 'SERIES-1', 1000, 0),
	('EP-2', 'MediaBrowser.Controller.Entities.TV.Episode', 'Video', 'Episode 2', 'Series One', 'SEASON-1', 'SERIES-1', 1000, 0);
INSERT INTO AncestorIds (ItemId, ParentItemId) VALUES
	('SEASON-1', 'SERIES-1'),
	('EP-1', 'SERIES-1'),
	('EP-2', 'SERIES-1'),
	('EP-1', 'SEASON-1'),
	('EP-2', 'SEASON-1');
INSERT INTO UserData (ItemId, UserId, CustomDataKey, PlayCount, PlaybackPositionTicks, Played) VALUES
	('EP-1', 'USER-1', 'ep1', 1, 0, 1),
	('EP-2', 'USER-1', 'ep2', 0, 0, 0);`); err != nil {
		t.Fatalf("seed data: %v", err)
	}

	if err := db.Close(); err != nil {
		t.Fatalf("close sqlite db: %v", err)
	}

	store, err := Open(dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	aggregates, err := store.LoadFolderAggregates(context.Background(), "USER-1", []string{"SERIES-1", "SEASON-1"})
	if err != nil {
		t.Fatalf("load folder aggregates: %v", err)
	}

	assertAggregate := func(parentID string) {
		t.Helper()

		aggregate, ok := aggregates[parentID]
		if !ok {
			t.Fatalf("missing aggregate for %s", parentID)
		}
		if aggregate.TotalItemCount != 2 {
			t.Fatalf("aggregate.TotalItemCount = %d, want 2", aggregate.TotalItemCount)
		}
		if aggregate.UnplayedItemCount != 1 {
			t.Fatalf("aggregate.UnplayedItemCount = %d, want 1", aggregate.UnplayedItemCount)
		}
		if aggregate.Played {
			t.Fatal("aggregate.Played = true, want false")
		}
		if aggregate.PlayedPercentage == nil || *aggregate.PlayedPercentage != 50 {
			t.Fatalf("aggregate.PlayedPercentage = %+v, want 50", aggregate.PlayedPercentage)
		}
	}

	assertAggregate("SERIES-1")
	assertAggregate("SEASON-1")
}
