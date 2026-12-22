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

	"github.com/caigq99/SubForge/internal/build"
	"github.com/caigq99/SubForge/internal/storage"
)

const maxSubscriptionRequestBytes = 11 << 20

type subscriptionRequest struct {
	Name         string          `json:"name"`
	SourceType   string          `json:"sourceType"`
	URL          *string         `json:"url"`
	Content      *string         `json:"content"`
	ParseOptions json.RawMessage `json:"parseOptions"`
	Enabled      *bool           `json:"enabled"`
}
type apiError struct {
	Error apiErrorDetail `json:"error"`
}
type apiErrorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Field   string `json:"field,omitempty"`
}

func writeAPIError(w http.ResponseWriter, status int, code, message, field string) {
	writeJSON(w, status, apiError{apiErrorDetail{code, message, field}})
}

func subscriptionRoutes(db *sql.DB, builder *build.Service) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if db == nil {
			writeAPIError(w, http.StatusServiceUnavailable, "unavailable", "subscription storage is unavailable", "")
			return
		}
		if r.URL.Path == "/api/subscriptions" {
			switch r.Method {
			case http.MethodGet:
				items, err := storage.ListSubscriptions(r.Context(), db)
				if err != nil {
					writeAPIError(w, 500, "internal_error", "request failed", "")
					return
				}
				writeJSON(w, 200, items)
			case http.MethodPost:
				var req subscriptionRequest
				if !decodeSubscriptionRequest(w, r, &req) {
					return
				}
				s := req.toStorage(true)
				mutationMu.Lock()
				defer mutationMu.Unlock()
				created, err := storage.CreateSubscription(r.Context(), db, s)
				if err != nil {
					writeStorageError(w, err)
					return
				}
				writeJSON(w, 201, created)
			default:
				methodNotAllowed(w)
			}
			return
		}
		idText := strings.TrimPrefix(r.URL.Path, "/api/subscriptions/")
		if idText == r.URL.Path || strings.Contains(idText, "/") {
			http.NotFound(w, r)
			return
		}
		id, err := strconv.ParseInt(idText, 10, 64)
		if err != nil || id <= 0 {
			writeAPIError(w, 400, "invalid_id", "id must be a positive integer", "id")
			return
		}
		switch r.Method {
		case http.MethodGet:
			s, err := storage.GetSubscription(r.Context(), db, id)
			if err != nil {
				writeStorageError(w, err)
				return
			}
			writeJSON(w, 200, s)
		case http.MethodPut:
			var req subscriptionRequest
			if !decodeSubscriptionRequest(w, r, &req) {
				return
			}
			mutationMu.Lock()
			defer mutationMu.Unlock()
			ids, err := affectedCollections(r.Context(), db, "subscription", id)
			if err != nil {
				writeStorageError(w, err)
				return
			}
			current, err := storage.GetSubscription(r.Context(), db, id)
			if err != nil {
				writeStorageError(w, err)
				return
			}
			s := req.toStorage(current.Enabled)
			if req.Enabled != nil {
				s.Enabled = *req.Enabled
			}
			updated, err := storage.UpdateSubscription(r.Context(), db, id, s)
			if err != nil {
				writeStorageError(w, err)
				return
			}
			updated.CreatedAt = current.CreatedAt
			rebuildCollections(r.Context(), builder, ids)
			writeJSON(w, 200, updated)
		case http.MethodDelete:
			mutationMu.Lock()
			defer mutationMu.Unlock()
			ids, err := affectedCollections(r.Context(), db, "subscription", id)
			if err != nil {
				writeStorageError(w, err)
				return
			}
			if err := storage.DeleteSubscription(r.Context(), db, id); err != nil {
				writeStorageError(w, err)
				return
			}
			rebuildCollections(r.Context(), builder, ids)
			w.WriteHeader(http.StatusNoContent)
		default:
			methodNotAllowed(w)
		}
	})
}
func (q subscriptionRequest) toStorage(defaultEnabled bool) storage.Subscription {
	enabled := defaultEnabled
	if q.Enabled != nil {
		enabled = *q.Enabled
	}
	return storage.Subscription{Name: q.Name, SourceType: q.SourceType, URL: q.URL, Content: q.Content, ParseOptions: q.ParseOptions, Enabled: enabled}
}
func decodeSubscriptionRequest(w http.ResponseWriter, r *http.Request, q *subscriptionRequest) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeAPIError(w, 415, "unsupported_media_type", "Content-Type must be application/json", "")
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxSubscriptionRequestBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(q); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeAPIError(w, 413, "request_too_large", "request body exceeds 11534336 bytes", "")
		} else {
			field := ""
			if prefix := `json: unknown field "`; strings.HasPrefix(err.Error(), prefix) {
				field = strings.TrimSuffix(strings.TrimPrefix(err.Error(), prefix), `"`)
			}
			writeAPIError(w, 400, "invalid_json", "request body must contain one valid JSON object", field)
		}
		return false
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		writeAPIError(w, 400, "invalid_json", "request body must contain exactly one JSON value", "")
		return false
	}
	return true
}
func writeStorageError(w http.ResponseWriter, err error) {
	writeResourceStorageError(w, err, "subscription")
}

func writeResourceStorageError(w http.ResponseWriter, err error, resource string) {
	var validation *storage.ValidationError
	switch {
	case errors.As(err, &validation):
		writeAPIError(w, 400, "validation_error", validation.Message, validation.Field)
	case errors.Is(err, storage.ErrNotFound):
		writeAPIError(w, 404, "not_found", resource+" not found", "")
	case errors.Is(err, storage.ErrConflict):
		writeAPIError(w, 409, "conflict", resource+" name already exists", "name")
	default:
		writeAPIError(w, 500, "internal_error", "request failed", "")
	}
}
func methodNotAllowed(w http.ResponseWriter) {
	w.Header().Set("Allow", "GET, POST, PUT, DELETE")
	writeAPIError(w, 405, "method_not_allowed", "method not allowed", "")
}
