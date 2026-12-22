package api

import (
	"database/sql"
	"net/http"
	"strings"

	"github.com/caigq99/SubForge/internal/storage"
)

const publicShareNotFoundMessage = "share link not found"

// publicShareRoutes serves only the currently published snapshot authorized by a share token.
func publicShareRoutes(db *sql.DB) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		setPublicShareHeaders(w)
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			writeAPIError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed", "")
			return
		}

		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/share/"), "/")
		if len(parts) != 2 || parts[0] == "" {
			writePublicShareNotFound(w)
			return
		}
		producer, contentType, ok := outputFormat(parts[1])
		if !ok {
			// Do not validate the token for an invalid format: the response is the
			// same generic error regardless of whether the token exists.
			writePublicShareNotFound(w)
			return
		}
		if db == nil {
			writePublicShareNotFound(w)
			return
		}
		token, err := storage.ValidateShareToken(r.Context(), db, parts[0])
		if err != nil {
			writePublicShareNotFound(w)
			return
		}
		snapshot, err := storage.GetCurrentSnapshot(r.Context(), db, token.CollectionID, producer)
		if err != nil {
			// Missing snapshots and storage failures are intentionally indistinguishable
			// from an invalid token so this endpoint exposes no management state.
			writePublicShareNotFound(w)
			return
		}
		writeSnapshotResponse(w, r, snapshot, producer, contentType, true)
	})
}

func setPublicShareHeaders(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
}

func writePublicShareNotFound(w http.ResponseWriter) {
	writeAPIError(w, http.StatusNotFound, "not_found", publicShareNotFoundMessage, "")
}
