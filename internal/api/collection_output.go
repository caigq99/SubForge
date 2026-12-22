package api

import (
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/caigq99/SubForge/internal/storage"
)

func collectionOutputHandler(db *sql.DB, path string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			writeAPIError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed", "")
			return
		}

		parts := strings.Split(path, "/")
		if len(parts) != 3 || parts[1] != "output" {
			http.NotFound(w, r)
			return
		}
		id, err := strconv.ParseInt(parts[0], 10, 64)
		if err != nil || id <= 0 {
			writeAPIError(w, http.StatusBadRequest, "invalid_id", "id must be a positive integer", "id")
			return
		}
		producer, contentType, ok := outputFormat(parts[2])
		if !ok {
			writeAPIError(w, http.StatusBadRequest, "invalid_format", "format must be clash or v2rayn", "format")
			return
		}
		if db == nil {
			writeAPIError(w, http.StatusServiceUnavailable, "unavailable", "collection storage is unavailable", "")
			return
		}
		if _, err := storage.GetCollection(r.Context(), db, id); err != nil {
			writeResourceStorageError(w, err, "collection")
			return
		}
		snapshot, err := storage.GetCurrentSnapshot(r.Context(), db, id, producer)
		if err != nil {
			if errors.Is(err, storage.ErrSnapshotNotFound) {
				writeAPIError(w, http.StatusConflict, "snapshot_unavailable", "collection output is not available", "")
			} else {
				writeAPIError(w, http.StatusInternalServerError, "internal_error", "request failed", "")
			}
			return
		}
		writeSnapshotResponse(w, r, snapshot, producer, contentType, false)
	})
}

func outputFormat(format string) (storage.SnapshotProducer, string, bool) {
	switch format {
	case "clash":
		return storage.SnapshotProducerClash, "application/yaml; charset=utf-8", true
	case "v2rayn":
		return storage.SnapshotProducerV2RayN, "text/plain; charset=utf-8", true
	default:
		return "", "", false
	}
}

func writeSnapshotResponse(w http.ResponseWriter, r *http.Request, snapshot storage.Snapshot, producer storage.SnapshotProducer, contentType string, public bool) {
	digest := sha256.Sum256([]byte(snapshot.Content))
	etag := fmt.Sprintf("\"%s-%d-%x\"", producer, snapshot.Version, digest)
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "private, no-cache")
	if public {
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
	}
	w.Header().Set("ETag", etag)
	w.Header().Set("Content-Length", strconv.Itoa(len(snapshot.Content)))
	if ifNoneMatch(r.Header.Values("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodGet {
		_, _ = w.Write([]byte(snapshot.Content))
	}
}

func ifNoneMatch(values []string, etag string) bool {
	for _, value := range values {
		for _, candidate := range strings.Split(value, ",") {
			candidate = strings.TrimSpace(candidate)
			if candidate == "*" || candidate == etag || strings.TrimPrefix(candidate, "W/") == etag {
				return true
			}
		}
	}
	return false
}
