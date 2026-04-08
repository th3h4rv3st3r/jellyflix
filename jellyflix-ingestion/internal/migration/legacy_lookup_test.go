package migration

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/jellyflix/jellyflix-ingestion/internal/config"
)

func TestLegacyLookupTranslatesRuntimePathAndFindsLegacyID(t *testing.T) {
	t.Helper()

	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "legacy.db")

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer db.Close()

	if _, err := db.Exec(`
		CREATE TABLE BaseItems (
			Id TEXT PRIMARY KEY,
			Path TEXT NOT NULL
		);
		INSERT INTO BaseItems (Id, Path) VALUES ('episode-1', '/media/series/TV Shows/Yu-Gi-Oh! GX (2004)/Season 01/Episode 01.mp4');
	`); err != nil {
		t.Fatalf("seed legacy db: %v", err)
	}

	cfg := &config.Config{
		MoviesRoot: "/media/movies/Movies",
		SeriesRoot: "/media/series/TV Shows",
		Migration: config.MigrationConfig{
			LegacyLibraryDB:  dbPath,
			LegacyMoviesRoot: "/media/filmes/Movies",
			LegacySeriesRoot: "/media/series/TV Shows",
		},
	}

	lookup, err := openLegacyItemIDLookup(cfg)
	if err != nil {
		t.Fatalf("open lookup: %v", err)
	}
	defer lookup.Close()

	itemID, err := lookup.FindByRuntimePath(context.Background(), "/media/series/TV Shows/Yu-Gi-Oh! GX (2004)/Season 01/Episode 01.mp4")
	if err != nil {
		t.Fatalf("lookup item id: %v", err)
	}
	if itemID != "episode-1" {
		t.Fatalf("expected legacy item id episode-1, got %q", itemID)
	}
}

func TestRebasePathRejectsPathsOutsideRoot(t *testing.T) {
	t.Helper()

	if _, ok := rebasePath("/media/movies/Movies/../series/TV Shows/file.mp4", "/media/movies/Movies", "/runtime/movies/Movies"); ok {
		t.Fatalf("expected outside-root path to be rejected")
	}
}
