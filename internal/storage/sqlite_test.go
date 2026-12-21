package storage

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestSQLitePragmasOnConnection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "subforge.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	ctx := context.Background()
	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	assertPragma := func(name string, want any) {
		t.Helper()
		var got any
		if err := conn.QueryRowContext(ctx, "PRAGMA "+name).Scan(&got); err != nil {
			t.Fatalf("read PRAGMA %s: %v", name, err)
		}
		if got != want {
			t.Errorf("PRAGMA %s = %v (%T), want %v (%T)", name, got, got, want, want)
		}
	}
	assertPragma("journal_mode", "wal")
	assertPragma("foreign_keys", int64(1))
	assertPragma("busy_timeout", int64(busyTimeoutMS))
}

func TestSQLitePragmasRepeatedOpenReadWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shared.db")
	first, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	second, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()

	if _, err := first.Exec(`CREATE TABLE check_data (value TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := second.Exec(`INSERT INTO check_data (value) VALUES ('ok')`); err != nil {
		t.Fatal(err)
	}
	var got string
	if err := first.QueryRow(`SELECT value FROM check_data`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != "ok" {
		t.Fatalf("stored value = %q, want ok", got)
	}
}

func TestSQLitePragmasInvalidPath(t *testing.T) {
	parentFile := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(parentFile, []byte("file"), 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := Open(filepath.Join(parentFile, "database.db"))
	if err == nil {
		if db != nil {
			_ = db.Close()
		}
		t.Fatal("Open succeeded with a file as the parent directory")
	}
	if _, err := Open(""); err == nil {
		t.Fatal("Open succeeded with an empty path")
	}
}
