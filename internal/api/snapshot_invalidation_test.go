package api

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/caigq99/SubForge/internal/storage"
)

func TestConfigurationWritesRebuildOnlyAffectedCollection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "invalidation.db")
	h, closeDB := testedHandler(t, path)
	defer closeDB()
	ctx := context.Background()
	db, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	sub := subRequest(t, h, http.MethodPost, "/api/subscriptions", `{"name":"sub","sourceType":"text","content":"http://user:pass@one.example.invalid:8080#one"}`)
	if sub.Code != http.StatusCreated {
		t.Fatalf("subscription create=%d %s", sub.Code, sub.Body)
	}
	subID := decodeSub(t, sub).ID
	created := doCollectionRequest(t, h, http.MethodPost, "/api/collections", fmt.Sprintf(`{"name":"affected","sources":[{"type":"subscription","subscriptionId":%d}]}`, subID))
	if created.Code != http.StatusCreated {
		t.Fatalf("collection create=%d %s", created.Code, created.Body)
	}
	collectionID := decodeCollection(t, created).ID
	unrelated := doCollectionRequest(t, h, http.MethodPost, "/api/collections", `{"name":"unrelated"}`)
	if unrelated.Code != http.StatusCreated {
		t.Fatalf("unrelated create=%d %s", unrelated.Code, unrelated.Body)
	}
	unrelatedID := decodeCollection(t, unrelated).ID
	assertSnapshotVersion(t, ctx, db, collectionID, 1)
	assertSnapshotVersion(t, ctx, db, unrelatedID, 1)

	updated := subRequest(t, h, http.MethodPut, fmt.Sprintf("/api/subscriptions/%d", subID), `{"name":"sub","sourceType":"text","content":"http://user:pass@two.example.invalid:8080#two"}`)
	if updated.Code != http.StatusOK {
		t.Fatalf("subscription update=%d %s", updated.Code, updated.Body)
	}
	assertSnapshotVersion(t, ctx, db, collectionID, 2)
	assertSnapshotVersion(t, ctx, db, unrelatedID, 1)
	current, err := storage.GetCurrentSnapshot(ctx, db, collectionID, storage.SnapshotProducerClash)
	if err != nil || !containsSnapshotText(current.Content, "two") {
		t.Fatalf("updated snapshot=%+v err=%v", current, err)
	}

	changed := doCollectionRequest(t, h, http.MethodPut, fmt.Sprintf("/api/collections/%d", collectionID), fmt.Sprintf(`{"name":"affected","config":{"operators":[{"type":"sort","version":1,"params":{}}]},"sources":[{"type":"subscription","subscriptionId":%d}]}`, subID))
	if changed.Code != http.StatusOK {
		t.Fatalf("collection update=%d %s", changed.Code, changed.Body)
	}
	assertSnapshotVersion(t, ctx, db, collectionID, 3)
	assertSnapshotVersion(t, ctx, db, unrelatedID, 1)

	file := doFileRequest(t, h, http.MethodPost, "/api/files", `{"name":"file-source","content":"http://user:pass@file-one.example.invalid:8080#file-one"}`)
	if file.Code != http.StatusCreated {
		t.Fatalf("file create=%d %s", file.Code, file.Body)
	}
	fileID := decodeFile(t, file).ID
	fileCollection := doCollectionRequest(t, h, http.MethodPost, "/api/collections", fmt.Sprintf(`{"name":"file-affected","sources":[{"type":"file","fileId":%d}]}`, fileID))
	if fileCollection.Code != http.StatusCreated {
		t.Fatalf("file collection create=%d %s", fileCollection.Code, fileCollection.Body)
	}
	fileCollectionID := decodeCollection(t, fileCollection).ID
	fileUpdate := doFileRequest(t, h, http.MethodPut, fmt.Sprintf("/api/files/%d", fileID), `{"name":"file-source","content":"http://user:pass@file-two.example.invalid:8080#file-two"}`)
	if fileUpdate.Code != http.StatusOK {
		t.Fatalf("file update=%d %s", fileUpdate.Code, fileUpdate.Body)
	}
	assertSnapshotVersion(t, ctx, db, fileCollectionID, 2)
	fileDelete := doFileRequest(t, h, http.MethodDelete, fmt.Sprintf("/api/files/%d", fileID), "")
	if fileDelete.Code != http.StatusNoContent {
		t.Fatalf("file delete=%d %s", fileDelete.Code, fileDelete.Body)
	}
	assertSnapshotVersion(t, ctx, db, fileCollectionID, 3)
}

func assertSnapshotVersion(t *testing.T, ctx context.Context, db *sql.DB, collectionID int64, want int) {
	t.Helper()
	for _, producer := range []storage.SnapshotProducer{storage.SnapshotProducerClash, storage.SnapshotProducerV2RayN} {
		snapshot, err := storage.GetCurrentSnapshot(ctx, db, collectionID, producer)
		if err != nil || snapshot.Version != want {
			t.Fatalf("collection=%d producer=%s snapshot=%+v err=%v want version=%d", collectionID, producer, snapshot, err, want)
		}
	}
}

func containsSnapshotText(content, text string) bool {
	return strings.Contains(content, text)
}
