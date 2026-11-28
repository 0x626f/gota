package cache

// Bounded is a concurrency-safe cache that never holds more than its capacity.
// It locks per call; Claim is the atomic set-if-absent. Unlike LFUCache alone,
// Bounded enforces the capacity on every Set and Claim.
type Bounded[K comparable, V any] struct {
	entries Cache[V, K]
	// evictOnSet is set for LFU, whose Set never evicts.
	evictOnSet bool
}

// NewBoundedLFU keeps the most frequently read entries. A capacity below 1 is
// 1, so the cache is never unbounded.
func NewBoundedLFU[K comparable, V any](capacity int) *Bounded[K, V] {
	return &Bounded[K, V]{entries: NewLFUCache[K, V](max(capacity, 1)), evictOnSet: true}
}

// NewBoundedLRU keeps the most recently used entries. A capacity below 1 is 1.
func NewBoundedLRU[K comparable, V any](capacity int) *Bounded[K, V] {
	return &Bounded[K, V]{entries: NewLRUCache[K, V](max(capacity, 1))}
}

func (bounded *Bounded[K, V]) Get(key K) (V, bool) { return bounded.entries.Get(key) }

func (bounded *Bounded[K, V]) Set(key K, value V) {
	bounded.entries.Set(key, value)
	if bounded.evictOnSet {
		bounded.entries.Flush()
	}
}

// Claim stores value only when key is absent and reports whether it did; see
// Cache.Claim. Delete releases the claim. With LFU at capacity, the new claim
// (frequency 1) may be the entry evicted at once; use LRU for claim sets.
func (bounded *Bounded[K, V]) Claim(key K, value V) bool {
	claimed := bounded.entries.Claim(key, value)
	if claimed && bounded.evictOnSet {
		bounded.entries.Flush()
	}
	return claimed
}

func (bounded *Bounded[K, V]) Delete(key K) { bounded.entries.Delete(key) }

// Clear drops every entry and keeps the capacity.
func (bounded *Bounded[K, V]) Clear() { bounded.entries.Clear() }
