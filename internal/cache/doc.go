// Package cache provides a bounded in-memory TTL cache for remote subscription
// fetch results. It hashes cache keys internally, coalesces concurrent fetches
// for the same key, and exposes aggregate counters without key material.
//
// This package is separate from storage's persistent subscription_cache table:
// it is a process-local fetch optimization and does not persist cache contents.
package cache
