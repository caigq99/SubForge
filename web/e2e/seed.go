package main

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"path/filepath"

	"github.com/caigq99/SubForge/internal/adminauth"
	"github.com/caigq99/SubForge/internal/storage"
)

func main() {
	dataDir := os.Args[1]
	if err := os.MkdirAll(dataDir, 0700); err != nil { log.Fatal(err) }
	db, err := storage.Open(filepath.Join(dataDir, "subforge.db"))
	if err != nil { log.Fatal(err) }
	defer db.Close()
	if err := storage.Migrate(context.Background(), db, storage.DefaultMigrations); err != nil { log.Fatal(err) }
	if err := adminauth.New(db).SetInitial(context.Background(), "e2e-admin-password"); err != nil { log.Fatal(err) }
	if _, err := storage.CreateFile(context.Background(), db, storage.File{Name: "E2E file source", Content: "ss://fixture-file"}); err != nil { log.Fatal(err) }
	collection, err := storage.CreateCollection(context.Background(), db, storage.Collection{Name: "E2E token collection", Config: json.RawMessage(`{}`)})
	if err != nil { log.Fatal(err) }
	if _, err := storage.PublishSnapshot(context.Background(), db, collection.ID, storage.SnapshotProducerClash, "proxies:\n  - name: token-fixture\n", nil); err != nil { log.Fatal(err) }
	if _, err := storage.PublishSnapshot(context.Background(), db, collection.ID, storage.SnapshotProducerV2RayN, "dm1lc3M6Ly90b2tlbi1maXh0dXJl", nil); err != nil { log.Fatal(err) }
}
