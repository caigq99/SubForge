package session

import (
	"context"
	"database/sql"
	"encoding/hex"
	"strings"
	"testing"
	"time"

	"github.com/caigq99/SubForge/internal/storage"
)

type testClock struct{ now time.Time }

func (c *testClock) Now() time.Time { return c.now }

func testSessionDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.Migrate(context.Background(), db, storage.DefaultMigrations); err != nil {
		db.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestSessionLifecycleAndHashStorage(t *testing.T) {
	db := testSessionDB(t)
	clock := &testClock{now: time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)}
	svc := NewWithOptions(db, Options{Now: clock.Now, Lifetime: time.Hour})
	created, err := svc.Create(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(created.Token) < 43 || strings.ContainsAny(created.Token, "+/=") {
		t.Fatalf("token is not URL-safe 256-bit material: %q", created.Token)
	}
	var stored string
	if err := db.QueryRow(`SELECT session_hash FROM sessions WHERE id=?`, created.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored == created.Token || strings.Contains(stored, created.Token) {
		t.Fatal("database contains raw session token")
	}
	if _, err := hex.DecodeString(stored); err != nil || len(stored) != 64 {
		t.Fatalf("session hash=%q", stored)
	}
	if _, err := svc.Validate(context.Background(), created.Token); err != nil {
		t.Fatalf("validate before expiry: %v", err)
	}
	if err := svc.Revoke(context.Background(), created.Token); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Validate(context.Background(), created.Token); err != ErrInvalid {
		t.Fatalf("revoked validation=%v", err)
	}

	second, err := svc.Create(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	clock.now = clock.now.Add(time.Hour)
	if _, err := svc.Validate(context.Background(), second.Token); err != ErrInvalid {
		t.Fatalf("expired validation=%v", err)
	}
}
