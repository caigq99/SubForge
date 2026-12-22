package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/caigq99/SubForge/internal/storage"
)

func TestShareTokenManagementAPI(t *testing.T) {
	db := openAPITestDB(t)
	defer db.Close()
	collection, err := storage.CreateCollection(context.Background(), db, storage.Collection{Name: "share-api"})
	if err != nil {
		t.Fatal(err)
	}
	h := NewHandlerWithDeps("test", nil, db)
	base := fmt.Sprintf("/api/collections/%d/share-tokens", collection.ID)
	created := doCollectionRequest(t, h, http.MethodPost, base, `{"expiresAt":"2099-01-01T00:00:00Z"}`)
	if created.Code != http.StatusCreated {
		t.Fatalf("create=%d %s", created.Code, created.Body)
	}
	var result struct {
		ID           int64  `json:"id"`
		CollectionID int64  `json:"collectionId"`
		Token        string `json:"token"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &result); err != nil || result.Token == "" || result.CollectionID != collection.ID {
		t.Fatalf("created response=%s err=%v", created.Body, err)
	}
	listed := request(t, h, http.MethodGet, base)
	if listed.Code != http.StatusOK || strings.Contains(listed.Body.String(), result.Token) || strings.Contains(listed.Body.String(), "token_hash") {
		t.Fatalf("list leaked token or failed: %d %s", listed.Code, listed.Body)
	}
	other, err := storage.CreateCollection(context.Background(), db, storage.Collection{Name: "other-share"})
	if err != nil {
		t.Fatal(err)
	}
	wrongCollection := request(t, h, http.MethodDelete, fmt.Sprintf("/api/collections/%d/share-tokens/%d", other.ID, result.ID))
	if wrongCollection.Code != http.StatusNotFound {
		t.Fatalf("cross-collection revoke=%d", wrongCollection.Code)
	}
	revoked := request(t, h, http.MethodDelete, fmt.Sprintf("%s/%d", base, result.ID))
	if revoked.Code != http.StatusNoContent {
		t.Fatalf("revoke=%d %s", revoked.Code, revoked.Body)
	}
	if _, err := storage.ValidateShareToken(context.Background(), db, result.Token); err != storage.ErrShareTokenInvalid {
		t.Fatalf("revoked token validates: %v", err)
	}
	past := doCollectionRequest(t, h, http.MethodPost, base, `{"expiresAt":"2000-01-01T00:00:00Z"}`)
	if past.Code != http.StatusBadRequest || !strings.Contains(past.Body.String(), `"code":"validation_error"`) {
		t.Fatalf("past expiry=%d %s", past.Code, past.Body)
	}
	missing := doCollectionRequest(t, h, http.MethodPost, "/api/collections/999999/share-tokens", `{}`)
	if missing.Code != http.StatusNotFound {
		t.Fatalf("missing collection=%d %s", missing.Code, missing.Body)
	}
}

func openAPITestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.Migrate(context.Background(), db, storage.DefaultMigrations); err != nil {
		t.Fatal(err)
	}
	return db
}
