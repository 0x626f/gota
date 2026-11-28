package cache

import (
	"sync"
	"testing"
	"time"
)

func runConcurrentCacheOperations(t *testing.T, cache Cache[int, int], useTTL bool) {
	t.Helper()

	var wg sync.WaitGroup
	for worker := range 8 {
		wg.Go(func() {

			for i := range 200 {
				key := (worker * 200) + i
				if useTTL && i%3 == 0 {
					cache.Set(key, i, time.Millisecond)
				} else {
					cache.Set(key, i)
				}
				cache.Get(key)
				if i%5 == 0 {
					cache.Delete(key)
				}
				if i%11 == 0 {
					cache.Flush()
				}
			}
		})
	}
	wg.Wait()
}
