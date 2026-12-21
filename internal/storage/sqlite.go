package storage

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strconv"

	_ "modernc.org/sqlite"
)

const busyTimeoutMS = 5000

// Open initializes a SQLite database with connection-local safety pragmas.
func Open(path string) (*sql.DB, error) {
	if path == "" {
		return nil, errors.New("open SQLite database: path must not be empty")
	}
	if path != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, errors.New("create SQLite database directory")
		}
	}

	dsn := sqliteDSN(path)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, errors.New("configure SQLite database")
	}
	// SQLite serializes writes. A single connection avoids write-lock churn and
	// keeps the plain :memory: database visible for the lifetime of the pool.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if err := db.PingContext(context.Background()); err != nil {
		_ = db.Close()
		return nil, errors.New("initialize SQLite database")
	}
	return db, nil
}

func sqliteDSN(path string) string {
	if path == ":memory:" {
		path = "file::memory:"
	} else {
		path = (&url.URL{Scheme: "file", Path: filepath.ToSlash(path)}).String()
	}
	query := url.Values{}
	query.Add("_pragma", "foreign_keys(1)")
	query.Add("_pragma", "busy_timeout("+strconv.Itoa(busyTimeoutMS)+")")
	query.Add("_pragma", "journal_mode(WAL)")
	return path + "?" + query.Encode()
}

// Ping adapts the database readiness check to api.ReadinessCheck.
func Ping(ctx context.Context, db *sql.DB) error {
	if db == nil {
		return errors.New("database is unavailable")
	}
	if err := db.PingContext(ctx); err != nil {
		return errors.New("database ping failed")
	}
	return nil
}
