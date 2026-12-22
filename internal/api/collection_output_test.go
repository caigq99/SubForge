package api

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/caigq99/SubForge/internal/storage"
)

func TestCollectionOutputHTTPContract(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "output.db")
	h, closeDB := testedHandler(t, dbPath)
	defer closeDB()
	db, err := storage.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	collection, err := storage.CreateCollection(ctx, db, storage.Collection{Name: "output"})
	if err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/api/collections/%d/output/clash", collection.ID)
	if response := request(t, h, http.MethodGet, path); response.Code != http.StatusConflict {
		t.Fatalf("missing snapshot status=%d body=%s", response.Code, response.Body)
	}
	if response := request(t, h, http.MethodGet, "/api/collections/99999/output/clash"); response.Code != http.StatusNotFound {
		t.Fatalf("missing collection status=%d body=%s", response.Code, response.Body)
	}
	if response := request(t, h, http.MethodGet, "/api/collections/nope/output/clash"); response.Code != http.StatusBadRequest {
		t.Fatalf("invalid id status=%d", response.Code)
	}
	if response := request(t, h, http.MethodGet, fmt.Sprintf("/api/collections/%d/output/other", collection.ID)); response.Code != http.StatusBadRequest {
		t.Fatalf("invalid format status=%d", response.Code)
	}
	if response := request(t, h, http.MethodPost, path); response.Code != http.StatusMethodNotAllowed || response.Header().Get("Allow") != "GET, HEAD" {
		t.Fatalf("method response=%d allow=%q", response.Code, response.Header().Get("Allow"))
	}

	oldContent := "proxies:\n  - name: old-complete\n"
	_, err = storage.PublishSnapshot(ctx, db, collection.ID, storage.SnapshotProducerClash, oldContent, nil)
	if err != nil {
		t.Fatal(err)
	}
	response := request(t, h, http.MethodGet, path)
	assertOutputResponse(t, response, http.StatusOK, "application/yaml; charset=utf-8", oldContent)
	oldETag := response.Header().Get("ETag")
	if oldETag == "" || strings.HasPrefix(oldETag, "W/") || response.Header().Get("Cache-Control") != "private, no-cache" {
		t.Fatalf("cache headers=%v", response.Header())
	}
	conditional := httptest.NewRequest(http.MethodGet, path, nil)
	conditional.Header.Set("If-None-Match", oldETag)
	notModified := httptest.NewRecorder()
	h.ServeHTTP(notModified, conditional)
	if notModified.Code != http.StatusNotModified || notModified.Body.Len() != 0 || notModified.Header().Get("ETag") != oldETag {
		t.Fatalf("conditional response=%d headers=%v body=%q", notModified.Code, notModified.Header(), notModified.Body.String())
	}
	head := request(t, h, http.MethodHead, path)
	if head.Code != http.StatusOK || head.Body.Len() != 0 || head.Header().Get("ETag") != oldETag || head.Header().Get("Content-Length") != fmt.Sprint(len(oldContent)) {
		t.Fatalf("HEAD response=%d headers=%v body=%q", head.Code, head.Header(), head.Body.String())
	}

	// A broken source would fail a rebuild; the published snapshot remains readable.
	brokenContent := "not a node"
	broken, err := storage.CreateSubscription(ctx, db, storage.Subscription{Name: "broken", SourceType: "text", Content: &brokenContent})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := storage.UpdateCollection(ctx, db, collection.ID, storage.Collection{Name: collection.Name, Sources: []storage.CollectionSource{{Type: "subscription", SubscriptionID: &broken.ID}}}); err != nil {
		t.Fatal(err)
	}
	if response := request(t, h, http.MethodGet, path); response.Code != http.StatusOK || response.Body.String() != oldContent {
		t.Fatalf("snapshot read unexpectedly rebuilt: status=%d body=%q", response.Code, response.Body.String())
	}
	if _, err := storage.PublishSnapshot(ctx, db, collection.ID, storage.SnapshotProducerClash, "proxies:\n  - name: new-complete\n", nil); err != nil {
		t.Fatal(err)
	}
	newResponse := request(t, h, http.MethodGet, path)
	if newResponse.Code != http.StatusOK || newResponse.Header().Get("ETag") == oldETag || !strings.Contains(newResponse.Body.String(), "new-complete") {
		t.Fatalf("new version response=%d etag=%q body=%q", newResponse.Code, newResponse.Header().Get("ETag"), newResponse.Body.String())
	}

	v2Content := "dm1lc3M6Ly9leGFtcGxl\n"
	if _, err := storage.PublishSnapshot(ctx, db, collection.ID, storage.SnapshotProducerV2RayN, v2Content, nil); err != nil {
		t.Fatal(err)
	}
	v2Response := request(t, h, http.MethodGet, fmt.Sprintf("/api/collections/%d/output/v2rayn", collection.ID))
	assertOutputResponse(t, v2Response, http.StatusOK, "text/plain; charset=utf-8", v2Content)
}

func TestCollectionOutputTwentyConcurrentReads(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "output-concurrent.db")
	h, closeDB := testedHandler(t, dbPath)
	defer closeDB()
	db, err := storage.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	collection, err := storage.CreateCollection(context.Background(), db, storage.Collection{Name: "parallel"})
	if err != nil {
		t.Fatal(err)
	}
	const content = "proxies:\n  - name: one-whole-version\n"
	if _, err := storage.PublishSnapshot(context.Background(), db, collection.ID, storage.SnapshotProducerClash, content, nil); err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/api/collections/%d/output/clash", collection.ID)
	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make(chan string, 20)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			recorder := httptest.NewRecorder()
			h.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
			if recorder.Code != http.StatusOK || recorder.Body.String() != content {
				errs <- fmt.Sprintf("status=%d etag=%q body=%q", recorder.Code, recorder.Header().Get("ETag"), recorder.Body.String())
			}
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}

	const nextContent = "proxies:\n  - name: another-whole-version\n"
	start = make(chan struct{})
	errs = make(chan string, 21)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			recorder := httptest.NewRecorder()
			h.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
			body := recorder.Body.String()
			if recorder.Code != http.StatusOK || (body != content && body != nextContent) {
				errs <- fmt.Sprintf("switch read status=%d etag=%q body=%q", recorder.Code, recorder.Header().Get("ETag"), body)
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		<-start
		if _, err := storage.PublishSnapshot(context.Background(), db, collection.ID, storage.SnapshotProducerClash, nextContent, nil); err != nil {
			errs <- fmt.Sprintf("publish during reads: %v", err)
		}
	}()
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}

func assertOutputResponse(t *testing.T, response *httptest.ResponseRecorder, status int, contentType, body string) {
	t.Helper()
	if response.Code != status {
		t.Fatalf("status=%d body=%s want=%d", response.Code, response.Body, status)
	}
	if response.Header().Get("Content-Type") != contentType {
		t.Fatalf("Content-Type=%q want=%q", response.Header().Get("Content-Type"), contentType)
	}
	if body != "" && response.Body.String() != body {
		t.Fatalf("body=%q want=%q", response.Body.String(), body)
	}
}
