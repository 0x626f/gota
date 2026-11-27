package cache

import (
	"strconv"
	"sync"
	"testing"
)

func TestBoundedStaysWithinCapacity(t *testing.T) {
	for name, bounded := range map[string]*Bounded[string, int]{"lfu": NewBoundedLFU[string, int](4), "lru": NewBoundedLRU[string, int](4)} {
		t.Run(name, func(t *testing.T) {
			// The first key is read often; LFU keeps it, LRU keeps the latest.
			for index := range 32 {
				bounded.Set(strconv.Itoa(index), index)
				bounded.Get("0")
			}
			present := 0
			for index := range 32 {
				if _, found := bounded.Get(strconv.Itoa(index)); found {
					present++
				}
			}
			if present > 4 {
				t.Fatalf("%d entries kept, capacity 4", present)
			}
			if _, found := bounded.Get("31"); name == "lru" && !found {
				t.Fatal("LRU dropped the latest entry")
			}
			bounded.Delete("31")
			if _, found := bounded.Get("31"); found {
				t.Fatal("deleted entry still present")
			}
		})
	}
}

func TestBoundedIsNeverUnbounded(t *testing.T) {
	bounded := NewBoundedLRU[int, int](0)
	bounded.Set(1, 1)
	bounded.Set(2, 2)
	if _, found := bounded.Get(1); found {
		t.Fatal("capacity 0 kept more than one entry")
	}
}

func TestBoundedIsSafeForConcurrentUse(t *testing.T) {
	bounded := NewBoundedLFU[int, int](16)
	var wait sync.WaitGroup
	for worker := range 8 {
		wait.Add(1)
		go func() {
			defer wait.Done()
			for index := range 256 {
				bounded.Set(worker*1000+index, index)
				bounded.Get(index)
				bounded.Delete(index)
			}
		}()
	}
	wait.Wait()
}
