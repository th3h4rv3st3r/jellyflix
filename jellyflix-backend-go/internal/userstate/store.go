package userstate

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"os"
	"strings"
	"time"

	"github.com/jellyflix/jellyflix-backend-go/internal/sqliteutil"
)

type Store struct {
	path string
	db   *sql.DB
}

const (
	writeDBMaxAttempts = 12
	writeDBBaseDelay   = 100 * time.Millisecond
	writeDBMaxDelay    = 750 * time.Millisecond
	writeDBBusyTimeout = 15000
)

func Open(path string) (*Store, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, nil
	}

	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("stat user state db: %w", err)
	}

	db, err := sqliteutil.Open(path, sqliteutil.OpenOptions{
		BusyTimeoutMS: writeDBBusyTimeout,
		JournalMode:   "WAL",
		Synchronous:   "NORMAL",
		MaxOpenConns:  1,
		MaxIdleConns:  1,
	})
	if err != nil {
		return nil, fmt.Errorf("open user state db: %w", err)
	}

	return &Store{path: path, db: db}, nil
}

func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func withReadOnlyDB[T any](ctx context.Context, store *Store, fn func(*sql.DB) (T, error)) (T, error) {
	var zero T

	if store == nil || store.db == nil {
		return zero, fmt.Errorf("user state db is not configured")
	}
	return fn(store.db)
}

func withWriteDB[T any](ctx context.Context, store *Store, fn func(*sql.DB) (T, error)) (T, error) {
	var zero T
	var lastErr error

	if store == nil || store.db == nil {
		return zero, fmt.Errorf("user state db is not configured")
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
