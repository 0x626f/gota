package cache

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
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
				wait.Add(1)
				go func() {
					defer wait.Done()
					if cache.Claim("pool", struct{}{}) {
						winners.Add(1)
					}
				}()
			}
			wait.Wait()
			if got := winners.Load(); got != 1 {
				t.Fatalf("successful claims = %d, want 1", got)
			}
		})
	}
}

func TestPrimaryClaimTakesExpiredKeys(t *testing.T) {
	cache := NewPrimary[string, int]()
	if !cache.Claim("pool", 1, 10*time.Millisecond) {
		t.Fatal("first claim refused")
	}
	time.Sleep(20 * time.Millisecond)
	if !cache.Claim("pool", 2) {
		t.Fatal("expired claim was kept")
	}
}

func TestLRUClaimEvictionReleasesTheOldestClaim(t *testing.T) {
	cache := NewLRUCache[string, struct{}](2)
	cache.Claim("a", struct{}{})
	cache.Claim("b", struct{}{})
	cache.Claim("c", struct{}{})
	if !cache.Claim("a", struct{}{}) || cache.Claim("c", struct{}{}) {
		t.Fatal("eviction did not release the least recently claimed key")
	}
}

func TestBoundedClaimKeepsTheCapacity(t *testing.T) {
	claims := NewBoundedLFU[int, struct{}](4)
	for index := range 32 {
		claims.Claim(index, struct{}{})
	}
	present := 0
	for index := range 32 {
		if _, found := claims.Get(index); found {
			present++
		}
	}
	if present > 4 {
		t.Fatalf("%d claims kept, capacity 4", present)
	}
	lru := NewBoundedLRU[string, struct{}](4)
	if !lru.Claim("pool", struct{}{}) || lru.Claim("pool", struct{}{}) {
		t.Fatal("bounded claim is not set-if-absent")
	}
	lru.Delete("pool")
	if !lru.Claim("pool", struct{}{}) {
		t.Fatal("released claim could not be acquired again")
	}
}
