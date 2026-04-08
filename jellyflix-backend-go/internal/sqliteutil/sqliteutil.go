package sqliteutil

import (
	"database/sql"
	"fmt"
	"runtime"
	"strings"

	_ "modernc.org/sqlite"
)

type OpenOptions struct {
	ReadOnly      bool
	Immutable     bool
	BusyTimeoutMS int
	JournalMode   string
	Synchronous   string
	MaxOpenConns  int
	MaxIdleConns  int
}

func Open(path string, options OpenOptions) (*sql.DB, error) {
	db, err := sql.Open("sqlite", DSN(path, options))
	if err != nil {
		return nil, err
	}

	maxOpen := options.MaxOpenConns
	if maxOpen <= 0 {
		maxOpen = 1
	}
	maxIdle := options.MaxIdleConns
	if maxIdle <= 0 {
		maxIdle = 1
	}

	db.SetMaxOpenConns(maxOpen)
	db.SetMaxIdleConns(maxIdle)

	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, err
	}
	if _, err := db.Exec(`PRAGMA foreign_keys = ON`); err != nil {
		_ = db.Close()
		return nil, err
	}

	return db, nil
}

func DSN(path string, options OpenOptions) string {
	path = strings.TrimSpace(path)
	query := make([]string, 0, 6)

	if options.ReadOnly {
		query = append(query, "mode=ro")
		if options.Immutable {
			query = append(query, "immutable=1")
			if runtime.GOOS == "linux" {
				query = append(query, "vfs=unix-none")
			}
		}
	}

	if options.BusyTimeoutMS > 0 {
		query = append(query, fmt.Sprintf("_busy_timeout=%d", options.BusyTimeoutMS))
	}
	if journalMode := strings.TrimSpace(options.JournalMode); journalMode != "" {
		query = append(query, "_journal_mode="+journalMode)
	}
	if synchronous := strings.TrimSpace(options.Synchronous); synchronous != "" {
		query = append(query, "_synchronous="+synchronous)
	}

	if len(query) == 0 {
		return "file:" + path
	}

	return "file:" + path + "?" + strings.Join(query, "&")
}
