package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"github.com/caigq99/SubForge/internal/build"
	"github.com/caigq99/SubForge/internal/expand"
	"github.com/caigq99/SubForge/internal/node"
	"github.com/caigq99/SubForge/internal/operator"
	"github.com/caigq99/SubForge/internal/renderer"
	"github.com/caigq99/SubForge/internal/storage"
)

type previewRequest struct {
	Operators json.RawMessage `json:"operators"`
}

type previewResponse struct {
	Preview      bool                  `json:"preview"`
	CollectionID int64                 `json:"collectionId"`
	Nodes        []node.Node           `json:"nodes"`
	Sources      []expand.SourceReport `json:"sources"`
	Outputs      []build.PreviewOutput `json:"outputs"`
}

type previewErrorDetail struct {
	Code     string `json:"code"`
	Message  string `json:"message"`
	Stage    string `json:"stage,omitempty"`
	Field    string `json:"field,omitempty"`
	Position *int   `json:"position,omitempty"`
	Index    *int   `json:"index,omitempty"`
	Type     string `json:"type,omitempty"`
	SourceID string `json:"sourceId,omitempty"`
}

type previewErrorResponse struct {
	Error previewErrorDetail `json:"error"`
}

func previewHandler(db *sql.DB, builder *build.Service, path string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			methodNotAllowed(w)
			return
		}
		parts := strings.Split(path, "/")
		if len(parts) != 2 || parts[1] != "preview" {
			http.NotFound(w, r)
			return
		}
		id, err := strconv.ParseInt(parts[0], 10, 64)
		if err != nil || id <= 0 {
			writeAPIError(w, http.StatusBadRequest, "invalid_id", "id must be a positive integer", "id")
			return
		}
		if db == nil || builder == nil {
			writeAPIError(w, http.StatusServiceUnavailable, "unavailable", "collection storage is unavailable", "")
			return
		}
		request, ok := decodePreviewRequest(w, r)
		if !ok {
			return
		}
		var override json.RawMessage
		if request.Operators != nil {
			if string(request.Operators) == "null" || len(request.Operators) == 0 || request.Operators[0] != '[' {
				writeAPIError(w, http.StatusBadRequest, "validation_error", "must be an array", "operators")
				return
			}
			override = request.Operators
			config, err := json.Marshal(struct {
				Operators json.RawMessage `json:"operators"`
			}{Operators: override})
			if err != nil {
				writeAPIError(w, http.StatusBadRequest, "validation_error", "must be an array", "operators")
				return
			}
			if err := operator.Validate(config); err != nil {
				writePreviewValidationError(w, err)
				return
			}
		}
		result, err := builder.Preview(r.Context(), id, override)
		if err != nil {
			writePreviewExecutionError(w, err)
			return
		}
		for i := range result.Nodes {
			result.Nodes[i] = result.Nodes[i].Redacted()
		}
		writeJSON(w, http.StatusOK, previewResponse{Preview: true, CollectionID: id, Nodes: result.Nodes, Sources: result.Sources, Outputs: result.Outputs})
	})
}

func decodePreviewRequest(w http.ResponseWriter, r *http.Request) (previewRequest, bool) {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeAPIError(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "Content-Type must be application/json", "")
		return previewRequest{}, false
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxCollectionRequestBytes))
	dec.DisallowUnknownFields()
	var request previewRequest
	if err := dec.Decode(&request); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeCollectionRequestTooLarge(w)
		} else {
			field := ""
			if prefix := `json: unknown field "`; strings.HasPrefix(err.Error(), prefix) {
				field = strings.TrimSuffix(strings.TrimPrefix(err.Error(), prefix), `"`)
			}
			writeAPIError(w, http.StatusBadRequest, "invalid_json", "request body must contain one valid JSON object", field)
		}
		return previewRequest{}, false
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		writeAPIError(w, http.StatusBadRequest, "invalid_json", "request body must contain exactly one JSON value", "")
		return previewRequest{}, false
	}
	if len(request.Operators) > storage.MaxCollectionConfigBytes {
		writeAPIError(w, http.StatusBadRequest, "validation_error", fmt.Sprintf("exceeds %d bytes", storage.MaxCollectionConfigBytes), "operators")
		return previewRequest{}, false
	}
	return request, true
}

func writePreviewValidationError(w http.ResponseWriter, err error) {
	field := "operators"
	var step *operator.PipelineError
	if errors.As(err, &step) {
		field = fmt.Sprintf("operators[%d]", step.Index)
	}
	var located *operator.FieldError
	if errors.As(err, &located) {
		locatedField := strings.TrimPrefix(located.Field, "config.")
		if strings.HasPrefix(locatedField, "operators[") {
			field = locatedField
		} else {
			field += "." + locatedField
		}
	}
	writeAPIError(w, http.StatusBadRequest, "validation_error", "invalid operator configuration", field)
}

func writePreviewExecutionError(w http.ResponseWriter, err error) {
	if errors.Is(err, storage.ErrNotFound) || errors.Is(err, storage.ErrSnapshotCollectionNotFound) || errors.Is(err, sql.ErrNoRows) {
		writeAPIError(w, http.StatusNotFound, "not_found", "collection not found", "")
		return
	}
	if source := new(expand.SourceError); errors.As(err, &source) {
		position, index := source.Position, source.Index
		writeJSON(w, http.StatusUnprocessableEntity, previewErrorResponse{Error: previewErrorDetail{Code: "preview_expand_failed", Message: "collection expansion failed", Stage: "expand", Position: &position, Index: optionalIndex(index), Type: source.Type, SourceID: source.ID}})
		return
	}
	if pipeline := new(operator.PipelineError); errors.As(err, &pipeline) {
		writeJSON(w, http.StatusUnprocessableEntity, previewErrorResponse{Error: previewErrorDetail{Code: "preview_pipeline_failed", Message: "collection pipeline failed", Stage: "pipeline", Index: &pipeline.Index, Type: pipeline.Type}})
		return
	}
	if render := new(renderer.RenderError); errors.As(err, &render) {
		index := render.Index
		writeJSON(w, http.StatusUnprocessableEntity, previewErrorResponse{Error: previewErrorDetail{Code: "preview_render_failed", Message: "producer rendering failed", Stage: "render", Index: optionalIndex(index), Type: string(render.Target)}})
		return
	}
	writeAPIError(w, http.StatusInternalServerError, "internal_error", "request failed", "")
}

func optionalIndex(index int) *int {
	if index < 0 {
		return nil
	}
	return &index
}
