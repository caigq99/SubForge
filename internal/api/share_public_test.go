package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/caigq99/SubForge/internal/storage"
)

func TestPublicShareHTTPPermissionMatrix(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "public-share.db")
	h, closeDB := testedHandler(t, dbPath)
	defer closeDB()
	db, err := storage.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()

	first, err := storage.CreateCollection(ctx, db, storage.Collection{Name: "first-management-name"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := storage.CreateCollection(ctx, db, storage.Collection{Name: "second-management-name"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := storage.PublishSnapshot(ctx, db, first.ID, storage.SnapshotProducerClash, "proxies:\n  - name: first\n", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.PublishSnapshot(ctx, db, first.ID, storage.SnapshotProducerV2RayN, "Zmlyc3Q=\n", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.PublishSnapshot(ctx, db, second.ID, storage.SnapshotProducerClash, "proxies:\n  - name: second\n", nil); err != nil {
		t.Fatal(err)
	}

	valid, err := storage.CreateShareToken(ctx, db, first.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	revoked, err := storage.CreateShareToken(ctx, db, first.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.RevokeShareToken(ctx, db, revoked.ID); err != nil {
		t.Fatal(err)
	}
	expired, err := storage.CreateShareToken(ctx, db, first.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	expiredDigest := sha256.Sum256([]byte(expired.Token))
	if _, err := db.Exec(`UPDATE share_tokens SET expires_at=? WHERE token_hash=?`, time.Now().UTC().Add(-time.Minute).Format(time.RFC3339Nano), hex.EncodeToString(expiredDigest[:])); err != nil {
		t.Fatal(err)
	}

	for _, format := range []string{"clash", "v2rayn"} {
		response := publicShareRequest(t, h, http.MethodGet, "/share/"+valid.Token+"/"+format, "")
		if response.Code != http.StatusOK {
			t.Fatalf("valid %s status=%d body=%s", format, response.Code, response.Body)
		}
		wantType := "application/yaml; charset=utf-8"
		wantBody := "proxies:\n  - name: first\n"
		if format == "v2rayn" {
			wantType = "text/plain; charset=utf-8"
			wantBody = "Zmlyc3Q=\n"
		}
		if response.Header().Get("Content-Type") != wantType || response.Body.String() != wantBody {
			t.Fatalf("valid %s type=%q body=%q", format, response.Header().Get("Content-Type"), response.Body.String())
		}
		assertPublicShareHeaders(t, response)
	}

	invalidResponses := make([]*httptest.ResponseRecorder, 0, 5)
	for _, token := range []string{"bad-token", strings.Repeat("A", len(valid.Token)), revoked.Token, expired.Token} {
		invalidResponses = append(invalidResponses, publicShareRequest(t, h, http.MethodGet, "/share/"+token+"/clash", ""))
	}
	invalidResponses = append(invalidResponses, publicShareRequest(t, h, http.MethodGet, "/share/"+valid.Token+"/missing", ""))
	for i, response := range invalidResponses {
		if response.Code != http.StatusNotFound {
			t.Fatalf("invalid response %d status=%d body=%s", i, response.Code, response.Body)
		}
		if i > 0 && response.Body.String() != invalidResponses[0].Body.String() {
			t.Fatalf("invalid response %d body=%q differs from %q", i, response.Body.String(), invalidResponses[0].Body.String())
		}
		body := response.Body.String()
		for _, secret := range []string{valid.Token, revoked.Token, expired.Token, first.Name, second.Name, fmt.Sprint(first.ID), fmt.Sprint(second.ID), "internal", "nodes"} {
			if strings.Contains(body, secret) {
				t.Fatalf("invalid response %d leaks %q: %s", i, secret, body)
			}
		}
		assertPublicShareHeaders(t, response)
	}

	otherToken, err := storage.CreateShareToken(ctx, db, second.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	otherResponse := publicShareRequest(t, h, http.MethodGet, "/share/"+otherToken.Token+"/clash", "")
	if otherResponse.Code != http.StatusOK || !strings.Contains(otherResponse.Body.String(), "second") || strings.Contains(otherResponse.Body.String(), "first") {
		t.Fatalf("token collection isolation status=%d body=%q", otherResponse.Code, otherResponse.Body.String())
	}

	post := publicShareRequest(t, h, http.MethodPost, "/share/"+valid.Token+"/clash", "")
	if post.Code != http.StatusMethodNotAllowed || post.Header().Get("Allow") != "GET, HEAD" {
		t.Fatalf("405 status=%d allow=%q body=%s", post.Code, post.Header().Get("Allow"), post.Body)
	}
	assertPublicShareHeaders(t, post)

	get := publicShareRequest(t, h, http.MethodGet, "/share/"+valid.Token+"/clash", "")
	etag := get.Header().Get("ETag")
	if etag == "" {
		t.Fatal("valid response has no ETag")
	}
	conditional := publicShareRequest(t, h, http.MethodGet, "/share/"+valid.Token+"/clash", etag)
	if conditional.Code != http.StatusNotModified || conditional.Body.Len() != 0 || conditional.Header().Get("ETag") != etag {
		t.Fatalf("304 status=%d etag=%q body=%q", conditional.Code, conditional.Header().Get("ETag"), conditional.Body.String())
	}
	assertPublicShareHeaders(t, conditional)
	head := publicShareRequest(t, h, http.MethodHead, "/share/"+valid.Token+"/clash", "")
	if head.Code != http.StatusOK || head.Body.Len() != 0 || head.Header().Get("ETag") != etag || head.Header().Get("Content-Length") != fmt.Sprint(len("proxies:\n  - name: first\n")) {
		t.Fatalf("HEAD status=%d headers=%v body=%q", head.Code, head.Header(), head.Body.String())
	}
	assertPublicShareHeaders(t, head)
}

func publicShareRequest(t *testing.T, h http.Handler, method, path, etag string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	recorder := httptest.NewRecorder()
	h.ServeHTTP(recorder, req)
	return recorder
}

func assertPublicShareHeaders(t *testing.T, response *httptest.ResponseRecorder) {
	t.Helper()
	if response.Header().Get("Cache-Control") != "private, no-cache" {
		t.Fatalf("Cache-Control=%q", response.Header().Get("Cache-Control"))
	}
	if response.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("Referrer-Policy=%q", response.Header().Get("Referrer-Policy"))
	}
	if response.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("X-Content-Type-Options=%q", response.Header().Get("X-Content-Type-Options"))
	}
}
