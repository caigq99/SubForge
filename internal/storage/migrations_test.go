package storage

import (
	"context"
	"strings"
	"testing"
)

func TestMigrationsEmptyUpgradeAndRepeat(t *testing.T) {
	db, err := Open(t.TempDir() + "/migrations.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	migrations := []Migration{
		{Version: 2, Name: "add second", SQL: `ALTER TABLE migration_data ADD COLUMN second TEXT`},
		{Version: 1, Name: "create data", SQL: `CREATE TABLE migration_data (value TEXT NOT NULL)`},
	}
	if err := Migrate(ctx, db, migrations); err != nil {
		t.Fatal(err)
	}
	var versions string
	if err := db.QueryRow(`SELECT group_concat(version, ',') FROM (SELECT version FROM schema_migrations ORDER BY version)`).Scan(&versions); err != nil {
		t.Fatal(err)
	}
	if versions != "1,2" {
		t.Fatalf("versions = %q, want 1,2", versions)
	}
	if _, err := db.Exec(`INSERT INTO migration_data (value, second) VALUES ('preserved', 'yes')`); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, db, migrations); err != nil {
		t.Fatal(err)
	}
	var value string
	if err := db.QueryRow(`SELECT value FROM migration_data`).Scan(&value); err != nil {
		t.Fatal(err)
	}
	if value != "preserved" {
		t.Fatalf("value = %q", value)
	}
}

func TestMigrationsFailureRollsBackAndCanResume(t *testing.T) {
	db, err := Open(t.TempDir() + "/migrations.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	base := Migration{Version: 1, Name: "base", SQL: `CREATE TABLE migration_data (value TEXT NOT NULL)`}
	broken := Migration{Version: 2, Name: "broken step", SQL: `CREATE TABLE should_rollback (value TEXT); THIS IS INVALID`}
	err = Migrate(ctx, db, []Migration{base, broken})
	if err == nil || !strings.Contains(err.Error(), "version 2") || !strings.Contains(err.Error(), "broken step") {
		t.Fatalf("error = %v", err)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE version = 2`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("failed version recorded: %d", count)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='should_rollback'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatal("failed DDL was not rolled back")
	}
	if _, err := db.Exec(`INSERT INTO migration_data (value) VALUES ('prior remains')`); err != nil {
		t.Fatalf("prior migration missing: %v", err)
	}
	broken.SQL = `CREATE TABLE should_rollback (value TEXT)`
	if err := Migrate(ctx, db, []Migration{base, broken}); err != nil {
		t.Fatalf("resume: %v", err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE version = 2`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("repaired version recorded %d times", count)
	}
}

func TestMigrationsRejectInvalidManifest(t *testing.T) {
	db, err := Open(t.TempDir() + "/migrations.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	manifests := [][]Migration{
		{{Version: 1, Name: "first", SQL: `CREATE TABLE should_not_run (value TEXT)`}, {Version: 1, Name: "duplicate", SQL: `SELECT 1`}},
		{{Version: 0, Name: "zero", SQL: `SELECT 1`}},
		{{Version: -1, Name: "negative", SQL: `SELECT 1`}},
		{{Version: 1, Name: " ", SQL: `SELECT 1`}},
		{{Version: 1, Name: "missing sql", SQL: " "}},
	}
	for i, migrations := range manifests {
		if err := Migrate(context.Background(), db, migrations); err == nil {
			t.Errorf("manifest %d accepted", i)
		}
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='should_not_run'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatal("invalid manifest executed SQL")
	}
}

func TestMigrationsRejectUnknownAppliedVersion(t *testing.T) {
	db, err := Open(t.TempDir() + "/migrations.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := Migrate(context.Background(), db, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO schema_migrations (version, name) VALUES (99, 'future')`); err != nil {
		t.Fatal(err)
	}
	err = Migrate(context.Background(), db, []Migration{{Version: 1, Name: "known", SQL: `SELECT 1`}})
	if err == nil || !strings.Contains(err.Error(), "version 99") {
		t.Fatalf("error = %v, want version 99", err)
	}
}
