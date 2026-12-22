package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/caigq99/SubForge/internal/storage"
)

type shareTokenRequest struct {
	ExpiresAt *time.Time `json:"expiresAt"`
}

func shareTokenRoutes(db *sql.DB, path string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(path, "/")
		if len(parts) < 2 || parts[1] != "share-tokens" {
			http.NotFound(w, r)
			return
		}
		collectionID, err := strconv.ParseInt(parts[0], 10, 64)
		if err != nil || collectionID <= 0 {
			writeAPIError(w, http.StatusBadRequest, "invalid_id", "id must be a positive integer", "id")
			return
		}
		if db == nil {
			writeAPIError(w, http.StatusServiceUnavailable, "unavailable", "share token storage is unavailable", "")
			return
		}
		if len(parts) == 2 {
			switch r.Method {
			case http.MethodGet:
				if _, err := storage.GetCollection(r.Context(), db, collectionID); err != nil {
					writeResourceStorageError(w, err, "collection")
					return
				}
				items, err := storage.ListShareTokens(r.Context(), db, collectionID)
				if err != nil {
					writeAPIError(w, http.StatusInternalServerError, "internal_error", "request failed", "")
					return
				}
				writeJSON(w, http.StatusOK, items)
			case http.MethodPost:
				var req shareTokenRequest
				if !decodeShareTokenRequest(w, r, &req) {
					return
				}
				created, err := storage.CreateShareToken(r.Context(), db, collectionID, req.ExpiresAt)
				if errors.Is(err, storage.ErrShareTokenCollectionNotFound) {
					writeAPIError(w, http.StatusNotFound, "not_found", "collection not found", "")
				} else if err != nil {
					var validation *storage.ValidationError
					if errors.As(err, &validation) {
						writeAPIError(w, http.StatusBadRequest, "validation_error", validation.Message, validation.Field)
					} else {
						writeAPIError(w, http.StatusInternalServerError, "internal_error", "request failed", "")
					}
				} else {
					writeJSON(w, http.StatusCreated, created)
				}
			default:
				methodNotAllowed(w)
			}
			return
		}
		if len(parts) != 3 || parts[2] == "" {
			http.NotFound(w, r)
			return
		}
		id, err := strconv.ParseInt(parts[2], 10, 64)
		if err != nil || id <= 0 {
			writeAPIError(w, http.StatusBadRequest, "invalid_id", "id must be a positive integer", "id")
			return
		}
		if r.Method != http.MethodDelete {
			methodNotAllowed(w)
			return
		}
		if err := storage.RevokeCollectionShareToken(r.Context(), db, collectionID, id); err != nil {
			writeResourceStorageError(w, err, "share token")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

func decodeShareTokenRequest(w http.ResponseWriter, r *http.Request, req *shareTokenRequest) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeAPIError(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "Content-Type must be application/json", "")
		return false
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	if err := dec.Decode(req); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_json", "request body must contain one valid JSON object", "")
		return false
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		writeAPIError(w, http.StatusBadRequest, "invalid_json", "request body must contain exactly one JSON value", "")
		return false
	}
	return true
}
