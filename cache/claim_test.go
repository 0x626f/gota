package cache

import (
	"sync"
	"sync/atomic"
	"testing"
)

func TestClaimLRUClaimsAtomicallyAndCanRelease(t *testing.T) {
	claims := NewClaimLRU(8)
	var winners atomic.Int32
	var wait sync.WaitGroup
	for range 64 {
		wait.Add(1)
		go func() {
			defer wait.Done()
			if claims.Claim("pool") {
				winners.Add(1)
			}
		}()
	}
	wait.Wait()
	if got := winners.Load(); got != 1 {
		t.Fatalf("successful claims = %d, want 1", got)
	}
	claims.Release("pool")
	if !claims.Claim("pool") {
		t.Fatal("released claim could not be acquired again")
	}
}
