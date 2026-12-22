package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"github.com/caigq99/SubForge/internal/build"
	"github.com/caigq99/SubForge/internal/operator"
	"github.com/caigq99/SubForge/internal/storage"
)

// 256 KiB config + 256 * 64 KiB options = 16.25 MiB. 18 MiB also
// accommodates names (including escaped Unicode), IDs and JSON structure.
// As with subscriptions, excessive wire whitespace is subject to this cap.
const maxCollectionRequestBytes = 18 << 20

type collectionRequest struct {
	Name    string               `json:"name"`
	Config  json.RawMessage      `json:"config"`
	Sources collectionSourceList `json:"sources"`
}

type collectionSourceList []collectionSourceRequest

func (sources *collectionSourceList) UnmarshalJSON(data []byte) error {
	if len(data) == 0 || data[0] != '[' {
		return &storage.ValidationError{Field: "sources", Message: "must be an array"}
	}
	return json.Unmarshal(data, (*[]collectionSourceRequest)(sources))
}

type collectionSourceRequest struct {
	Type           string          `json:"type"`
	SubscriptionID *int64          `json:"subscriptionId"`
	FileID         *int64          `json:"fileId"`
	Options        json.RawMessage `json:"options"`
}

func (q collectionRequest) toStorage() storage.Collection {
	sources := make([]storage.CollectionSource, len(q.Sources))
	for i, source := range q.Sources {
		sources[i] = storage.CollectionSource{
			Type: source.Type, SubscriptionID: source.SubscriptionID,
			FileID: source.FileID, Options: source.Options,
		}
	}
	return storage.Collection{Name: q.Name, Config: q.Config, Sources: sources}
}

func collectionRoutes(db *sql.DB, builder *build.Service) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if db == nil {
			writeAPIError(w, 503, "unavailable", "collection storage is unavailable", "")
			return
		}
		if r.URL.Path == "/api/collections" {
			switch r.Method {
			case http.MethodGet:
				items, err := storage.ListCollections(r.Context(), db)
				if err != nil {
					writeResourceStorageError(w, err, "collection")
					return
				}
				writeJSON(w, 200, items)
			case http.MethodPost:
				req, ok := decodeCollectionRequest(w, r)
				if !ok {
					return
				}
				mutationMu.Lock()
				defer mutationMu.Unlock()
				created, err := storage.CreateCollection(r.Context(), db, req.toStorage())
				if err != nil {
					writeResourceStorageError(w, err, "collection")
					return
				}
				if err := builder.Build(r.Context(), created.ID); err != nil {
					slog.Warn("collection snapshot rebuild failed", "collection_id", created.ID, "error", err)
				}
				writeJSON(w, 201, created)
			default:
				methodNotAllowed(w)
			}
			return
		}
		idText := strings.TrimPrefix(r.URL.Path, "/api/collections/")
		if strings.HasSuffix(idText, "/preview") {
			previewHandler(db, builder, idText).ServeHTTP(w, r)
			return
		}
		if strings.Contains(idText, "/share-tokens") {
			shareTokenRoutes(db, idText).ServeHTTP(w, r)
			return
		}
		if idText == r.URL.Path {
			http.NotFound(w, r)
			return
		}
		if strings.Contains(idText, "/output/") {
			collectionOutputHandler(db, idText).ServeHTTP(w, r)
			return
		}
		if strings.Contains(idText, "/") {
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
			item, err := storage.GetCollection(r.Context(), db, id)
			if err != nil {
				writeResourceStorageError(w, err, "collection")
				return
			}
			writeJSON(w, 200, item)
		case http.MethodPut:
			req, ok := decodeCollectionRequest(w, r)
			if !ok {
				return
			}
			mutationMu.Lock()
			defer mutationMu.Unlock()
			updated, err := storage.UpdateCollection(r.Context(), db, id, req.toStorage())
			if err != nil {
				writeResourceStorageError(w, err, "collection")
				return
			}
			if err := builder.Build(r.Context(), id); err != nil {
				slog.Warn("collection snapshot rebuild failed", "collection_id", id, "error", err)
			}
			writeJSON(w, 200, updated)
		case http.MethodDelete:
			mutationMu.Lock()
			defer mutationMu.Unlock()
			if err := storage.DeleteCollection(r.Context(), db, id); err != nil {
				writeResourceStorageError(w, err, "collection")
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			methodNotAllowed(w)
		}
	})
}

func decodeCollectionRequest(w http.ResponseWriter, r *http.Request) (*collectionRequest, bool) {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeAPIError(w, 415, "unsupported_media_type", "Content-Type must be application/json", "")
		return nil, false
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxCollectionRequestBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	var req *collectionRequest
	if err := dec.Decode(&req); err != nil {
		var validation *storage.ValidationError
		if errors.As(err, &validation) {
			writeAPIError(w, 400, "validation_error", validation.Message, validation.Field)
			return nil, false
		}
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeCollectionRequestTooLarge(w)
		} else {
			field := ""
			if prefix := `json: unknown field "`; strings.HasPrefix(err.Error(), prefix) {
				field = strings.TrimSuffix(strings.TrimPrefix(err.Error(), prefix), `"`)
			}
			writeAPIError(w, 400, "invalid_json", "request body must contain one valid JSON object", field)
		}
		return nil, false
	}
	if req == nil {
		writeAPIError(w, 400, "invalid_json", "request body must contain one valid JSON object", "")
		return nil, false
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeCollectionRequestTooLarge(w)
		} else {
			writeAPIError(w, 400, "invalid_json", "request body must contain exactly one JSON value", "")
		}
		return nil, false
	}
	// Omitted config retains storage's {} default; explicit null is invalid.
	if len(req.Config) > storage.MaxCollectionConfigBytes {
		writeAPIError(w, 400, "validation_error", fmt.Sprintf("exceeds %d bytes", storage.MaxCollectionConfigBytes), "config")
		return nil, false
	}
	if len(req.Config) != 0 {
		if err := operator.Validate(req.Config); err != nil {
			field := "config"
			var step *operator.PipelineError
			if errors.As(err, &step) {
				field += fmt.Sprintf(".operators[%d]", step.Index)
			}
			var located *operator.FieldError
			if errors.As(err, &located) {
				if located.Field == "config" || strings.HasPrefix(located.Field, "config.") {
					field = located.Field
				} else {
					field += "." + located.Field
				}
			}
			writeAPIError(w, 400, "validation_error", err.Error(), field)
			return nil, false
		}
	}
	return req, true
}

func writeCollectionRequestTooLarge(w http.ResponseWriter) {
	writeAPIError(w, 413, "request_too_large", fmt.Sprintf("request body exceeds %d bytes", maxCollectionRequestBytes), "")
}
