package api

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/caigq99/SubForge/internal/build"
	"github.com/caigq99/SubForge/internal/storage"
)

// 64 MiB covers a 10 MiB content value escaped as six-byte JSON \uXXXX
// sequences, plus the name and object syntax overhead.
const maxFileRequestBytes = 64 << 20

type fileRequest struct {
	Name    string  `json:"name"`
	Content *string `json:"content"`
}

func (q fileRequest) toStorage() storage.File {
	return storage.File{Name: q.Name, Content: *q.Content}
}

func fileRoutes(db *sql.DB, builder *build.Service) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if db == nil {
			writeAPIError(w, http.StatusServiceUnavailable, "unavailable", "file storage is unavailable", "")
			return
		}
		if r.URL.Path == "/api/files" {
			switch r.Method {
			case http.MethodGet:
				items, err := storage.ListFiles(r.Context(), db)
				if err != nil {
					writeResourceStorageError(w, err, "file")
					return
				}
				writeJSON(w, http.StatusOK, items)
			case http.MethodPost:
				var req fileRequest
				if !decodeFileRequest(w, r, &req) {
					return
				}
				mutationMu.Lock()
				defer mutationMu.Unlock()
				created, err := storage.CreateFile(r.Context(), db, req.toStorage())
				if err != nil {
					writeResourceStorageError(w, err, "file")
					return
				}
				writeJSON(w, http.StatusCreated, created)
			default:
				methodNotAllowed(w)
			}
			return
		}
		idText := strings.TrimPrefix(r.URL.Path, "/api/files/")
		if idText == r.URL.Path || strings.Contains(idText, "/") {
			http.NotFound(w, r)
			return
		}
		id, err := strconv.ParseInt(idText, 10, 64)
		if err != nil || id <= 0 {
			writeAPIError(w, http.StatusBadRequest, "invalid_id", "id must be a positive integer", "id")
			return
		}
		switch r.Method {
		case http.MethodGet:
			item, err := storage.GetFile(r.Context(), db, id)
			if err != nil {
				writeResourceStorageError(w, err, "file")
				return
			}
			writeJSON(w, http.StatusOK, item)
		case http.MethodPut:
			var req fileRequest
			if !decodeFileRequest(w, r, &req) {
				return
			}
			mutationMu.Lock()
			defer mutationMu.Unlock()
			ids, err := affectedCollections(r.Context(), db, "file", id)
			if err != nil {
				writeResourceStorageError(w, err, "file")
				return
			}
			updated, err := storage.UpdateFile(r.Context(), db, id, req.toStorage())
			if err != nil {
				writeResourceStorageError(w, err, "file")
				return
			}
			rebuildCollections(r.Context(), builder, ids)
			writeJSON(w, http.StatusOK, updated)
		case http.MethodDelete:
			mutationMu.Lock()
			defer mutationMu.Unlock()
			ids, err := affectedCollections(r.Context(), db, "file", id)
			if err != nil {
				writeResourceStorageError(w, err, "file")
				return
			}
			if err := storage.DeleteFile(r.Context(), db, id); err != nil {
				writeResourceStorageError(w, err, "file")
				return
			}
			rebuildCollections(r.Context(), builder, ids)
			w.WriteHeader(http.StatusNoContent)
		default:
			methodNotAllowed(w)
		}
	})
}

func decodeFileRequest(w http.ResponseWriter, r *http.Request, q *fileRequest) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeAPIError(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "Content-Type must be application/json", "")
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxFileRequestBytes)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeFileRequestTooLarge(w)
		} else {
			writeAPIError(w, http.StatusBadRequest, "invalid_json", "request body must contain one valid JSON object", "")
		}
		return false
	}
	if !utf8.Valid(body) {
		writeAPIError(w, http.StatusBadRequest, "validation_error", "must be valid UTF-8 text", "content")
		return false
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(q); err != nil {
		field := ""
		if prefix := `json: unknown field "`; strings.HasPrefix(err.Error(), prefix) {
			field = strings.TrimSuffix(strings.TrimPrefix(err.Error(), prefix), `"`)
		}
		writeAPIError(w, http.StatusBadRequest, "invalid_json", "request body must contain one valid JSON object", field)
		return false
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		writeAPIError(w, http.StatusBadRequest, "invalid_json", "request body must contain exactly one JSON value", "")
		return false
	}
	if q.Content == nil {
		writeAPIError(w, http.StatusBadRequest, "validation_error", "is required", "content")
		return false
	}
	return true
}

func writeFileRequestTooLarge(w http.ResponseWriter) {
	writeAPIError(w, http.StatusRequestEntityTooLarge, "request_too_large", fmt.Sprintf("request body exceeds %d bytes", maxFileRequestBytes), "")
}
