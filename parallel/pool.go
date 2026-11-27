// Package parallel runs batches of independent tasks on a workers.Pool. A Pool
// has a fixed number of workers; Run fans a batch out over them and waits for
// every task. A DynamicPool accepts tasks without ever blocking the caller.
// Give each independent owner its own pool, so owners never wait for one
// another; a pool's size, workers.DefaultPoolSize() unless set, is the number
// of tasks it runs at once.
package parallel

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/0x626f/gota/workers"
)

var ErrClosed = errors.New("parallel: pool is closed")

// Pool is a fixed set of task workers.
type Pool struct {
	ctx    context.Context
	cancel context.CancelFunc
	pool   *workers.Pool[func()]
	size   int
	once   sync.Once
}

// New starts a pool of size workers, workers.DefaultPoolSize() when size is
// not positive. It stops when ctx ends or Close is called.
func New(ctx context.Context, size int) *Pool {
	if size <= 0 {
		size = workers.DefaultPoolSize()
	}
	ctx, cancel := context.WithCancel(ctx)
	pool := workers.NewPool(ctx, workers.PoolParams[func()]{
		Workers: size, QueueSize: size,
		Callback: func(task func()) error {
			task()
			return nil
		},
	})
	pool.Run()
	return &Pool{ctx: ctx, cancel: cancel, pool: pool, size: size}
}

// Size is the number of tasks the pool runs at once. A nil pool runs one.
func (pool *Pool) Size() int {
	if pool == nil {
		return 1
	}
	return pool.size
}

// Close stops the workers; tasks not yet started report ErrClosed.
func (pool *Pool) Close() {
	if pool == nil {
		return
	}
	pool.once.Do(func() {
		pool.cancel()
		pool.pool.Wait()
	})
}

// Run runs task for every index in [0, count) and returns each one's error.
// It waits for every started task, so callers may read what the tasks wrote
// for their own index. A nil pool runs the tasks one after another. A task
// must not call Run on its own pool: it would wait for workers it occupies.
func Run(ctx context.Context, pool *Pool, count int, task func(context.Context, int) error) []error {
	failures := make([]error, count)
	if count == 0 {
		return failures
	}
	if pool == nil {
		for index := range count {
			if failures[index] = ctx.Err(); failures[index] == nil {
				failures[index] = safely(ctx, index, task)
			}
		}
		return failures
	}
	// Each job is claimed once: by the worker that runs it, or by the sweep
	// after a closed pool's workers stopped with jobs still queued.
	claimed := make([]atomic.Bool, count)
	enqueued := make([]bool, count)
	var done sync.WaitGroup
	for index := range count {
		done.Add(1)
		job := func() {
			if !claimed[index].CompareAndSwap(false, true) {
				return
			}
			defer done.Done()
			if failures[index] = ctx.Err(); failures[index] == nil {
				failures[index] = safely(ctx, index, task)
			}
		}
		select {
		case pool.pool.Queue() <- job:
			enqueued[index] = true
		case <-ctx.Done():
			done.Done()
			failures[index] = ctx.Err()
		case <-pool.ctx.Done():
			done.Done()
			failures[index] = ErrClosed
		}
	}
	finished := make(chan struct{})
	go func() {
		done.Wait()
		close(finished)
	}()
	select {
	case <-finished:
	case <-pool.ctx.Done():
		// No job starts once the workers have exited; running ones complete.
		pool.pool.Wait()
		for index := range count {
			if enqueued[index] && claimed[index].CompareAndSwap(false, true) {
				failures[index] = ErrClosed
				done.Done()
			}
		}
		<-finished
	}
	return failures
}

// safely runs one task, turning a panic into its error.
func safely(ctx context.Context, index int, task func(context.Context, int) error) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("parallel: task %d panicked: %v", index, recovered)
		}
	}()
	return task(ctx, index)
}
