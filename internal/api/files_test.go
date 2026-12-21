package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/caigq99/SubForge/internal/storage"
)

func doFileRequest(t *testing.T, h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func fileRawRequest(t *testing.T, h http.Handler, method, path string, body []byte, contentType string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decodeFile(t *testing.T, r *httptest.ResponseRecorder) storage.File {
	t.Helper()
	var f storage.File
	if err := json.Unmarshal(r.Body.Bytes(), &f); err != nil {
		t.Fatalf("decode file: %v: %s", err, r.Body.String())
	}
	return f
}

func assertFileError(t *testing.T, r *httptest.ResponseRecorder, status int, code, field string) {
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

func TestFileCRUDPersistenceAndContentRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "files.db")
	h, closeDB := testedHandler(t, path)
	body := `{"name":" source ","content":"  中文🙂\r\n` + strings.Repeat("long-line ", 4000) + `\n  "}`
	created := doFileRequest(t, h, http.MethodPost, "/api/files", body)
	if created.Code != http.StatusCreated {
		t.Fatalf("create=%d %s", created.Code, created.Body)
	}
	f := decodeFile(t, created)
	want := "  中文🙂\r\n" + strings.Repeat("long-line ", 4000) + "\n  "
	if f.ID != 1 || f.Name != "source" || f.Content != want || f.CreatedAt != f.UpdatedAt {
		t.Fatalf("created=%+v", f)
	}
	list := doFileRequest(t, h, http.MethodGet, "/api/files", "")
	var files []storage.File
	if list.Code != http.StatusOK || json.Unmarshal(list.Body.Bytes(), &files) != nil || len(files) != 1 || files[0].Content != want {
		t.Fatalf("list=%d %s", list.Code, list.Body)
	}
	get := doFileRequest(t, h, http.MethodGet, "/api/files/1", "")
	if get.Code != http.StatusOK || decodeFile(t, get).Content != want {
		t.Fatalf("get=%d %s", get.Code, get.Body)
	}
	updated := doFileRequest(t, h, http.MethodPut, "/api/files/1", `{"name":"changed","content":"\tnew\r\n"}`)
	if updated.Code != http.StatusOK || decodeFile(t, updated).Content != "\tnew\r\n" {
		t.Fatalf("update=%d %s", updated.Code, updated.Body)
	}
	closeDB()
	h, closeDB = testedHandler(t, path)
	defer closeDB()
	persisted := doFileRequest(t, h, http.MethodGet, "/api/files/1", "")
	if persisted.Code != http.StatusOK || decodeFile(t, persisted).Content != "\tnew\r\n" {
		t.Fatalf("persisted=%d %s", persisted.Code, persisted.Body)
	}
	if r := doFileRequest(t, h, http.MethodDelete, "/api/files/1", ""); r.Code != http.StatusNoContent || r.Body.Len() != 0 {
		t.Fatalf("delete=%d %q", r.Code, r.Body.String())
	}
	assertFileError(t, doFileRequest(t, h, http.MethodGet, "/api/files/1", ""), http.StatusNotFound, "not_found", "")
	assertFileError(t, doFileRequest(t, h, http.MethodDelete, "/api/files/1", ""), http.StatusNotFound, "not_found", "")
}

func TestFileValidationAndHTTPContract(t *testing.T) {
	h, closeDB := testedHandler(t, filepath.Join(t.TempDir(), "files.db"))
	defer closeDB()
	for _, tc := range []struct {
		name, body, field string
	}{
		{"empty-name", `{"name":" ","content":"x"}`, "name"},
		{"missing-content", `{"name":"missing"}`, "content"},
		{"nul", `{"name":"nul","content":"ok\u0000CONTENT_SECRET_SENTINEL"}`, "content"},
		{"control", `{"name":"control","content":"ok\u0001CONTENT_SECRET_SENTINEL"}`, "content"},
		{"del", `{"name":"del","content":"ok\u007fCONTENT_SECRET_SENTINEL"}`, "content"},
		{"unknown", `{"name":"x","content":"x","extra":true}`, "extra"},
		{"malformed", `{"name":`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := doFileRequest(t, h, http.MethodPost, "/api/files", tc.body)
			code := "validation_error"
			if tc.name == "unknown" || tc.name == "malformed" {
				code = "invalid_json"
			}
			assertFileError(t, r, http.StatusBadRequest, code, tc.field)
			if strings.Contains(r.Body.String(), "CONTENT_SECRET_SENTINEL") {
				t.Fatal("error response leaked content")
			}
		})
	}
	invalidUTF8 := []byte(`{"name":"bad","content":"` + string([]byte{0xff}) + `"}`)
	assertFileError(t, fileRawRequest(t, h, http.MethodPost, "/api/files", invalidUTF8, "application/json"), http.StatusBadRequest, "validation_error", "content")
	tooLarge := `{"name":"large","content":"` + strings.Repeat("a", storage.MaxFileContentBytes+1) + `"}`
	assertFileError(t, doFileRequest(t, h, http.MethodPost, "/api/files", tooLarge), http.StatusBadRequest, "validation_error", "content")
	if r := doFileRequest(t, h, http.MethodPost, "/api/files", `{"name":"same","content":"x"}`); r.Code != http.StatusCreated {
		t.Fatal(r.Code, r.Body)
	}
	assertFileError(t, doFileRequest(t, h, http.MethodPost, "/api/files", `{"name":"same","content":"y"}`), http.StatusConflict, "conflict", "name")
	if r := doFileRequest(t, h, http.MethodPost, "/api/files", `{"name":"other","content":"x"}`); r.Code != http.StatusCreated {
		t.Fatal(r.Code, r.Body)
	}
	assertFileError(t, doFileRequest(t, h, http.MethodPut, "/api/files/2", `{"name":"same","content":"y"}`), http.StatusConflict, "conflict", "name")
	assertFileError(t, doFileRequest(t, h, http.MethodGet, "/api/files/nope", ""), http.StatusBadRequest, "invalid_id", "id")
	assertFileError(t, doFileRequest(t, h, http.MethodGet, "/api/files/0", ""), http.StatusBadRequest, "invalid_id", "id")
	if r := doFileRequest(t, h, http.MethodPatch, "/api/files", `{}`); r.Code != http.StatusMethodNotAllowed {
		t.Fatalf("method=%d", r.Code)
	}
	assertFileError(t, fileRawRequest(t, h, http.MethodPost, "/api/files", []byte(`{}`), "text/plain"), http.StatusUnsupportedMediaType, "unsupported_media_type", "")
	assertFileError(t, doFileRequest(t, NewHandler("test"), http.MethodGet, "/api/files", ""), http.StatusServiceUnavailable, "unavailable", "")
}

func TestFileRequestWireLimit(t *testing.T) {
	h, closeDB := testedHandler(t, filepath.Join(t.TempDir(), "files.db"))
	defer closeDB()
	body := []byte(fmt.Sprintf(`{"name":"large","content":"%s"}`, strings.Repeat("a", maxFileRequestBytes)))
	assertFileError(t, fileRawRequest(t, h, http.MethodPost, "/api/files", body, "application/json"), http.StatusRequestEntityTooLarge, "request_too_large", "")
}

func TestFileCollectionSourceCascade(t *testing.T) {
	h, closeDB := testedHandler(t, filepath.Join(t.TempDir(), "files.db"))
	defer closeDB()
	created := doFileRequest(t, h, http.MethodPost, "/api/files", `{"name":"source","content":"nodes"}`)
	if created.Code != http.StatusCreated {
		t.Fatal(created.Code, created.Body)
	}
	f := decodeFile(t, created)
	collection := doCollectionRequest(t, h, http.MethodPost, "/api/collections", fmt.Sprintf(`{"name":"with-file","sources":[{"type":"file","fileId":%d}]}`, f.ID))
	if collection.Code != http.StatusCreated {
		t.Fatal(collection.Code, collection.Body)
	}
	c := decodeCollection(t, collection)
	if len(c.Sources) != 1 || c.Sources[0].FileID == nil || *c.Sources[0].FileID != f.ID {
		t.Fatalf("collection=%+v", c)
	}
	if r := doFileRequest(t, h, http.MethodDelete, "/api/files/1", ""); r.Code != http.StatusNoContent {
		t.Fatal(r.Code, r.Body)
	}
	after := doCollectionRequest(t, h, http.MethodGet, fmt.Sprintf("/api/collections/%d", c.ID), "")
	if after.Code != http.StatusOK || len(decodeCollection(t, after).Sources) != 0 {
		t.Fatalf("collection after file delete=%d %s", after.Code, after.Body)
	}
}
