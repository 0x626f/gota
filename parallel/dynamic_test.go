package parallel

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestDynamicPoolPushNeverBlocksAndKeepsOrder(t *testing.T) {
	pool := NewDynamic(context.Background(), 1)
	defer pool.Close()
	release := make(chan struct{})
	var mu sync.Mutex
	order := []int{}
	var done sync.WaitGroup
	done.Add(1)
	// Occupy the single worker so later tasks fill the queue and the backlog.
	if err := pool.Push(func() { defer done.Done(); <-release }); err != nil {
		t.Fatalf("Push: %v", err)
	}
	const count = 50
	pushed := make(chan struct{})
	go func() {
		for index := range count {
			done.Add(1)
			if err := pool.Push(func() {
				defer done.Done()
				mu.Lock()
				order = append(order, index)
				mu.Unlock()
			}); err != nil {
				t.Errorf("Push %d: %v", index, err)
			}
		}
		close(pushed)
	}()
	select {
	case <-pushed:
	case <-time.After(time.Second):
		t.Fatal("Push blocked while the worker was busy")
	}
	if pool.Backlog() == 0 {
		t.Fatal("no task waited in the backlog")
	}
	close(release)
	waitGroup(t, &done)
	mu.Lock()
	defer mu.Unlock()
	if len(order) != count {
		t.Fatalf("ran %d tasks, want %d", len(order), count)
	}
	for index, value := range order {
		if value != index {
			t.Fatalf("task order = %v, want push order", order)
		}
	}
	// The manager counts a task handed over after the queue accepts it.
	deadline := time.Now().Add(time.Second)
	for pool.Backlog() != 0 {
		if time.Now().After(deadline) {
			t.Fatalf("backlog = %d after draining", pool.Backlog())
		}
		time.Sleep(time.Millisecond)
	}
}

func TestDynamicPoolRunsConcurrentlyAndSurvivesPanics(t *testing.T) {
	pool := NewDynamic(context.Background(), 4)
	defer pool.Close()
	var done sync.WaitGroup
	started := make(chan struct{}, 4)
	release := make(chan struct{})
	for range 4 {
		done.Add(1)
		_ = pool.Push(func() {
			defer done.Done()
			started <- struct{}{}
			<-release
		})
	}
	for range 4 {
		select {
		case <-started:
		case <-time.After(time.Second):
			t.Fatal("tasks did not run concurrently")
		}
	}
	close(release)
	done.Add(2)
	_ = pool.Push(func() { defer done.Done(); panic("task failure") })
	_ = pool.Push(func() { done.Done() })
	waitGroup(t, &done)
}

func TestDynamicPoolRejectsAfterClose(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	pool := NewDynamic(ctx, 1)
	cancel()
	pool.Close()
	if err := pool.Push(func() {}); !errors.Is(err, ErrClosed) {
		t.Fatalf("Push after Close = %v, want ErrClosed", err)
	}
	pool.Close()
}

func waitGroup(t *testing.T, group *sync.WaitGroup) {
	t.Helper()
	finished := make(chan struct{})
	go func() { group.Wait(); close(finished) }()
	select {
	case <-finished:
	case <-time.After(2 * time.Second):
		t.Fatal("tasks did not finish")
	}
}
