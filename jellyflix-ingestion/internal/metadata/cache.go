package metadata

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

const (
	maxMemoryCacheSize = 2000
	httpCacheTTL       = 30 * 24 * time.Hour
	aliasCacheTTL      = 90 * 24 * time.Hour
)

// Cache provides a two-tier cache (in-memory LRU + SQLite persistence)
// for TMDB HTTP responses, avoiding duplicate API calls across runs.
type Cache struct {
	db        *sql.DB
	mu        sync.Mutex
	memory    map[string]json.RawMessage
	aliasMemo map[string]AliasEntry
}

// AliasEntry stores a normalized TMDB resolution for repeated noisy queries.
type AliasEntry struct {
	MediaType      string
	NormalizedQuery string
	TmdbID         int
	CanonicalTitle string
	UpdatedAt      int64
}

// OpenCache opens or creates the HTTP response cache database.
func OpenCache(dbPath string) (*Cache, error) {
	dir := filepath.Dir(dbPath)
	if err := os.MkdirAll(dir, 0o775); err != nil {
		return nil, fmt.Errorf("create cache dir %s: %w", dir, err)
	}

	db, err := sql.Open("sqlite", dbPath+"?_journal_mode=WAL&_busy_timeout=5000")
	if err != nil {
		return nil, fmt.Errorf("open cache db: %w", err)
	}

	if err := migrateCache(db); err != nil {
		db.Close()
		return nil, err
	}
	if err := cleanupExpired(db); err != nil {
		db.Close()
		return nil, err
	}

	return &Cache{
		db:        db,
		memory:    make(map[string]json.RawMessage, 256),
		aliasMemo: make(map[string]AliasEntry, 256),
	}, nil
}

func cleanupExpired(db *sql.DB) error {
	now := time.Now().Unix()
	_, err := db.Exec(`DELETE FROM http_cache WHERE created_at < ?; DELETE FROM tmdb_alias_cache WHERE updated_at < ?`, now-int64(httpCacheTTL.Seconds()), now-int64(aliasCacheTTL.Seconds()))
	if err != nil {
		return fmt.Errorf("cleanup cache db: %w", err)
	}
	return nil
}

func migrateCache(db *sql.DB) error {
	_, err := db.Exec(`
		CREATE TABLE IF NOT EXISTS http_cache (
			cache_key     TEXT PRIMARY KEY,
			response_body TEXT NOT NULL,
			created_at    INTEGER NOT NULL
		);
		CREATE TABLE IF NOT EXISTS tmdb_alias_cache (
			alias_key        TEXT PRIMARY KEY,
			media_type       TEXT NOT NULL,
			normalized_query TEXT NOT NULL,
			tmdb_id          INTEGER NOT NULL,
			canonical_title  TEXT NOT NULL DEFAULT '',
			hits             INTEGER NOT NULL DEFAULT 0,
			created_at       INTEGER NOT NULL,
			updated_at       INTEGER NOT NULL
		)
	`)
	if err != nil {
		return fmt.Errorf("migrate cache db: %w", err)
	}
	return nil
}

// Get retrieves a cached response by key. Returns nil if not found.
func (c *Cache) Get(key string) json.RawMessage {
	c.mu.Lock()
	if v, ok := c.memory[key]; ok {
		c.mu.Unlock()
		return v
	}
	c.mu.Unlock()

	var body string
	var createdAt int64
	err := c.db.QueryRow(
		"SELECT response_body, created_at FROM http_cache WHERE cache_key = ?", key,
	).Scan(&body, &createdAt)
	if err == nil && time.Since(time.Unix(createdAt, 0)) > httpCacheTTL {
		_, _ = c.db.Exec("DELETE FROM http_cache WHERE cache_key = ?", key)
		return nil
	}
	if err != nil {
		return nil
	}

	raw := json.RawMessage(body)
	c.mu.Lock()
	if len(c.memory) > maxMemoryCacheSize {
		c.memory = make(map[string]json.RawMessage, 256)
	}
	c.memory[key] = raw
	c.mu.Unlock()

	return raw
}

// Set stores a response in both memory and SQLite.
func (c *Cache) Set(key string, data json.RawMessage) {
	c.mu.Lock()
	if len(c.memory) > maxMemoryCacheSize {
		c.memory = make(map[string]json.RawMessage, 256)
	}
	c.memory[key] = data
	c.mu.Unlock()

	_, _ = c.db.Exec(
		"INSERT OR REPLACE INTO http_cache(cache_key, response_body, created_at) VALUES (?, ?, ?)",
		key, string(data), time.Now().Unix(),
	)
}

func aliasKey(mediaType, query string) string {
	normalized := strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(query)), " "))
	return mediaType + ":" + normalized
}

// GetAlias returns a previously learned TMDB alias for a noisy query.
func (c *Cache) GetAlias(mediaType, query string) (*AliasEntry, error) {
	key := aliasKey(mediaType, query)
	c.mu.Lock()
	if entry, ok := c.aliasMemo[key]; ok {
		c.mu.Unlock()
		return &entry, nil
	}
	c.mu.Unlock()

	var entry AliasEntry
	err := c.db.QueryRow(
		"SELECT media_type, normalized_query, tmdb_id, canonical_title, updated_at FROM tmdb_alias_cache WHERE alias_key = ?",
		key,
	).Scan(&entry.MediaType, &entry.NormalizedQuery, &entry.TmdbID, &entry.CanonicalTitle, &entry.UpdatedAt)
	if err == nil && time.Since(time.Unix(entry.UpdatedAt, 0)) > aliasCacheTTL {
		_, _ = c.db.Exec("DELETE FROM tmdb_alias_cache WHERE alias_key = ?", key)
		return nil, nil
	}
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}

	c.mu.Lock()
	c.aliasMemo[key] = entry
	c.mu.Unlock()
	_, _ = c.db.Exec("UPDATE tmdb_alias_cache SET hits = hits + 1, updated_at = ? WHERE alias_key = ?", time.Now().Unix(), key)
	return &entry, nil
}

// SetAlias stores a successful query -> TMDB resolution mapping.
func (c *Cache) SetAlias(mediaType, query string, tmdbID int, canonicalTitle string) {
	if strings.TrimSpace(query) == "" || tmdbID <= 0 {
		return
	}
	key := aliasKey(mediaType, query)
	normalized := strings.TrimPrefix(key, mediaType+":")
	entry := AliasEntry{MediaType: mediaType, NormalizedQuery: normalized, TmdbID: tmdbID, CanonicalTitle: strings.TrimSpace(canonicalTitle), UpdatedAt: time.Now().Unix()}
	c.mu.Lock()
	c.aliasMemo[key] = entry
	c.mu.Unlock()
	_, _ = c.db.Exec(
		`INSERT INTO tmdb_alias_cache(alias_key, media_type, normalized_query, tmdb_id, canonical_title, hits, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, 0, ?, ?)
		 ON CONFLICT(alias_key) DO UPDATE SET tmdb_id=excluded.tmdb_id, canonical_title=excluded.canonical_title, updated_at=excluded.updated_at`,
		key, mediaType, normalized, tmdbID, strings.TrimSpace(canonicalTitle), time.Now().Unix(), time.Now().Unix(),
	)
}

// Close closes the cache database.
func (c *Cache) Close() error {
	if c.db != nil {
		return c.db.Close()
	}
	return nil
}
