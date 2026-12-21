package cache

import (
	"context"
	"crypto/sha256"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/caigq99/SubForge/internal/fetcher"
)

var ErrFetchFailed = errors.New("subscription fetch failed")

// fetchError preserves the fetch cause for errors.Is classification (e.g.
// fetcher sentinels) while its message stays generic, so a cause containing
// a credential-bearing URL can never leak through error text.
type fetchError struct{ cause error }

func (e *fetchError) Error() string { return ErrFetchFailed.Error() }
func (e *fetchError) Unwrap() error { return e.cause }
func (e *fetchError) Is(target error) bool {
	return target == ErrFetchFailed
}

// FetchFunc retrieves a subscription result for key. The key is intentionally
// opaque to Cache and is never included in cache-generated errors or stats.
type FetchFunc func(context.Context, string) (*fetcher.Result, error)

// Options configures an in-memory subscription cache.
type Options struct {
	MaxEntries int
	Now        func() time.Time
}

type entry struct {
	result    *fetcher.Result
	expiresAt time.Time
	lastUsed  time.Time
}

type flight struct {
	done    chan struct{}
	result  *fetcher.Result
	err     error
	discard bool
}

// Cache stores successful subscription fetches until their TTL expires.
type Cache struct {
	mu      sync.Mutex
	entries map[[32]byte]entry
	flights map[[32]byte]*flight
	max     int
	now     func() time.Time

	hits        atomic.Uint64
	misses      atomic.Uint64
	fetches     atomic.Uint64
	fetchErrors atomic.Uint64
	evictions   atomic.Uint64
}

// Stats is a point-in-time snapshot of cache counters and occupancy.
type Stats struct {
	Hits        uint64
	Misses      uint64
	Fetches     uint64
	FetchErrors uint64
	Evictions   uint64
	Entries     int
}

// New constructs a cache. A non-positive MaxEntries uses a conservative default.
func New(options Options) *Cache {
	if options.MaxEntries <= 0 {
		options.MaxEntries = 1024
	}
	if options.Now == nil {
		options.Now = time.Now
	}
	return &Cache{entries: make(map[[32]byte]entry), flights: make(map[[32]byte]*flight), max: options.MaxEntries, now: options.Now}
}

// GetOrFetch returns a fresh cached result or coalesces concurrent misses into
// one fetch. TTL values <= 0 bypass storage. Failed refreshes do not return stale
// data; an old entry remains available only if a later call refreshes it.
func (c *Cache) GetOrFetch(ctx context.Context, key string, ttl time.Duration, fetch FetchFunc) (*fetcher.Result, bool, error) {
	if c == nil || fetch == nil {
		return nil, false, ErrFetchFailed
	}
	hash := sha256.Sum256([]byte(key))
	c.mu.Lock()
	now := c.now()
	if cached, ok := c.entries[hash]; ok && ttl > 0 && now.Before(cached.expiresAt) {
		cached.lastUsed = now
		c.entries[hash] = cached
		c.hits.Add(1)
		result := cloneResult(cached.result)
		c.mu.Unlock()
		return result, true, nil
	}
	c.misses.Add(1)
	if active, ok := c.flights[hash]; ok {
		c.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, false, ctx.Err()
		case <-active.done:
			return cloneResult(active.result), false, active.err
		}
	}
	active := &flight{done: make(chan struct{})}
	c.flights[hash] = active
	c.fetches.Add(1)
	c.mu.Unlock()

	// Detach from the initiating caller so its cancellation cannot abort work
	// shared with other waiters. The fetch implementation should enforce its own timeout.
	result, err := fetch(context.WithoutCancel(ctx), key)
	if err != nil || result == nil {
		c.fetchErrors.Add(1)
		if err != nil {
			active.err = &fetchError{cause: err}
		} else {
			active.err = ErrFetchFailed
		}
		active.result = nil
	} else {
		active.result = cloneResult(result)
	}

	c.mu.Lock()
	if active.err == nil && ttl > 0 && !active.discard {
		c.storeLocked(hash, active.result, c.now().Add(ttl), c.now())
	}
	delete(c.flights, hash)
	close(active.done)
	c.mu.Unlock()
	return cloneResult(active.result), false, active.err
}

// Invalidate removes key and prevents any in-flight fetch for it from being stored.
func (c *Cache) Invalidate(key string) {
	if c == nil {
		return
	}
	hash := sha256.Sum256([]byte(key))
	c.mu.Lock()
	delete(c.entries, hash)
	if active := c.flights[hash]; active != nil {
		active.discard = true
	}
	c.mu.Unlock()
}

// Clear removes all entries and prevents in-flight fetches from being stored.
func (c *Cache) Clear() {
	if c == nil {
		return
	}
	c.mu.Lock()
	clear(c.entries)
	for _, active := range c.flights {
		active.discard = true
	}
	c.mu.Unlock()
}

// Stats returns counters and the current number of stored entries.
func (c *Cache) Stats() Stats {
	if c == nil {
		return Stats{}
	}
	c.mu.Lock()
	entries := len(c.entries)
	c.mu.Unlock()
	return Stats{Hits: c.hits.Load(), Misses: c.misses.Load(), Fetches: c.fetches.Load(), FetchErrors: c.fetchErrors.Load(), Evictions: c.evictions.Load(), Entries: entries}
}

func (c *Cache) storeLocked(hash [32]byte, result *fetcher.Result, expiresAt, now time.Time) {
	if _, exists := c.entries[hash]; !exists && len(c.entries) >= c.max {
		var victim [32]byte
		found := false
		var oldest time.Time
		for key, item := range c.entries {
			if !found || !now.Before(item.expiresAt) || (now.Before(oldest) && now.Before(item.expiresAt)) {
				victim, oldest, found = key, item.lastUsed, true
				if !now.Before(item.expiresAt) {
					oldest = time.Time{}
				}
			}
		}
		if found {
			delete(c.entries, victim)
			c.evictions.Add(1)
		}
	}
	c.entries[hash] = entry{result: cloneResult(result), expiresAt: expiresAt, lastUsed: now}
}

func cloneResult(result *fetcher.Result) *fetcher.Result {
	if result == nil {
		return nil
	}
	copy := *result
	copy.Body = append([]byte(nil), result.Body...)
	return &copy
}
