package storage

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestShareTokenLifecycleAndStorageSecurity(t *testing.T) {
	db := openDefaultSchema(t)
	defer db.Close()
	ctx := context.Background()
	collection, err := CreateCollection(ctx, db, Collection{Name: "share"})
	if err != nil {
		t.Fatal(err)
	}
	createdTokens := map[string]bool{}
	for i := 0; i < 12; i++ {
		created, err := CreateShareToken(ctx, db, collection.ID, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(created.Token) != base64.RawURLEncoding.EncodedLen(shareTokenBytes) || strings.ContainsAny(created.Token, "+/=") {
			t.Fatalf("unexpected token format: length=%d", len(created.Token))
		}
		decoded, err := base64.RawURLEncoding.DecodeString(created.Token)
		if err != nil || len(decoded)*8 < 128 {
			t.Fatalf("token entropy/encoding invalid: bytes=%d err=%v", len(decoded), err)
		}
		if createdTokens[created.Token] {
			t.Fatal("duplicate token generated")
		}
		createdTokens[created.Token] = true
		var stored string
		if err := db.QueryRow(`SELECT token_hash FROM share_tokens WHERE id=?`, created.ID).Scan(&stored); err != nil {
			t.Fatal(err)
		}
		digest := sha256.Sum256([]byte(created.Token))
		if stored != hex.EncodeToString(digest[:]) || stored == created.Token {
			t.Fatal("database did not contain the SHA-256 token digest")
		}
		validated, err := ValidateShareToken(ctx, db, created.Token)
		if err != nil || validated.ID != created.ID {
			t.Fatalf("validate created token: %+v %v", validated, err)
		}
		items, err := ListShareTokens(ctx, db, collection.ID)
		if err != nil || len(items) != i+1 {
			t.Fatalf("list: count=%d err=%v", len(items), err)
		}
		encoded, _ := json.Marshal(items)
		if strings.Contains(string(encoded), created.Token) || strings.Contains(string(encoded), stored) || strings.Contains(string(encoded), "tokenHash") {
			t.Fatal("list exposed token material")
		}
		if err := RevokeCollectionShareToken(ctx, db, collection.ID, created.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := ValidateShareToken(ctx, db, created.Token); !errors.Is(err, ErrShareTokenInvalid) {
			t.Fatalf("revoked token error=%v", err)
		}
	}
}

func TestShareTokenExpiryAndInvalidErrorsAreIndistinguishable(t *testing.T) {
	db := openDefaultSchema(t)
	defer db.Close()
	ctx := context.Background()
	collection, err := CreateCollection(ctx, db, Collection{Name: "expiry"})
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	expires := base.Add(time.Second)
	created, err := createShareToken(ctx, db, collection.ID, &expires, func() time.Time { return base }, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := validateShareToken(ctx, db, created.Token, func() time.Time { return expires }); !errors.Is(err, ErrShareTokenInvalid) {
		t.Fatalf("expired token error=%v", err)
	}
	unknown := strings.Repeat("A", len(created.Token))
	_, unknownErr := ValidateShareToken(ctx, db, unknown)
	_, malformedErr := ValidateShareToken(ctx, db, "bad")
	if unknownErr.Error() != malformedErr.Error() || unknownErr.Error() != ErrShareTokenInvalid.Error() {
		t.Fatalf("invalid-token errors differ: unknown=%v malformed=%v", unknownErr, malformedErr)
	}
	if _, err := createShareToken(ctx, db, collection.ID, &base, func() time.Time { return base }, rand.Reader); err == nil {
		t.Fatal("past expiry accepted")
	}
}
