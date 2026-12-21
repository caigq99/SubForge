package api

import (
	"fmt"
	"net/http"
)

// NewHandler returns the HTTP handler for the application API.
func NewHandler(version string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}

		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = fmt.Fprintf(w, "SubForge\nVersion: %s\n", version)
	})
	return mux
}
