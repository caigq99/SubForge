package build

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/caigq99/SubForge/internal/renderer"
	"github.com/caigq99/SubForge/internal/storage"
)

func testDB(t *testing.T) (*sql.DB, int64, int64) {
	t.Helper()
	db, err := storage.Open(filepath.Join(t.TempDir(), "build.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.Migrate(context.Background(), db, storage.DefaultMigrations); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	content := "http://user:secret@old.example.invalid:8080#old"
	sub, err := storage.CreateSubscription(context.Background(), db, storage.Subscription{Name: "source", SourceType: "text", Content: &content, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	collection, err := storage.CreateCollection(context.Background(), db, storage.Collection{Name: "build-test", Sources: []storage.CollectionSource{{Type: "subscription", SubscriptionID: &sub.ID}}})
	if err != nil {
		t.Fatal(err)
	}
	return db, collection.ID, sub.ID
}

func TestBuildFailurePreservesCurrentSnapshots(t *testing.T) {
	db, collectionID, subscriptionID := testDB(t)
	ctx := context.Background()
	service := New(db)
	if err := service.Build(ctx, collectionID); err != nil {
		t.Fatal(err)
	}
	oldClash, err := storage.GetCurrentSnapshot(ctx, db, collectionID, storage.SnapshotProducerClash)
	if err != nil {
		t.Fatal(err)
	}
	bad := "not a supported node format secret-token"
	if _, err := storage.UpdateSubscription(ctx, db, subscriptionID, storage.Subscription{Name: "source", SourceType: "text", Content: &bad, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if err := service.Build(ctx, collectionID); err == nil {
		t.Fatal("invalid source unexpectedly built")
	}
	for _, producer := range []storage.SnapshotProducer{storage.SnapshotProducerClash, storage.SnapshotProducerV2RayN} {
		current, err := storage.GetCurrentSnapshot(ctx, db, collectionID, producer)
		if err != nil || current.Version != oldClash.Version {
			t.Fatalf("producer=%s current=%+v err=%v", producer, current, err)
		}
		items, err := storage.ListSnapshots(ctx, db, collectionID, producer)
		if err != nil || len(items) != 2 || items[0].Status != storage.SnapshotStatusFailed || strings.Contains(items[0].Error, "secret-token") {
			t.Fatalf("producer=%s history=%+v err=%v", producer, items, err)
		}
	}
}

func TestBuildConcurrentReadersSeeCompleteBatch(t *testing.T) {
	db, collectionID, subscriptionID := testDB(t)
	ctx := context.Background()
	service := New(db)
	if err := service.Build(ctx, collectionID); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	stop := make(chan struct{})
	errs := make(chan error, 1)
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
			if err != nil {
				select {
				case errs <- err:
				default:
				}
				return
			}
			var clashVersion, v2Version int
			var clashContent, v2Content string
			err = tx.QueryRowContext(ctx, `SELECT version,content FROM snapshots WHERE collection_id=? AND producer='clash' AND is_current=1`, collectionID).Scan(&clashVersion, &clashContent)
			if err == nil {
				err = tx.QueryRowContext(ctx, `SELECT version,content FROM snapshots WHERE collection_id=? AND producer='v2rayn' AND is_current=1`, collectionID).Scan(&v2Version, &v2Content)
			}
			_ = tx.Rollback()
			if err != nil {
				select {
				case errs <- err:
				default:
				}
				return
			}
			links, decodeErr := renderer.DecodeV2rayN([]byte(v2Content))
			wantMarker := "#old"
			if clashVersion%2 == 0 {
				wantMarker = "#new"
			}
			if decodeErr != nil || len(links) != 1 || clashVersion != v2Version || !strings.Contains(clashContent, "proxies:") || !strings.Contains(links[0], wantMarker) {
				select {
				case errs <- fmt.Errorf("partial snapshot pair: version=%d/%d clash=%q v2rayn=%q", clashVersion, v2Version, clashContent, v2Content):
				default:
				}
				return
			}
		}
	}()
	for i := 0; i < 8; i++ {
		name := "new"
		if i%2 == 1 {
			name = "old"
		}
		content := fmt.Sprintf("http://user:secret@%s.example.invalid:8080#%s", name, name)
		if _, err := storage.UpdateSubscription(ctx, db, subscriptionID, storage.Subscription{Name: "source", SourceType: "text", Content: &content, Enabled: true}); err != nil {
			t.Fatal(err)
		}
		if err := service.Build(ctx, collectionID); err != nil {
			t.Fatal(err)
		}
	}
	close(stop)
	wg.Wait()
	select {
	case err := <-errs:
		t.Fatal(err)
	default:
	}
}
