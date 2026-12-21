package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/caigq99/SubForge/internal/storage"
)

func doCollectionRequest(t *testing.T, h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decodeCollection(t *testing.T, response *httptest.ResponseRecorder) storage.Collection {
	t.Helper()
	var collection storage.Collection
	if err := json.Unmarshal(response.Body.Bytes(), &collection); err != nil {
		t.Fatalf("decode collection: %v: %s", err, response.Body.String())
	}
	return collection
}

func createTestSubscription(t *testing.T, h http.Handler, name string) int64 {
	t.Helper()
	r := subRequest(t, h, http.MethodPost, "/api/subscriptions", fmt.Sprintf(`{"name":%q,"sourceType":"text","content":"nodes"}`, name))
	if r.Code != http.StatusCreated {
		t.Fatalf("create subscription: %d %s", r.Code, r.Body)
	}
	return decodeSub(t, r).ID
}

func TestCollectionCRUDPersistenceAndCascade(t *testing.T) {
	path := filepath.Join(t.TempDir(), "collections.db")
	h, closeDB := testedHandler(t, path)
	db, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	sub1 := createTestSubscription(t, h, "source-one")
	sub2 := createTestSubscription(t, h, "source-two")
	if _, err := db.Exec(`INSERT INTO files(name,content) VALUES('file-one','nodes')`); err != nil {
		t.Fatal(err)
	}
	created := doCollectionRequest(t, h, http.MethodPost, "/api/collections", fmt.Sprintf(`{"name":"mixed","config":{"operators":[]},"sources":[{"type":"subscription","subscriptionId":%d,"options":{"tag":"first"}},{"type":"file","fileId":1},{"type":"subscription","subscriptionId":%d}]}`, sub1, sub2))
	if created.Code != http.StatusCreated {
		t.Fatalf("create=%d %s", created.Code, created.Body)
	}
	c := decodeCollection(t, created)
	if c.CreatedAt != c.UpdatedAt || string(c.Config) != `{"operators":[]}` || len(c.Sources) != 3 {
		t.Fatalf("created=%+v config=%s", c, c.Config)
	}
	for i, source := range c.Sources {
		if source.Position != i {
			t.Fatalf("source %d position=%d", i, source.Position)
		}
	}
	if c.Sources[0].SubscriptionID == nil || *c.Sources[0].SubscriptionID != sub1 || c.Sources[0].FileID != nil || string(c.Sources[0].Options) != `{"tag":"first"}` {
		t.Fatalf("source 0=%+v", c.Sources[0])
	}
	if c.Sources[1].Type != "file" || c.Sources[1].FileID == nil || *c.Sources[1].FileID != 1 || c.Sources[1].SubscriptionID != nil || string(c.Sources[1].Options) != "{}" {
		t.Fatalf("source 1=%+v", c.Sources[1])
	}
	list := doCollectionRequest(t, h, http.MethodGet, "/api/collections", "")
	var listed []storage.Collection
	if list.Code != 200 || json.Unmarshal(list.Body.Bytes(), &listed) != nil || len(listed) != 1 || listed[0].ID != c.ID {
		t.Fatalf("list=%d %s", list.Code, list.Body)
	}
	updated := doCollectionRequest(t, h, http.MethodPut, fmt.Sprintf("/api/collections/%d", c.ID), fmt.Sprintf(`{"name":"mixed","config":{"operators":[{"type":"sort","version":1}]},"sources":[{"type":"subscription","subscriptionId":%d},{"type":"subscription","subscriptionId":%d,"options":{"new":true}}]}`, sub2, sub1))
	if updated.Code != 200 {
		t.Fatalf("update=%d %s", updated.Code, updated.Body)
	}
	u := decodeCollection(t, updated)
	if u.UpdatedAt <= c.UpdatedAt || len(u.Sources) != 2 || u.Sources[0].Position != 0 || *u.Sources[0].SubscriptionID != sub2 || *u.Sources[1].SubscriptionID != sub1 || string(u.Sources[1].Options) != `{"new":true}` || string(u.Config) != `{"operators":[{"type":"sort","version":1}]}` {
		t.Fatalf("updated=%+v", u)
	}
	closeDB()
	h, closeDB = testedHandler(t, path)
	persisted := doCollectionRequest(t, h, http.MethodGet, fmt.Sprintf("/api/collections/%d", c.ID), "")
	if persisted.Code != 200 {
		t.Fatalf("persisted=%d %s", persisted.Code, persisted.Body)
	}
	p := decodeCollection(t, persisted)
	if len(p.Sources) != 2 || p.Sources[0].Position != 0 || *p.Sources[0].SubscriptionID != sub2 || *p.Sources[1].SubscriptionID != sub1 {
		t.Fatalf("persisted sources=%+v", p.Sources)
	}
	if doCollectionRequest(t, h, http.MethodDelete, fmt.Sprintf("/api/collections/%d", c.ID), "").Code != 204 {
		t.Fatal("delete failed")
	}
	for _, method := range []string{http.MethodGet, http.MethodDelete} {
		if r := doCollectionRequest(t, h, method, fmt.Sprintf("/api/collections/%d", c.ID), ""); r.Code != 404 {
			t.Errorf("%s after delete=%d", method, r.Code)
		}
	}
	var sources int
	if err := db.QueryRow(`SELECT COUNT(*) FROM collection_sources WHERE collection_id=?`, c.ID).Scan(&sources); err != nil || sources != 0 {
		t.Fatalf("cascade sources=%d err=%v", sources, err)
	}
	closeDB()
}

func TestCollectionTransactionsAndValidation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "validation.db")
	h, closeDB := testedHandler(t, path)
	defer closeDB()
	db, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	sub1 := createTestSubscription(t, h, "one")
	sub2 := createTestSubscription(t, h, "two")
	base := doCollectionRequest(t, h, http.MethodPost, "/api/collections", fmt.Sprintf(`{"name":"base","sources":[{"type":"subscription","subscriptionId":%d}]}`, sub1))
	if base.Code != 201 {
		t.Fatal(base.Code, base.Body)
	}
	original := decodeCollection(t, base)
	badUpdate := doCollectionRequest(t, h, http.MethodPut, fmt.Sprintf("/api/collections/%d", original.ID), fmt.Sprintf(`{"name":"base","config":{"operators":[{"type":"dedupe","version":1}]},"sources":[{"type":"subscription","subscriptionId":%d},{"type":"subscription","subscriptionId":99999}]}`, sub2))
	assertCollectionError(t, badUpdate, 400, "validation_error", "sources[1]")
	still := decodeCollection(t, doCollectionRequest(t, h, http.MethodGet, fmt.Sprintf("/api/collections/%d", original.ID), ""))
	if string(still.Config) != "{}" || len(still.Sources) != 1 || *still.Sources[0].SubscriptionID != sub1 {
		t.Fatalf("failed update changed collection: %+v", still)
	}
	badCreate := doCollectionRequest(t, h, http.MethodPost, "/api/collections", fmt.Sprintf(`{"name":"rolled-back","sources":[{"type":"subscription","subscriptionId":%d},{"type":"file","fileId":0}]}`, sub1))
	assertCollectionError(t, badCreate, 400, "validation_error", "sources[1].fileId")
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM collections WHERE name='rolled-back'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("failed create rows=%d err=%v", count, err)
	}
	missingReference := doCollectionRequest(t, h, http.MethodPost, "/api/collections", fmt.Sprintf(`{"name":"missing-ref","sources":[{"type":"subscription","subscriptionId":%d},{"type":"file","fileId":99999}]}`, sub1))
	assertCollectionError(t, missingReference, 400, "validation_error", "sources[1]")
	if err := db.QueryRow(`SELECT COUNT(*) FROM collections WHERE name='missing-ref'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("missing-reference create rows=%d err=%v", count, err)
	}
	if r := doCollectionRequest(t, h, http.MethodPost, "/api/collections", `{"name":"base"}`); r.Code != 409 {
		t.Fatalf("duplicate create=%d %s", r.Code, r.Body)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM collections WHERE name='base'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("conflicting create left rows=%d err=%v", count, err)
	}
	if r := doCollectionRequest(t, h, http.MethodPut, fmt.Sprintf("/api/collections/%d", original.ID), `{"name":"base","config":{},"sources":[]}`); r.Code != 200 {
		t.Fatalf("same-name update=%d", r.Code)
	}
	other := doCollectionRequest(t, h, http.MethodPost, "/api/collections", `{"name":"other"}`)
	otherID := decodeCollection(t, other).ID
	if r := doCollectionRequest(t, h, http.MethodPut, fmt.Sprintf("/api/collections/%d", otherID), `{"name":"base"}`); r.Code != 409 {
		t.Fatalf("update conflict=%d", r.Code)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM collections WHERE id=? AND name='other'`, otherID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("conflicting update changed row count=%d err=%v", count, err)
	}
}

func TestCollectionValidationMatrix(t *testing.T) {
	h, closeDB := testedHandler(t, filepath.Join(t.TempDir(), "matrix.db"))
	defer closeDB()
	subID := createTestSubscription(t, h, "valid")
	cases := []struct{ name, body, field string }{
		{"empty-name", `{"name":" "}`, "name"},
		{"config-array", `{"name":"x","config":[]}`, "config"},
		{"sources-null", `{"name":"x","sources":null}`, "sources"},
		{"bad-type", `{"name":"x","sources":[{"type":"nope","subscriptionId":1}]}`, "sources[0].type"},
		{"both-ids", `{"name":"x","sources":[{"type":"subscription","subscriptionId":1,"fileId":1}]}`, "sources[0].fileId"},
		{"zero-id", `{"name":"x","sources":[{"type":"subscription","subscriptionId":0}]}`, "sources[0].subscriptionId"},
		{"negative-id", `{"name":"x","sources":[{"type":"file","fileId":-1}]}`, "sources[0].fileId"},
		{"repeat", fmt.Sprintf(`{"name":"x","sources":[{"type":"subscription","subscriptionId":%d},{"type":"subscription","subscriptionId":%d}]}`, subID, subID), "sources"},
		{"options-array", `{"name":"x","sources":[{"type":"subscription","subscriptionId":1,"options":[]}]}`, "sources[0].options"},
		{"unknown", `{"name":"x","extra":true}`, "extra"},
		{"malformed", `{"name":`, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := doCollectionRequest(t, h, http.MethodPost, "/api/collections", tc.body)
			code := "validation_error"
			field := tc.field
			if tc.name == "unknown" || tc.name == "malformed" {
				code = "invalid_json"
			}
			assertCollectionError(t, r, 400, code, field)
		})
	}
	if r := doCollectionRequest(t, h, http.MethodPost, "/api/collections", `{"name":"defaulted"}`); r.Code != 201 {
		t.Fatal(r.Code, r.Body)
	} else {
		c := decodeCollection(t, r)
		if c.Sources == nil || len(c.Sources) != 0 || string(c.Config) != "{}" {
			t.Fatalf("defaults=%+v config=%s", c, c.Config)
		}
	}
	tooMany := make([]storage.CollectionSource, storage.MaxCollectionSources+1)
	for i := range tooMany {
		id := int64(i + 1)
		tooMany[i] = storage.CollectionSource{Type: "subscription", SubscriptionID: &id}
	}
	if err := storage.ValidateCollection(&storage.Collection{Name: "many", Sources: tooMany}); err == nil {
		t.Fatal("sources over limit accepted")
	}
	for _, path := range []string{"/api/collections/not-an-id", "/api/collections/0"} {
		assertCollectionError(t, doCollectionRequest(t, h, http.MethodGet, path, ""), 400, "invalid_id", "id")
	}
	if r := doCollectionRequest(t, h, http.MethodPatch, "/api/collections", `{}`); r.Code != 405 {
		t.Errorf("method=%d", r.Code)
	}
	badType := httptest.NewRequest(http.MethodPost, "/api/collections", strings.NewReader(`{}`))
	badType.Header.Set("Content-Type", "text/plain")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, badType)
	if rec.Code != 415 {
		t.Errorf("content type=%d", rec.Code)
	}
	big := `{"name":"x","config":{"x":"` + strings.Repeat("x", maxCollectionRequestBytes) + `"}}`
	if r := doCollectionRequest(t, h, http.MethodPost, "/api/collections", big); r.Code != 413 {
		t.Errorf("oversize=%d", r.Code)
	}
	if r := doCollectionRequest(t, NewHandler("test"), http.MethodGet, "/api/collections", ""); r.Code != 503 {
		t.Errorf("nil db=%d", r.Code)
	}
}

func TestCollectionStorageLimits(t *testing.T) {
	id := int64(1)
	if err := storage.ValidateCollection(&storage.Collection{Name: "config-limit", Config: json.RawMessage(`{"x":"` + strings.Repeat("x", storage.MaxCollectionConfigBytes) + `"}`)}); err == nil {
		t.Fatal("config over limit accepted")
	}
	if err := storage.ValidateCollection(&storage.Collection{Name: "options-limit", Sources: []storage.CollectionSource{{Type: "subscription", SubscriptionID: &id, Options: json.RawMessage(`{"x":"` + strings.Repeat("x", storage.MaxCollectionOptionsBytes) + `"}`)}}}); err == nil {
		t.Fatal("options over limit accepted")
	}
}

func assertCollectionError(t *testing.T, r *httptest.ResponseRecorder, status int, code, field string) {
	t.Helper()
	if r.Code != status {
		t.Fatalf("status=%d want=%d body=%s", r.Code, status, r.Body)
	}
	var got apiError
	if err := json.Unmarshal(r.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Error.Code != code || got.Error.Field != field {
		t.Fatalf("error=%+v want code=%s field=%s", got.Error, code, field)
	}
}
