package cache

import (
	"sync"
	"sync/atomic"
	"testing"
)

func TestClaimStoresOnlyAbsentKeys(t *testing.T) {
	for name, cache := range map[string]Cache[int, string]{
		"primary": NewPrimary[string, int](),
		"lru":     NewLRUCache[string, int](8),
		"lfu":     NewLFUCache[string, int](8),
	} {
		t.Run(name, func(t *testing.T) {
			if !cache.Claim("pool", 1) {
				t.Fatal("first claim refused")
			}
			if cache.Claim("pool", 2) {
				t.Fatal("second claim accepted")
			}
			if value, found := cache.Get("pool"); !found || value != 1 {
				t.Fatalf("refused claim changed the entry: %v %v", value, found)
			}
			cache.Delete("pool")
			if !cache.Claim("pool", 3) {
				t.Fatal("released key could not be claimed again")
			}
		})
	}
}

func TestClaimIsAtomic(t *testing.T) {
	for name, cache := range map[string]Cache[struct{}, string]{
		"primary": NewPrimary[string, struct{}](),
		"lru":     NewLRUCache[string, struct{}](8),
		"lfu":     NewLFUCache[string, struct{}](8),
	} {
		t.Run(name, func(t *testing.T) {
			var winners atomic.Int32
			var wait sync.WaitGroup
			for range 64 {
				wait.Go(func() {
					if cache.Claim("pool", struct{}{}) {
						winners.Add(1)
					}
				})
			}
			wait.Wait()
			if got := winners.Load(); got != 1 {
				t.Fatalf("successful claims = %d, want 1", got)
			}
		})
	}
}
