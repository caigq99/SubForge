package api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/caigq99/SubForge/internal/storage"
)

type previewPayload struct {
	Preview bool `json:"preview"`
	Nodes   []struct {
		Name     string         `json:"name"`
		Protocol string         `json:"protocol"`
		Server   string         `json:"server"`
		Port     int            `json:"port"`
		Auth     map[string]any `json:"auth"`
	} `json:"nodes"`
	Outputs []struct {
		Target string `json:"target"`
	} `json:"outputs"`
}

func TestPreviewSuccessIsRedactedAndHasNoSideEffects(t *testing.T) {
	path := filepath.Join(t.TempDir(), "preview.db")
	h, closeDB := testedHandler(t, path)
	defer closeDB()
	sub := subRequest(t, h, http.MethodPost, "/api/subscriptions", `{"name":"source","sourceType":"text","content":"http://preview-user:preview-secret@example.invalid:443#preview"}`)
	if sub.Code != http.StatusCreated {
		t.Fatalf("subscription=%d %s", sub.Code, sub.Body)
	}
	subID := decodeSub(t, sub).ID
	created := doCollectionRequest(t, h, http.MethodPost, "/api/collections", fmt.Sprintf(`{"name":"preview","sources":[{"type":"subscription","subscriptionId":%d}]}`, subID))
	if created.Code != http.StatusCreated {
		t.Fatalf("collection=%d %s", created.Code, created.Body)
	}
	collectionID := decodeCollection(t, created).ID

	db, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	before := snapshotState(t, db, collectionID)
	beforeRows := tableCounts(t, db)
	response := doCollectionRequest(t, h, http.MethodPost, fmt.Sprintf("/api/collections/%d/preview", collectionID), `{}`)
	if response.Code != http.StatusOK {
		t.Fatalf("preview=%d %s", response.Code, response.Body)
	}
	var got previewPayload
	if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if !got.Preview || len(got.Nodes) != 1 || len(got.Outputs) != 2 {
		t.Fatalf("payload=%s", response.Body)
	}
	if got.Nodes[0].Name != "preview" || got.Nodes[0].Server != "example.invalid" || got.Nodes[0].Port != 443 {
		t.Fatalf("node=%+v", got.Nodes[0])
	}
	body := response.Body.String()
	for _, secret := range []string{"preview-user", "preview-secret"} {
		if strings.Contains(body, secret) {
			t.Fatalf("preview leaked %q: %s", secret, body)
		}
	}
	after := snapshotState(t, db, collectionID)
	if !bytes.Equal(before, after) {
		t.Fatalf("snapshot state changed\nbefore=%s\nafter=%s", before, after)
	}
	if got := tableCounts(t, db); !reflect.DeepEqual(got, beforeRows) {
		t.Fatalf("table counts changed: before=%v after=%v", beforeRows, got)
	}
}

func TestPreviewPipelineAndExpansionErrorsAreStructured(t *testing.T) {
	path := filepath.Join(t.TempDir(), "preview-errors.db")
	h, closeDB := testedHandler(t, path)
	defer closeDB()
	sub := subRequest(t, h, http.MethodPost, "/api/subscriptions", `{"name":"source","sourceType":"text","content":"http://user:secret@example.invalid:8080#node"}`)
	subID := decodeSub(t, sub).ID
	badPipeline := doCollectionRequest(t, h, http.MethodPost, "/api/collections", fmt.Sprintf(`{"name":"bad-pipeline","config":{"operators":[{"type":"rename","version":1,"params":{"mode":"replace","pattern":".*","replacement":""}}]},"sources":[{"type":"subscription","subscriptionId":%d}]}`, subID))
	if badPipeline.Code != http.StatusCreated {
		t.Fatalf("create pipeline=%d %s", badPipeline.Code, badPipeline.Body)
	}
	id := decodeCollection(t, badPipeline).ID
	response := doCollectionRequest(t, h, http.MethodPost, fmt.Sprintf("/api/collections/%d/preview", id), `{}`)
	assertPreviewError(t, response, http.StatusUnprocessableEntity, "preview_pipeline_failed", "pipeline", "rename")
	if strings.Contains(response.Body.String(), "secret") {
		t.Fatalf("pipeline error leaked secret: %s", response.Body)
	}

	missing := doCollectionRequest(t, h, http.MethodPost, "/api/collections/99999/preview", `{}`)
	assertPreviewError(t, missing, http.StatusNotFound, "not_found", "", "")
}

func TestPreviewRejectsInvalidOverride(t *testing.T) {
	path := filepath.Join(t.TempDir(), "preview-override.db")
	h, closeDB := testedHandler(t, path)
	defer closeDB()
	created := doCollectionRequest(t, h, http.MethodPost, "/api/collections", `{"name":"preview","sources":[]}`)
	id := decodeCollection(t, created).ID
	response := doCollectionRequest(t, h, http.MethodPost, fmt.Sprintf("/api/collections/%d/preview", id), `{"operators":[{"type":"not-supported","version":1}]}`)
	assertCollectionError(t, response, http.StatusBadRequest, "validation_error", "operators[0].type")
	unknown := doCollectionRequest(t, h, http.MethodPost, fmt.Sprintf("/api/collections/%d/preview", id), `{"config":{}}`)
	assertCollectionError(t, unknown, http.StatusBadRequest, "invalid_json", "config")
}

func TestPreviewExpansionErrorIsStructured(t *testing.T) {
	path := filepath.Join(t.TempDir(), "preview-expand.db")
	h, closeDB := testedHandler(t, path)
	defer closeDB()
	sub := subRequest(t, h, http.MethodPost, "/api/subscriptions", `{"name":"remote","sourceType":"remote","url":"http://127.0.0.1:1/blocked"}`)
	if sub.Code != http.StatusCreated {
		t.Fatalf("subscription=%d %s", sub.Code, sub.Body)
	}
	subID := decodeSub(t, sub).ID
	created := doCollectionRequest(t, h, http.MethodPost, "/api/collections", fmt.Sprintf(`{"name":"expand-error","sources":[{"type":"subscription","subscriptionId":%d}]}`, subID))
	if created.Code != http.StatusCreated {
		t.Fatalf("collection=%d %s", created.Code, created.Body)
	}
	id := decodeCollection(t, created).ID
	response := doCollectionRequest(t, h, http.MethodPost, fmt.Sprintf("/api/collections/%d/preview", id), `{}`)
	assertPreviewError(t, response, http.StatusUnprocessableEntity, "preview_expand_failed", "expand", "subscription")
	if strings.Contains(response.Body.String(), "127.0.0.1") {
		t.Fatalf("expansion error leaked URL: %s", response.Body)
	}
}

func TestPreviewRequiresSessionAndCSRF(t *testing.T) {
	db := authTestDB(t)
	h := NewHandlerWithDepsAndAuth("test", nil, db, AuthOptions{Enabled: true})
	unauthorized := authRequestWithCSRF(h, http.MethodPost, "/api/collections/1/preview", `{}`, nil, "")
	if unauthorized.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized=%d %s", unauthorized.Code, unauthorized.Body)
	}
	login := authRequest(h, http.MethodPost, "/api/auth/login", `{"password":"correct horse battery staple"}`, nil)
	if login.Code != http.StatusOK {
		t.Fatalf("login=%d %s", login.Code, login.Body)
	}
	cookie := login.Result().Cookies()[0]
	withoutCSRF := authRequestWithCSRF(h, http.MethodPost, "/api/collections/1/preview", `{}`, cookie, "")
	if withoutCSRF.Code != http.StatusForbidden {
		t.Fatalf("csrf=%d %s", withoutCSRF.Code, withoutCSRF.Body)
	}
}

func snapshotState(t *testing.T, db *sql.DB, collectionID int64) []byte {
	t.Helper()
	var rows []struct {
		Producer string
		Version  int
		Content  string
	}
	for _, producer := range []storage.SnapshotProducer{storage.SnapshotProducerClash, storage.SnapshotProducerV2RayN} {
		snapshot, err := storage.GetCurrentSnapshot(context.Background(), db, collectionID, producer)
		if err != nil {
			t.Fatal(err)
		}
		rows = append(rows, struct {
			Producer string
			Version  int
			Content  string
		}{string(producer), snapshot.Version, snapshot.Content})
	}
	data, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func tableCounts(t *testing.T, db *sql.DB) map[string]int {
	t.Helper()
	counts := make(map[string]int)
	for _, table := range []string{"collections", "collection_sources", "snapshots"} {
		var count int
		if err := db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count); err != nil {
			t.Fatal(err)
		}
		counts[table] = count
	}
	return counts
}

func assertPreviewError(t *testing.T, response *httptest.ResponseRecorder, status int, code, stage, typ string) {
	t.Helper()
	if response.Code != status {
		t.Fatalf("status=%d body=%s", response.Code, response.Body)
	}
	var payload struct {
		Error struct{ Code, Stage, Type string } `json:"error"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Error.Code != code || payload.Error.Stage != stage || payload.Error.Type != typ {
		t.Fatalf("error=%s want code=%s stage=%s type=%s", response.Body, code, stage, typ)
	}
}
