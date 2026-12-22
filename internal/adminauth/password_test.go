package adminauth

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/caigq99/SubForge/internal/storage"
)

func testService(t *testing.T) (*Service, *sql.DB) {
	t.Helper()
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := storage.Migrate(context.Background(), db, storage.DefaultMigrations); err != nil {
		t.Fatal(err)
	}
	return NewWithParameters(db, Parameters{MemoryKiB: 8 * 1024, Time: 1, Threads: 1}), db
}

func TestPasswordLifecycleAndStorage(t *testing.T) {
	ctx := context.Background()
	s, db := testService(t)
	const password = "correct horse"
	if err := s.SetInitial(ctx, password); err != nil {
		t.Fatal(err)
	}
	if err := s.Verify(ctx, password); err != nil {
		t.Fatalf("verify correct password: %v", err)
	}
	if err := s.Verify(ctx, "wrong password"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("wrong password error = %v", err)
	}
	var stored string
	if err := db.QueryRow(`SELECT value FROM settings WHERE key=?`, PasswordSettingKey).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored == password || strings.Contains(stored, password) {
		t.Fatal("database contains plaintext password")
	}
	if _, err := parsePHC(stored); err != nil {
		t.Fatalf("stored PHC invalid: %v", err)
	}
	if err := s.Change(ctx, "wrong password", "new secure password"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("change with wrong old password = %v", err)
	}
	if err := s.Change(ctx, password, "new secure password"); err != nil {
		t.Fatal(err)
	}
	if err := s.Verify(ctx, password); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("old password after change = %v", err)
	}
	if err := s.Verify(ctx, "new secure password"); err != nil {
		t.Fatalf("new password: %v", err)
	}
}

func TestPasswordPHCSaltAndTampering(t *testing.T) {
	s, _ := testService(t)
	first, err := s.hash("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.hash("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatal("same password produced identical hashes")
	}
	parsed, err := parsePHC(first)
	if err != nil {
		t.Fatal(err)
	}
	if !verify(first, "correct horse") {
		t.Fatal("PHC round trip failed")
	}
	for _, bad := range []string{
		first + "x",
		strings.Replace(first, "m=8192", "m=999999999", 1),
		strings.Replace(first, "t=1", "t=999", 1),
		strings.Replace(first, "p=1", "p=99", 1),
		"$argon2id$v=19$m=65536,t=3,p=2$YWJj$YWJj",
	} {
		if verify(bad, "correct horse") {
			t.Fatalf("accepted tampered PHC: %q", bad)
		}
	}
	if len(parsed.salt) != saltLength || len(parsed.key) != keyLength {
		t.Fatal("unexpected decoded PHC lengths")
	}
}

func TestSetInitialAndPasswordLength(t *testing.T) {
	s, _ := testService(t)
	if err := s.SetInitial(context.Background(), "short"); !errors.Is(err, ErrPasswordTooShort) {
		t.Fatalf("short password error = %v", err)
	}
	if err := s.SetInitial(context.Background(), "correct horse"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetInitial(context.Background(), "another password"); !errors.Is(err, ErrAlreadyConfigured) {
		t.Fatalf("second initial set = %v", err)
	}
}
