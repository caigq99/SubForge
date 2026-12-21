package api

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/caigq99/SubForge/internal/storage"
)

func TestPipelineCollectionRoundTripAndRejectedWrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pipeline.db")
	h, closeDB := testedHandler(t, path)
	defer closeDB()
	db, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	subID := createTestSubscription(t, h, "source")
	const config = `{"operators":[{"type":"filter","version":1,"params":{"rules":[{"field":"name","match":"contains","value":"edge"}]}},{"type":"rename","version":1,"params":{"template":"{index}-{name}"}},{"type":"dedupe","version":1},{"type":"sort","version":1}]}`
	body := fmt.Sprintf(`{"name":"pipeline","config":%s,"sources":[{"type":"subscription","subscriptionId":%d}]}`, config, subID)
	created := doCollectionRequest(t, h, http.MethodPost, "/api/collections", body)
	if created.Code != http.StatusCreated {
		t.Fatalf("create=%d %s", created.Code, created.Body)
	}
	original := decodeCollection(t, created)
	url := fmt.Sprintf("/api/collections/%d", original.ID)
	if string(original.Config) != config {
		t.Fatalf("config=%s", original.Config)
	}
	read := doCollectionRequest(t, h, http.MethodGet, url, "")
	if read.Code != 200 || !reflect.DeepEqual(decodeCollection(t, read), original) {
		t.Fatalf("round-trip=%d %s", read.Code, read.Body)
	}

	for _, tc := range []struct{ name, config, field string }{
		{"unknown", `{"operators":[{"type":"unknown","version":1,"params":{"code":"PARAMS-SENTINEL"}}]}`, "config.operators[0].type"},
		{"script", `{"operators":[{"type":"script","version":1,"params":{"code":"PARAMS-SENTINEL"}}]}`, "config.operators[0].type"},
		{"version", `{"operators":[{"type":"filter","version":2}]}`, "config.operators[0].version"},
		{"params", `{"operators":[{"type":"sort","version":1},{"type":"rename","version":1,"params":{"mode":"replace","pattern":"[PARAMS-SENTINEL","replacement":""}}]}`, "config.operators[1].params.pattern"},
		{"filter-params", `{"operators":[{"type":"filter","version":1}]}`, "config.operators[0].params.rules"},
		{"dedupe-params", `{"operators":[{"type":"dedupe","version":1,"params":{"keep":"PARAMS-SENTINEL"}}]}`, "config.operators[0].params.keep"},
		{"sort-params", `{"operators":[{"type":"sort","version":1,"params":{"keys":[]}}]}`, "config.operators[0].params.keys"},
		{"null", `null`, "config"},
		{"unknown-config-field", `{"x":1}`, "config.x"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := fmt.Sprintf(`{"name":"rejected-%s","config":%s,"sources":[]}`, tc.name, tc.config)
			for _, request := range []struct{ method, url string }{
				{http.MethodPost, "/api/collections"},
				{http.MethodPut, url},
			} {
				response := doCollectionRequest(t, h, request.method, request.url, body)
				assertCollectionError(t, response, 400, "validation_error", tc.field)
				if strings.Contains(response.Body.String(), "PARAMS-SENTINEL") {
					t.Fatal("API error leaked params")
				}
				stored, err := storage.GetCollection(context.Background(), db, original.ID)
				if err != nil || !reflect.DeepEqual(stored, original) {
					t.Fatalf("failed write changed stored collection: %+v err=%v", stored, err)
				}
				var count int
				if err := db.QueryRow(`SELECT COUNT(*) FROM collections`).Scan(&count); err != nil || count != 1 {
					t.Fatalf("rejected write left rows=%d err=%v", count, err)
				}
			}
		})
	}

	const updatedConfig = `{"operators":[{"type":"sort","version":1,"params":{"keys":[{"field":"port","order":"desc"}]}}]}`
	updated := doCollectionRequest(t, h, http.MethodPut, url, `{"name":"pipeline","config":`+updatedConfig+`,"sources":[]}`)
	if updated.Code != 200 || string(decodeCollection(t, updated).Config) != updatedConfig {
		t.Fatalf("valid update=%d %s", updated.Code, updated.Body)
	}
	stored, err := storage.GetCollection(context.Background(), db, original.ID)
	if err != nil || string(stored.Config) != updatedConfig {
		t.Fatalf("updated config=%s err=%v", stored.Config, err)
	}
}
