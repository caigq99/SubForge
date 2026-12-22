package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func snapshotTestDB(t *testing.T) (*sql.DB, int64) {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "snapshots.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := Migrate(context.Background(), db, DefaultMigrations); err != nil {
		t.Fatal(err)
	}
	c, err := CreateCollection(context.Background(), db, Collection{Name: "snapshot-test"})
	if err != nil {
		t.Fatal(err)
	}
	return db, c.ID
}

func TestSnapshotPublishAndHistory(t *testing.T) {
	db, collectionID := snapshotTestDB(t)
	ctx := context.Background()
	first, err := PublishSnapshot(ctx, db, collectionID, SnapshotProducerClash, "proxies:\n  - name: fake-one\n", json.RawMessage(`{"source":"test"}`))
	if err != nil {
		t.Fatal(err)
	}
	if first.Version != 1 || !first.IsCurrent || first.Status != SnapshotStatusReady {
		t.Fatalf("first=%+v", first)
	}
	second, err := PublishSnapshot(ctx, db, collectionID, SnapshotProducerClash, "proxies:\n  - name: fake-two\n", nil)
	if err != nil {
		t.Fatal(err)
	}
	if second.Version != 2 || !second.IsCurrent || string(second.Metadata) != `{}` {
		t.Fatalf("second=%+v", second)
	}
	old, err := GetSnapshot(ctx, db, first.ID)
	if err != nil || old.IsCurrent || old.UpdatedAt <= old.CreatedAt {
		t.Fatalf("old=%+v err=%v", old, err)
	}
	items, err := ListSnapshots(ctx, db, collectionID, SnapshotProducerClash)
	if err != nil || len(items) != 2 {
		t.Fatalf("items=%+v err=%v", items, err)
	}
	if items[0].Version != 2 || items[0].Content != "" || !items[0].IsCurrent || items[1].Version != 1 || items[1].Status != SnapshotStatusReady {
		t.Fatalf("items=%+v", items)
	}
	current, err := GetCurrentSnapshot(ctx, db, collectionID, SnapshotProducerClash)
	if err != nil || current.ID != second.ID {
		t.Fatalf("current=%+v err=%v", current, err)
	}
}

func TestSnapshotProducerAndCollectionIsolation(t *testing.T) {
	db, firstCollection := snapshotTestDB(t)
	second, err := CreateCollection(context.Background(), db, Collection{Name: "other-collection"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, target := range []struct {
		collection int64
		producer   SnapshotProducer
		content    string
	}{
		{firstCollection, SnapshotProducerClash, "fake clash"},
		{firstCollection, SnapshotProducerV2RayN, "fake v2rayn"},
		{second.ID, SnapshotProducerClash, "other collection"},
	} {
		s, err := PublishSnapshot(ctx, db, target.collection, target.producer, target.content, nil)
		if err != nil || s.Version != 1 {
			t.Fatalf("snapshot=%+v err=%v", s, err)
		}
	}
	for _, target := range []struct {
		collection int64
		producer   SnapshotProducer
	}{{firstCollection, SnapshotProducerV2RayN}, {second.ID, SnapshotProducerClash}, {firstCollection, SnapshotProducerClash}} {
		if _, err := GetCurrentSnapshot(ctx, db, target.collection, target.producer); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSnapshotValidationAndMissingCollection(t *testing.T) {
	db, collectionID := snapshotTestDB(t)
	ctx := context.Background()
	current, err := PublishSnapshot(ctx, db, collectionID, SnapshotProducerClash, "fake current", nil)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		producer SnapshotProducer
		content  string
		metadata json.RawMessage
	}{
		{SnapshotProducerClash, " \n", json.RawMessage(`{}`)},
		{SnapshotProducer("bad"), "content", json.RawMessage(`{}`)},
		{SnapshotProducerClash, "content", json.RawMessage(`[]`)},
		{SnapshotProducerClash, "content", json.RawMessage(`{bad}`)},
	}
	for _, tc := range cases {
		if _, err := PublishSnapshot(ctx, db, collectionID, tc.producer, tc.content, tc.metadata); err == nil {
			t.Fatalf("invalid publish accepted: %+v", tc)
		}
	}
	if _, err := PublishSnapshot(ctx, db, 999999, SnapshotProducerClash, "content", nil); !errors.Is(err, ErrSnapshotCollectionNotFound) || !strings.Contains(err.Error(), "publish snapshot") {
		t.Fatalf("missing collection error=%v", err)
	}
	after, err := GetCurrentSnapshot(ctx, db, collectionID, SnapshotProducerClash)
	if err != nil || after.ID != current.ID {
		t.Fatalf("after=%+v err=%v", after, err)
	}
	items, err := ListSnapshots(ctx, db, collectionID, SnapshotProducerClash)
	if err != nil || len(items) != 1 {
		t.Fatalf("items=%+v err=%v", items, err)
	}
}

func TestSnapshotFailureReservesVersionWithoutReplacingCurrent(t *testing.T) {
	db, collectionID := snapshotTestDB(t)
	ctx := context.Background()
	first, err := PublishSnapshot(ctx, db, collectionID, SnapshotProducerClash, "fake current", nil)
	if err != nil {
		t.Fatal(err)
	}
	failed, err := RecordSnapshotFailure(ctx, db, collectionID, SnapshotProducerClash, "render failed", nil)
	if err != nil {
		t.Fatal(err)
	}
	if failed.Version != 2 || failed.Status != SnapshotStatusFailed || failed.IsCurrent || failed.Content != "" || failed.Error != "render failed" {
		t.Fatalf("failed=%+v", failed)
	}
	current, err := GetCurrentSnapshot(ctx, db, collectionID, SnapshotProducerClash)
	if err != nil || current.ID != first.ID {
		t.Fatalf("current=%+v err=%v", current, err)
	}
	next, err := PublishSnapshot(ctx, db, collectionID, SnapshotProducerClash, "fake next", nil)
	if err != nil || next.Version != 3 {
		t.Fatalf("next=%+v err=%v", next, err)
	}
}

func TestSnapshotCurrentNotFound(t *testing.T) {
	db, collectionID := snapshotTestDB(t)
	if _, err := GetCurrentSnapshot(context.Background(), db, collectionID, SnapshotProducerClash); !errors.Is(err, ErrSnapshotNotFound) {
		t.Fatalf("error=%v", err)
	}
}

func TestSnapshotConcurrentPublish(t *testing.T) {
	db, collectionID := snapshotTestDB(t)
	const count = 20
	var wg sync.WaitGroup
	errs := make(chan error, count)
	for i := 0; i < count; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			content := fmt.Sprintf("fake subscription %02d", i)
			s, err := PublishSnapshot(context.Background(), db, collectionID, SnapshotProducerClash, content, nil)
			if err == nil && s.Content != content {
				err = fmt.Errorf("version %d content mismatch: %q", s.Version, s.Content)
			}
			if err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	items, err := ListSnapshots(context.Background(), db, collectionID, SnapshotProducerClash)
	if err != nil || len(items) != count {
		t.Fatalf("items=%d err=%v", len(items), err)
	}
	seen := make(map[int]bool, count)
	currents := 0
	for _, item := range items {
		if seen[item.Version] {
			t.Fatalf("duplicate version %d", item.Version)
		}
		seen[item.Version] = true
		if item.IsCurrent {
			currents++
		}
		if item.Content != "" {
			t.Fatalf("history unexpectedly contains content: version %d", item.Version)
		}
	}
	for version := 1; version <= count; version++ {
		if !seen[version] {
			t.Fatalf("missing version %d", version)
		}
	}
	if currents != 1 {
		t.Fatalf("current count=%d", currents)
	}
	current, err := GetCurrentSnapshot(context.Background(), db, collectionID, SnapshotProducerClash)
	if err != nil || current.Version < 1 || current.Version > count || current.Content == "" {
		t.Fatalf("current=%+v err=%v", current, err)
	}
}
