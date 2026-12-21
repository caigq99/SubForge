package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/caigq99/SubForge/internal/storage"
)

func testedHandler(t *testing.T, path string) (http.Handler, func()) {
	t.Helper()
	db, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = storage.Migrate(context.Background(), db, storage.DefaultMigrations); err != nil {
		db.Close()
		t.Fatal(err)
	}
	return NewHandlerWithDeps("test", nil, db), func() { _ = db.Close() }
}
func subRequest(t *testing.T, h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}
func decodeSub(t *testing.T, r *httptest.ResponseRecorder) storage.Subscription {
	t.Helper()
	var s storage.Subscription
	if err := json.Unmarshal(r.Body.Bytes(), &s); err != nil {
		t.Fatalf("decode subscription: %v: %s", err, r.Body.String())
	}
	return s
}

func TestSubscriptionCRUD(t *testing.T) {
	path := filepath.Join(t.TempDir(), "subs.db")
	h, closeDB := testedHandler(t, path)
	remote := subRequest(t, h, http.MethodPost, "/api/subscriptions", `{"name":" remote ","sourceType":"remote","url":"https://example.test/sub?token=secret","parseOptions":{"format":"auto","nested":{"x":1}}}`)
	if remote.Code != 201 {
		t.Fatalf("remote create status=%d body=%s", remote.Code, remote.Body)
	}
	r := decodeSub(t, remote)
	if r.ID != 1 || r.Name != "remote" || r.Enabled != true || r.Content != nil || r.CreatedAt != r.UpdatedAt || string(r.ParseOptions) != `{"format":"auto","nested":{"x":1}}` {
		t.Fatalf("remote=%+v options=%s", r, r.ParseOptions)
	}
	remoteID := r.ID
	text := subRequest(t, h, http.MethodPost, "/api/subscriptions", `{"name":"text","sourceType":"text","content":"node-list","enabled":false}`)
	if text.Code != 201 {
		t.Fatalf("text create=%d %s", text.Code, text.Body)
	}
	tx := decodeSub(t, text)
	if tx.Enabled || tx.URL != nil || tx.ParseOptions == nil || string(tx.ParseOptions) != "{}" {
		t.Fatalf("text=%+v", tx)
	}
	list := subRequest(t, h, "GET", "/api/subscriptions", "")
	var rows []storage.Subscription
	if err := json.Unmarshal(list.Body.Bytes(), &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].ID != remoteID || rows[1].ID != tx.ID {
		t.Fatalf("list=%+v", rows)
	}
	get := subRequest(t, h, "GET", "/api/subscriptions/1", "")
	if get.Code != 200 || decodeSub(t, get).ID != remoteID {
		t.Fatalf("get=%d %s", get.Code, get.Body)
	}
	updated := subRequest(t, h, "PUT", "/api/subscriptions/1", `{"name":"remote-to-text","sourceType":"text","content":"changed","parseOptions":{"x":true}}`)
	if updated.Code != 200 {
		t.Fatalf("update=%d %s", updated.Code, updated.Body)
	}
	u := decodeSub(t, updated)
	if u.URL != nil || u.Content == nil || *u.Content != "changed" || !u.Enabled || u.UpdatedAt <= u.CreatedAt {
		t.Fatalf("updated=%+v", u)
	}
	back := subRequest(t, h, "PUT", "/api/subscriptions/1", `{"name":"back","sourceType":"remote","url":"https://example.test/next","enabled":false}`)
	if back.Code != 200 {
		t.Fatalf("reverse update=%d %s", back.Code, back.Body)
	}
	b := decodeSub(t, back)
	if b.Content != nil || b.URL == nil || b.Enabled {
		t.Fatalf("reverse=%+v", b)
	}
	closeDB()
	h, closeDB = testedHandler(t, path)
	defer closeDB()
	persisted := subRequest(t, h, "GET", "/api/subscriptions/1", "")
	if persisted.Code != 200 || decodeSub(t, persisted).Name != "back" {
		t.Fatalf("persisted=%d %s", persisted.Code, persisted.Body)
	}
	del := subRequest(t, h, "DELETE", "/api/subscriptions/1", "")
	if del.Code != 204 || del.Body.Len() != 0 {
		t.Fatalf("delete=%d %q", del.Code, del.Body.String())
	}
	for i := 0; i < 2; i++ {
		missing := subRequest(t, h, "GET", "/api/subscriptions/1", "")
		if missing.Code != 404 {
			t.Fatalf("missing GET=%d", missing.Code)
		}
	}
	if subRequest(t, h, "DELETE", "/api/subscriptions/1", "").Code != 404 {
		t.Fatal("second delete did not return 404")
	}
}

func TestSubscriptionValidation(t *testing.T) {
	h, closeDB := testedHandler(t, filepath.Join(t.TempDir(), "subs.db"))
	defer closeDB()
	cases := []struct {
		name, body  string
		status      int
		code, field string
		secret      string
	}{
		{"empty-name", `{"name":" ","sourceType":"text","content":"x"}`, 400, "validation_error", "name", ""},
		{"long-name", `{"name":"` + strings.Repeat("a", 129) + `","sourceType":"text","content":"x"}`, 400, "validation_error", "name", ""},
		{"source", `{"name":"x","sourceType":"bad","content":"x"}`, 400, "validation_error", "sourceType", ""},
		{"missing-url", `{"name":"x","sourceType":"remote"}`, 400, "validation_error", "url", ""},
		{"bad-url", `{"name":"x","sourceType":"remote","url":"ftp://host.test/?token=SECRET_SENTINEL"}`, 400, "validation_error", "url", "SECRET_SENTINEL"},
		{"hostless-url", `{"name":"x","sourceType":"remote","url":"https:///path?token=SECRET_SENTINEL"}`, 400, "validation_error", "url", "SECRET_SENTINEL"},
		{"remote-content", `{"name":"x","sourceType":"remote","url":"https://host.test","content":"CONTENT_SECRET_SENTINEL"}`, 400, "validation_error", "content", "CONTENT_SECRET_SENTINEL"},
		{"missing-content", `{"name":"x","sourceType":"text"}`, 400, "validation_error", "content", ""},
		{"text-url", `{"name":"x","sourceType":"text","url":"https://host.test","content":"x"}`, 400, "validation_error", "url", ""},
		{"options-array", `{"name":"x","sourceType":"text","content":"x","parseOptions":[]}`, 400, "validation_error", "parseOptions", ""},
		{"unknown", `{"name":"x","sourceType":"text","content":"x","extra":true}`, 400, "invalid_json", "extra", ""},
		{"malformed", `{"name":`, 400, "invalid_json", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := subRequest(t, h, "POST", "/api/subscriptions", tc.body)
			if r.Code != tc.status {
				t.Fatalf("status=%d body=%s", r.Code, r.Body)
			}
			var got apiError
			if err := json.Unmarshal(r.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if got.Error.Code != tc.code || got.Error.Field != tc.field {
				t.Fatalf("error=%+v", got.Error)
			}
			if tc.secret != "" && strings.Contains(r.Body.String(), tc.secret) {
				t.Fatalf("response leaked secret: %s", r.Body)
			}
		})
	}
	for _, path := range []string{"/api/subscriptions/nope", "/api/subscriptions/0"} {
		r := subRequest(t, h, "GET", path, "")
		if r.Code != 400 {
			t.Errorf("%s=%d", path, r.Code)
		}
	}
	if r := subRequest(t, h, "PUT", "/api/subscriptions/999", `{"name":"missing","sourceType":"text","content":"x"}`); r.Code != 404 {
		t.Errorf("missing update=%d", r.Code)
	}
	if r := subRequest(t, h, "POST", "/api/subscriptions", `{"name":"dupe","sourceType":"text","content":"x"}`); r.Code != 201 {
		t.Fatal(r.Code)
	}
	if r := subRequest(t, h, "POST", "/api/subscriptions", `{"name":"dupe","sourceType":"text","content":"y"}`); r.Code != 409 {
		t.Errorf("duplicate=%d", r.Code)
	}
	if r := subRequest(t, h, "POST", "/api/subscriptions", `{"name":"other","sourceType":"text","content":"x"}`); r.Code != 201 {
		t.Fatal(r.Code)
	}
	if r := subRequest(t, h, "PUT", "/api/subscriptions/2", `{"name":"dupe","sourceType":"text","content":"x"}`); r.Code != 409 {
		t.Errorf("update conflict=%d", r.Code)
	}
	if r := subRequest(t, h, "POST", "/api/subscriptions", `{"name":"disabled","sourceType":"text","content":"x","enabled":false}`); r.Code != 201 {
		t.Fatal(r.Code)
	}
	if r := subRequest(t, h, "PUT", "/api/subscriptions/3", `{"name":"disabled-renamed","sourceType":"text","content":"x"}`); r.Code != 200 || decodeSub(t, r).Enabled {
		t.Errorf("omitted enabled did not preserve false: status=%d body=%s", r.Code, r.Body)
	}

	if r := subRequest(t, h, "PATCH", "/api/subscriptions", `{}`); r.Code != 405 {
		t.Errorf("method=%d", r.Code)
	}
	badType := httptest.NewRequest("POST", "/api/subscriptions", bytes.NewBufferString(`{}`))
	badType.Header.Set("Content-Type", "text/plain")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, badType)
	if rec.Code != 415 {
		t.Errorf("content type=%d", rec.Code)
	}
	big := `{"name":"big","sourceType":"text","content":"` + strings.Repeat("a", maxSubscriptionRequestBytes) + `"}`
	if r := subRequest(t, h, "POST", "/api/subscriptions", big); r.Code != 413 {
		t.Errorf("oversize=%d", r.Code)
	}
}

func TestSubscriptionRoutesWithoutDatabase(t *testing.T) {
	if r := subRequest(t, NewHandler("test"), "GET", "/api/subscriptions", ""); r.Code != 503 {
		t.Fatalf("status=%d", r.Code)
	}
}
