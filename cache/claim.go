package cache

import "sync"

// ClaimLRU grants each key to one claimant until it is released or evicted.
type ClaimLRU struct {
	// mu makes Claim's check-and-set atomic; Bounded alone locks per call.
	mu      sync.Mutex
	entries *Bounded[string, struct{}]
}

func NewClaimLRU(capacity int) *ClaimLRU {
	return &ClaimLRU{entries: NewBoundedLRU[string, struct{}](capacity)}
}

func (claims *ClaimLRU) Claim(key string) bool {
	if claims == nil || claims.entries == nil || key == "" {
		return false
	}
	claims.mu.Lock()
	defer claims.mu.Unlock()
	if _, exists := claims.entries.Get(key); exists {
		return false
	}
	claims.entries.Set(key, struct{}{})
	return true
}

func (claims *ClaimLRU) Release(key string) {
	if claims == nil || claims.entries == nil {
		return
	}
	claims.entries.Delete(key)
}
