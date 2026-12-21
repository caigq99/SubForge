package expand

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/caigq99/SubForge/internal/cache"
	"github.com/caigq99/SubForge/internal/fetcher"
	"github.com/caigq99/SubForge/internal/node"
	"github.com/caigq99/SubForge/internal/parser"
	"github.com/caigq99/SubForge/internal/storage"
)

func testDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := storage.Open(filepath.Join(t.TempDir(), "expand.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.Migrate(context.Background(), db, storage.DefaultMigrations); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func ptr(v int64) *int64 { return &v }
func uri(name, password string) string {
	return "http://user:" + password + "@" + name + ".example.invalid:8080#" + name
}

func TestExpandMixedSourcesAndStableOrder(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	textSub, err := storage.CreateSubscription(ctx, db, storage.Subscription{Name: "text-sub", SourceType: "text", Content: strptr(uri("text-a", "p1") + "\n" + uri("text-b", "p2")), Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	remoteSub, err := storage.CreateSubscription(ctx, db, storage.Subscription{Name: "remote-sub", SourceType: "remote", URL: strptr("https://feed.example.invalid/sub?token=do-not-print"), Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	disabledSub, err := storage.CreateSubscription(ctx, db, storage.Subscription{Name: "disabled", SourceType: "remote", URL: strptr("https://disabled.example.invalid"), Enabled: false})
	if err != nil {
		t.Fatal(err)
	}
	file, err := storage.CreateFile(ctx, db, storage.File{Name: "file", Content: "proxies:\n  - name: clash-file\n    type: http\n    server: clash.example.invalid\n    port: 8081\n"})
	if err != nil {
		t.Fatal(err)
	}
	empty, err := storage.CreateFile(ctx, db, storage.File{Name: "empty", Content: " \n\t"})
	if err != nil {
		t.Fatal(err)
	}
	collection, err := storage.CreateCollection(ctx, db, storage.Collection{Name: "mixed", Sources: []storage.CollectionSource{
		{Type: "subscription", SubscriptionID: ptr(textSub.ID)}, {Type: "file", FileID: ptr(file.ID)},
		{Type: "subscription", SubscriptionID: ptr(remoteSub.ID)}, {Type: "subscription", SubscriptionID: ptr(disabledSub.ID)}, {Type: "file", FileID: ptr(empty.ID)},
	}})
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	payload := base64.StdEncoding.EncodeToString([]byte(uri("remote-a", "rp1") + "\n" + uri("remote-b", "rp2")))
	expander := New(Options{Store: NewSQLStore(db), Cache: cache.New(cache.Options{}), Fetch: func(context.Context, string) (*fetcher.Result, error) {
		calls++
		return &fetcher.Result{Body: []byte(payload)}, nil
	}})
	got, err := expander.Expand(ctx, collection.ID)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("fetch calls=%d", calls)
	}
	wantNames := []string{"text-a", "text-b", "clash-file", "remote-a", "remote-b"}
	if len(got.Nodes) != len(wantNames) {
		t.Fatalf("nodes=%d: %#v", len(got.Nodes), got.Nodes)
	}
	for i, name := range wantNames {
		if got.Nodes[i].Name != name {
			t.Errorf("node %d name=%q want %q", i, got.Nodes[i].Name, name)
		}
		if got.Nodes[i].Source.Type == "" || got.Nodes[i].Source.ID == "" || got.Nodes[i].Source.Name == "" || !got.Nodes[i].Source.HasIndex {
			t.Errorf("node %d source=%+v", i, got.Nodes[i].Source)
		}
	}
	for i, want := range []node.Source{
		{Type: "subscription", ID: fmt.Sprint(textSub.ID), Name: "text-sub", Index: 0, HasIndex: true},
		{Type: "subscription", ID: fmt.Sprint(textSub.ID), Name: "text-sub", Index: 1, HasIndex: true},
		{Type: "file", ID: fmt.Sprint(file.ID), Name: "file", Index: 0, HasIndex: true},
		{Type: "subscription", ID: fmt.Sprint(remoteSub.ID), Name: "remote-sub", Index: 0, HasIndex: true},
		{Type: "subscription", ID: fmt.Sprint(remoteSub.ID), Name: "remote-sub", Index: 1, HasIndex: true},
	} {
		if got.Nodes[i].Source != want {
			t.Errorf("node %d source=%+v want %+v", i, got.Nodes[i].Source, want)
		}
	}
	if len(got.Sources) != 5 {
		t.Fatalf("reports=%+v", got.Sources)
	}
	wantCounts := []int{2, 1, 2, 0, 0}
	for i, report := range got.Sources {
		if report.Position != i || report.NodeCount != wantCounts[i] {
			t.Errorf("report %d=%+v", i, report)
		}
		if i == 3 && report.Status != StatusSkippedDisabled {
			t.Errorf("disabled report=%+v", report)
		}
	}
	second, err := expander.Expand(ctx, collection.ID)
	if err != nil || !reflect.DeepEqual(got, second) {
		t.Fatalf("unstable expansion: err=%v", err)
	}
	if calls != 1 {
		t.Fatalf("disabled/fresh-cache fetch calls=%d", calls)
	}
}

func strptr(v string) *string { return &v }

type fakeStore struct {
	collection    storage.Collection
	subs          map[int64]storage.Subscription
	files         map[int64]storage.File
	collectionErr error
}

func (s *fakeStore) GetCollection(context.Context, int64) (storage.Collection, error) {
	return s.collection, s.collectionErr
}
func (s *fakeStore) GetSubscription(_ context.Context, id int64) (storage.Subscription, error) {
	v, ok := s.subs[id]
	if !ok {
		return storage.Subscription{}, storage.ErrNotFound
	}
	return v, nil
}
func (s *fakeStore) GetFile(_ context.Context, id int64) (storage.File, error) {
	v, ok := s.files[id]
	if !ok {
		return storage.File{}, storage.ErrNotFound
	}
	return v, nil
}

func TestExpandParseFailureIsLocatedAndRedacted(t *testing.T) {
	bad := "unknown://user:PASSWORD-SENTINEL@bad.example.invalid:80"
	store := &fakeStore{collection: storage.Collection{Sources: []storage.CollectionSource{{Type: "subscription", SubscriptionID: ptr(7), Position: 4}}}, subs: map[int64]storage.Subscription{7: {ID: 7, Name: "bad-sub", SourceType: "text", Content: &bad, Enabled: true}}}
	got, err := New(Options{Store: store}).Expand(context.Background(), 1)
	if err == nil || got.Nodes != nil {
		t.Fatalf("result=%+v err=%v", got, err)
	}
	var sourceErr *SourceError
	var textErr *parser.TextError
	if !errors.As(err, &sourceErr) || sourceErr.Position != 4 || sourceErr.Type != "subscription" || sourceErr.ID != "7" || sourceErr.Name != "bad-sub" {
		t.Fatalf("source error=%+v err=%v", sourceErr, err)
	}
	if !errors.As(err, &textErr) || textErr.Line != 1 {
		t.Fatalf("TextError=%+v err=%v", textErr, err)
	}
	if strings.Contains(err.Error(), "PASSWORD-SENTINEL") || strings.Contains(err.Error(), bad) {
		t.Fatalf("secret leaked: %q", err)
	}
}

func TestExpandRemoteFailuresAndCache(t *testing.T) {
	store := &fakeStore{collection: storage.Collection{Sources: []storage.CollectionSource{{Type: "subscription", SubscriptionID: ptr(1), Position: 0}}}, subs: map[int64]storage.Subscription{1: {ID: 1, Name: "remote", SourceType: "remote", URL: strptr("https://feed.example.invalid/a?token=URL-SENTINEL"), Enabled: true}}}
	fetchFailure := errors.New("request failed https://feed.example.invalid/?token=URL-SENTINEL")
	_, err := New(Options{Store: store, Fetch: func(context.Context, string) (*fetcher.Result, error) { return nil, fetchFailure }}).Expand(context.Background(), 1)
	if !errors.Is(err, fetchFailure) || strings.Contains(err.Error(), "URL-SENTINEL") {
		t.Fatalf("fetch err=%v", err)
	}
	_, err = New(Options{Store: store, Fetch: func(context.Context, string) (*fetcher.Result, error) { return &fetcher.Result{}, nil }}).Expand(context.Background(), 1)
	if err == nil || !strings.Contains(err.Error(), "position=0") {
		t.Fatalf("empty remote err=%v", err)
	}
	calls := 0
	f := func(context.Context, string) (*fetcher.Result, error) {
		calls++
		return &fetcher.Result{Body: []byte(uri("cached", "p"))}, nil
	}
	c := cache.New(cache.Options{})
	e := New(Options{Store: store, Fetch: f, Cache: c})
	if _, err = e.Expand(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	if _, err = e.Expand(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("cached fetch calls=%d", calls)
	}
	store.subs[1] = storage.Subscription{ID: 1, Name: "remote", SourceType: "remote", URL: strptr("https://feed.example.invalid/b"), Enabled: true}
	if _, err = e.Expand(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("URL change did not miss cache: calls=%d", calls)
	}
	noCache := New(Options{Store: store, Fetch: f})
	_, _ = noCache.Expand(context.Background(), 1)
	_, _ = noCache.Expand(context.Background(), 1)
	if calls != 4 {
		t.Fatalf("nil cache calls=%d", calls)
	}
}

func TestExpandMissingSourceAndLimitsAndCancellation(t *testing.T) {
	missing := &fakeStore{collection: storage.Collection{Sources: []storage.CollectionSource{{Type: "file", FileID: ptr(9), Position: 2}}}}
	_, err := New(Options{Store: missing}).Expand(context.Background(), 1)
	if !errors.Is(err, storage.ErrNotFound) || !strings.Contains(err.Error(), "position=2") {
		t.Fatalf("missing err=%v", err)
	}
	content := uri("one", "p") + "\n" + uri("two", "p")
	store := &fakeStore{collection: storage.Collection{Sources: []storage.CollectionSource{{Type: "subscription", SubscriptionID: ptr(1), Position: 0}}}, subs: map[int64]storage.Subscription{1: {ID: 1, Name: "many", SourceType: "text", Content: &content, Enabled: true}}}
	got, err := New(Options{Store: store, MaxNodes: 1}).Expand(context.Background(), 1)
	if err == nil || got.Nodes != nil || !strings.Contains(err.Error(), "position=0") {
		t.Fatalf("limit result=%+v err=%v", got, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	got, err = New(Options{Store: store}).Expand(ctx, 1)
	if !errors.Is(err, context.Canceled) || got.Nodes != nil {
		t.Fatalf("cancel result=%+v err=%v", got, err)
	}
	missing.collectionErr = storage.ErrNotFound
	_, err = New(Options{Store: missing}).Expand(context.Background(), 1)
	if !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("collection missing err=%v", err)
	}
}

func TestExpandEmptyAndAllDisabled(t *testing.T) {
	for _, collection := range []storage.Collection{{Sources: nil}, {Sources: []storage.CollectionSource{{Type: "subscription", SubscriptionID: ptr(1), Position: 0}}}} {
		store := &fakeStore{collection: collection, subs: map[int64]storage.Subscription{1: {ID: 1, Name: "off", SourceType: "remote", URL: strptr("https://ignored.example.invalid"), Enabled: false}}}
		calls := 0
		got, err := New(Options{Store: store, Fetch: func(context.Context, string) (*fetcher.Result, error) { calls++; return nil, errors.New("unexpected") }}).Expand(context.Background(), 1)
		if err != nil || got.Nodes == nil {
			t.Fatalf("result=%+v err=%v", got, err)
		}
		if len(got.Nodes) != 0 || calls != 0 {
			t.Fatalf("result=%+v calls=%d", got, calls)
		}
	}
}

func TestExpandTextEmptyAndFetchCancellation(t *testing.T) {
	empty := " \n\t"
	textStore := &fakeStore{
		collection: storage.Collection{Sources: []storage.CollectionSource{{Type: "subscription", SubscriptionID: ptr(1), Position: 0}}},
		subs:       map[int64]storage.Subscription{1: {ID: 1, Name: "blank", SourceType: "text", Content: &empty, Enabled: true}},
	}
	if result, err := New(Options{Store: textStore}).Expand(context.Background(), 1); err == nil || result.Nodes != nil {
		t.Fatalf("blank text result=%+v err=%v", result, err)
	}

	remoteStore := &fakeStore{
		collection: storage.Collection{Sources: []storage.CollectionSource{{Type: "subscription", SubscriptionID: ptr(2), Position: 0}}},
		subs:       map[int64]storage.Subscription{2: {ID: 2, Name: "slow", SourceType: "remote", URL: strptr("https://slow.example.invalid"), Enabled: true}},
	}
	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		_, err := New(Options{Store: remoteStore, Fetch: func(ctx context.Context, _ string) (*fetcher.Result, error) {
			close(started)
			<-ctx.Done()
			return nil, ctx.Err()
		}}).Expand(ctx, 1)
		done <- err
	}()
	<-started
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("fetch cancellation error=%v", err)
	}
}
