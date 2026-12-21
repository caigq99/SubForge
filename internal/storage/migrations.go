package storage

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

// Migration describes one ordered, versioned schema change.
type Migration struct {
	Version int
	Name    string
	SQL     string
}

//go:embed schema_v1.sql
var schemaV1SQL string

// DefaultMigrations contains the application schema migrations.
var DefaultMigrations = []Migration{{Version: 1, Name: "entity_tables", SQL: schemaV1SQL}}

var migrationMu sync.Mutex

// Migrate applies every pending migration. Calls in this process are
// serialized so concurrent callers cannot apply the same migration twice.
func Migrate(ctx context.Context, db *sql.DB, migrations []Migration) error {
	if db == nil {
		return errors.New("run migrations: database is nil")
	}
	ordered, err := validateMigrations(migrations)
	if err != nil {
		return err
	}

	migrationMu.Lock()
	defer migrationMu.Unlock()

	if _, err := db.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version INTEGER PRIMARY KEY,
			name TEXT NOT NULL,
			applied_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`); err != nil {
		return errors.New("initialize migration version table")
	}

	rows, err := db.QueryContext(ctx, `SELECT version FROM schema_migrations`)
	if err != nil {
		return errors.New("read migration versions")
	}
	applied := make(map[int]struct{})
	for rows.Next() {
		var version int
		if err := rows.Scan(&version); err != nil {
			_ = rows.Close()
			return errors.New("read migration versions")
		}
		applied[version] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return errors.New("read migration versions")
	}
	if err := rows.Close(); err != nil {
		return errors.New("read migration versions")
	}

	known := make(map[int]struct{}, len(ordered))
	for _, migration := range ordered {
		known[migration.Version] = struct{}{}
	}
	for version := range applied {
		if _, exists := known[version]; !exists && version > 0 {
			return fmt.Errorf("database has unknown applied migration version %d", version)
		}
	}

	for _, migration := range ordered {
		if _, exists := applied[migration.Version]; exists {
			continue
		}
		if err := applyMigration(ctx, db, migration); err != nil {
			return fmt.Errorf("migration version %d (%s) failed", migration.Version, migration.Name)
		}
	}
	return nil
}

func validateMigrations(migrations []Migration) ([]Migration, error) {
	ordered := append([]Migration(nil), migrations...)
	seen := make(map[int]struct{}, len(ordered))
	for _, migration := range ordered {
		if migration.Version <= 0 {
			return nil, fmt.Errorf("invalid migration version %d: version must be positive", migration.Version)
		}
		if _, exists := seen[migration.Version]; exists {
			return nil, fmt.Errorf("duplicate migration version %d", migration.Version)
		}
		seen[migration.Version] = struct{}{}
		if strings.TrimSpace(migration.Name) == "" {
			return nil, fmt.Errorf("migration version %d has an empty name", migration.Version)
		}
		if strings.TrimSpace(migration.SQL) == "" {
			return nil, fmt.Errorf("migration version %d has empty SQL", migration.Version)
		}
	}
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].Version < ordered[j].Version })
	return ordered, nil
}

func applyMigration(ctx context.Context, db *sql.DB, migration Migration) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, migration.SQL); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO schema_migrations (version, name) VALUES (?, ?)`,
		migration.Version, migration.Name); err != nil {
		return err
	}
	return tx.Commit()
}
