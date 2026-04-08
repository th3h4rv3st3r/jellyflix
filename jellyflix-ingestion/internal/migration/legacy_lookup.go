package migration

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"

	"github.com/jellyflix/jellyflix-ingestion/internal/config"
)

type legacyItemIDLookup struct {
	db              *sql.DB
	runtimeMovies   string
	runtimeSeries   string
	legacyMovies    string
	legacySeries    string
}

func openLegacyItemIDLookup(cfg *config.Config) (*legacyItemIDLookup, error) {
	dbPath := strings.TrimSpace(cfg.Migration.LegacyLibraryDB)
	if dbPath == "" {
		return nil, nil
	}

	db, err := sql.Open("sqlite", "file:"+dbPath+"?mode=ro&immutable=1&_busy_timeout=5000")
	if err != nil {
		return nil, fmt.Errorf("open legacy library db %s: %w", dbPath, err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	return &legacyItemIDLookup{
		db:            db,
		runtimeMovies: normalizeSlashPath(cfg.MoviesRoot),
		runtimeSeries: normalizeSlashPath(cfg.SeriesRoot),
		legacyMovies:  normalizeSlashPath(cfg.Migration.LegacyMoviesRoot),
		legacySeries:  normalizeSlashPath(cfg.Migration.LegacySeriesRoot),
	}, nil
}

func (l *legacyItemIDLookup) Close() error {
	if l == nil || l.db == nil {
		return nil
	}
	return l.db.Close()
}

func (l *legacyItemIDLookup) FindByRuntimePath(ctx context.Context, runtimePath string) (string, error) {
	if l == nil || l.db == nil {
		return "", nil
	}

	legacyPath := l.translateRuntimePath(runtimePath)
	if legacyPath == "" {
		return "", nil
	}

	row := l.db.QueryRowContext(
		ctx,
		`SELECT Id
		   FROM BaseItems
		  WHERE COALESCE(Path, '') = ?
		  LIMIT 1`,
		legacyPath,
	)

	var itemID string
	switch err := row.Scan(&itemID); {
	case errors.Is(err, sql.ErrNoRows):
		return "", nil
	case err != nil:
		return "", fmt.Errorf("query legacy item id by path %s: %w", legacyPath, err)
	default:
		return strings.TrimSpace(itemID), nil
	}
}

func (l *legacyItemIDLookup) translateRuntimePath(runtimePath string) string {
	runtimePath = normalizeSlashPath(runtimePath)
	switch {
	case runtimePath == "", l.runtimeMovies == "", l.legacyMovies == "":
	case isWithinRoot(runtimePath, l.runtimeMovies):
		if translated, ok := rebasePath(runtimePath, l.runtimeMovies, l.legacyMovies); ok {
			return translated
		}
	}

	switch {
	case runtimePath == "", l.runtimeSeries == "", l.legacySeries == "":
	case isWithinRoot(runtimePath, l.runtimeSeries):
		if translated, ok := rebasePath(runtimePath, l.runtimeSeries, l.legacySeries); ok {
			return translated
		}
	}

	return ""
}

func rebasePath(candidate, fromRoot, toRoot string) (string, bool) {
	candidate = normalizeSlashPath(candidate)
	fromRoot = normalizeSlashPath(fromRoot)
	toRoot = normalizeSlashPath(toRoot)

	relative, err := filepath.Rel(fromRoot, candidate)
	if err != nil {
		return "", false
	}
	relative = filepath.ToSlash(relative)
	if relative == "." || relative == ".." || strings.HasPrefix(relative, "../") {
		return "", false
	}
	return normalizeSlashPath(filepath.Join(toRoot, relative)), true
}

func normalizeSlashPath(value string) string {
	return filepath.ToSlash(filepath.Clean(strings.TrimSpace(value)))
}
