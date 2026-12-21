package cache

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/caigq99/SubForge/internal/fetcher"
)

func TestGetOrFetchHitExpiryAndStats(t *testing.T) {
	now := time.Unix(100, 0)
	c := New(Options{Now: func() time.Time { return now }})
	var calls atomic.Int32
	fetch := func(context.Context, string) (*fetcher.Result, error) {
		calls.Add(1)
		return &fetcher.Result{Body: []byte("data")}, nil
	}
	for i := 0; i < 2; i++ {
		_, hit, err := c.GetOrFetch(context.Background(), "key", time.Minute, fetch)
		if err != nil || hit != (i == 1) {
			t.Fatalf("call %d: hit=%v err=%v", i, hit, err)
		}
	}
	now = now.Add(time.Minute)
	if _, hit, err := c.GetOrFetch(context.Background(), "key", time.Minute, fetch); err != nil || hit {
		t.Fatalf("expired call: hit=%v err=%v", hit, err)
	}
	stats := c.Stats()
	if calls.Load() != 2 || stats.Hits != 1 || stats.Misses != 2 || stats.Fetches != 2 || stats.Entries != 1 {
		t.Fatalf("unexpected stats: %+v calls=%d", stats, calls.Load())
	}
}

func TestErrorNotCachedAndDoesNotLeakKey(t *testing.T) {
	c := New(Options{})
	key := "https://user:secret@example.test/sub?token=secret"
	calls := 0
	fetch := func(context.Context, string) (*fetcher.Result, error) {
		calls++
		return nil, errors.New(key)
	}
	for i := 0; i < 2; i++ {
		_, _, err := c.GetOrFetch(context.Background(), key, time.Minute, fetch)
		if err == nil || strings.Contains(err.Error(), key) || strings.Contains(err.Error(), "secret") {
			t.Fatalf("unsafe or missing error: %v", err)
		}
	}
	if calls != 2 || c.Stats().FetchErrors != 2 {
		t.Fatalf("calls=%d stats=%+v", calls, c.Stats())
	}
}

func TestFailedRefreshDoesNotServeStale(t *testing.T) {
	now := time.Unix(100, 0)
	c := New(Options{Now: func() time.Time { return now }})
	var calls atomic.Int32
	fetch := func(context.Context, string) (*fetcher.Result, error) {
		if calls.Add(1) == 1 {
			return &fetcher.Result{Body: []byte("old")}, nil
		}
		return nil, errors.New("refresh failed")
	}
	first, _, err := c.GetOrFetch(context.Background(), "key", time.Second, fetch)
	if err != nil || string(first.Body) != "old" {
		t.Fatalf("initial result=%v err=%v", first, err)
	}
	now = now.Add(time.Second)
	if result, _, err := c.GetOrFetch(context.Background(), "key", time.Second, fetch); err == nil || result != nil {
		t.Fatalf("stale result served after failed refresh: result=%v err=%v", result, err)
	}
	if _, hit, err := c.GetOrFetch(context.Background(), "key", time.Second, fetch); err == nil || hit {
		t.Fatalf("failed entry was cached: hit=%v err=%v", hit, err)
	}
	if calls.Load() != 3 {
		t.Fatalf("calls=%d, want 3", calls.Load())
	}
}

func TestInvalidateAndClear(t *testing.T) {
	c := New(Options{})
	var calls atomic.Int32
	fetch := func(context.Context, string) (*fetcher.Result, error) {
		return &fetcher.Result{Body: []byte{byte(calls.Add(1))}}, nil
	}
	_, _, _ = c.GetOrFetch(context.Background(), "a", time.Hour, fetch)
	c.Invalidate("a")
	_, hit, err := c.GetOrFetch(context.Background(), "a", time.Hour, fetch)
	if err != nil || hit || calls.Load() != 2 {
		t.Fatalf("invalidate failed: hit=%v err=%v calls=%d", hit, err, calls.Load())
	}
	c.Clear()
	if c.Stats().Entries != 0 {
		t.Fatalf("clear left entries: %+v", c.Stats())
	}
}

func TestConcurrentSameKeyCoalesces(t *testing.T) {
	c := New(Options{})
	started, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	fetch := func(context.Context, string) (*fetcher.Result, error) {
		calls.Add(1)
		close(started)
		<-release
		return &fetcher.Result{Body: []byte("ok")}, nil
	}
	const n = 20
	var wg sync.WaitGroup
	wg.Add(n)
	for i := 0; i < n; i++ {
		go func() {
			defer wg.Done()
			if _, _, err := c.GetOrFetch(context.Background(), "shared", time.Minute, fetch); err != nil {
				t.Errorf("GetOrFetch: %v", err)
			}
		}()
	}
	<-started
	for c.Stats().Misses < n {
		time.Sleep(time.Millisecond)
	}
	close(release)
	wg.Wait()
	if calls.Load() != 1 || c.Stats().Fetches != 1 {
		t.Fatalf("calls=%d stats=%+v", calls.Load(), c.Stats())
	}
}

func TestConcurrentDifferentKeysParallel(t *testing.T) {
	c := New(Options{})
	var running, maxRunning atomic.Int32
	barrier := make(chan struct{})
	fetch := func(context.Context, string) (*fetcher.Result, error) {
		current := running.Add(1)
		for old := maxRunning.Load(); current > old && !maxRunning.CompareAndSwap(old, current); old = maxRunning.Load() {
		}
		<-barrier
		running.Add(-1)
		return &fetcher.Result{Body: []byte("ok")}, nil
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); _, _, _ = c.GetOrFetch(context.Background(), "one", time.Minute, fetch) }()
	go func() { defer wg.Done(); _, _, _ = c.GetOrFetch(context.Background(), "two", time.Minute, fetch) }()
	deadline := time.After(time.Second)
	for maxRunning.Load() < 2 {
		select {
		case <-deadline:
			close(barrier)
			wg.Wait()
			t.Fatal("different-key fetches did not run in parallel")
		default:
			time.Sleep(time.Millisecond)
		}
	}
	close(barrier)
	wg.Wait()
}

func TestEvictionPrefersExpiredThenOldest(t *testing.T) {
	now := time.Unix(100, 0)
	c := New(Options{MaxEntries: 2, Now: func() time.Time { return now }})
	fetch := func(context.Context, string) (*fetcher.Result, error) { return &fetcher.Result{}, nil }
	_, _, _ = c.GetOrFetch(context.Background(), "a", time.Second, fetch)
	now = now.Add(time.Second)
	_, _, _ = c.GetOrFetch(context.Background(), "b", time.Hour, fetch)
	_, _, _ = c.GetOrFetch(context.Background(), "c", time.Hour, fetch)
	if s := c.Stats(); s.Entries != 2 || s.Evictions != 1 {
		t.Fatalf("unexpected bounded stats: %+v", s)
	}
	_, hit, _ := c.GetOrFetch(context.Background(), "a", time.Hour, fetch)
	if hit {
		t.Fatal("expired oldest entry was not evicted")
	}
}

func TestCanceledWaiterDoesNotCancelSharedFetch(t *testing.T) {
	c := New(Options{})
	started, release := make(chan struct{}), make(chan struct{})
	fetch := func(ctx context.Context, _ string) (*fetcher.Result, error) {
		close(started)
		<-release
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return &fetcher.Result{Body: []byte("ok")}, nil
	}
	firstDone := make(chan error, 1)
	go func() { _, _, err := c.GetOrFetch(context.Background(), "key", time.Minute, fetch); firstDone <- err }()
	<-started
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := c.GetOrFetch(ctx, "key", time.Minute, fetch); !errors.Is(err, context.Canceled) {
		t.Fatalf("waiter error=%v", err)
	}
	close(release)
	if err := <-firstDone; err != nil {
		t.Fatalf("shared fetch canceled: %v", err)
	}
}

func TestFetchErrorPreservesCauseClassification(t *testing.T) {
	c := New(Options{})
	fetch := func(context.Context, string) (*fetcher.Result, error) {
		return nil, fetcher.ErrBlockedAddress
	}
	_, _, err := c.GetOrFetch(context.Background(), "key", time.Minute, fetch)
	if !errors.Is(err, ErrFetchFailed) {
		t.Fatalf("error = %v, want ErrFetchFailed", err)
	}
	if !errors.Is(err, fetcher.ErrBlockedAddress) {
		t.Fatalf("error = %v, want cause classification preserved", err)
	}
	if strings.Contains(err.Error(), fetcher.ErrBlockedAddress.Error()) {
		t.Fatalf("error text leaked cause: %q", err)
	}
}
