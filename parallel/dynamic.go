package parallel

import (
	"context"
	"sync"

	"github.com/0x626f/gota/workers"
)

// DynamicPool runs tasks on a fixed set of workers without ever blocking the
// caller. A task goes straight to the worker queue when nothing waits before it
// and the queue has room; otherwise it waits in an unbounded backlog that a
// management goroutine feeds to the queue, oldest first, as room appears.
// Tasks therefore start in the order they were pushed.
type DynamicPool struct {
	ctx    context.Context
	cancel context.CancelFunc
	pool   *workers.Pool[func()]
	size   int
	signal chan struct{}
	done   chan struct{}
	once   sync.Once

	mu      sync.Mutex
	backlog []func()
	// waiting counts backlog tasks plus the one being handed to the queue;
	// a pushed task bypasses the backlog only when it is zero.
	waiting int
	closed  bool
}

// NewDynamic starts a pool of size workers (workers.DefaultPoolSize() when size
// is not positive) with a queue of the same size. It stops when ctx ends or
// Close is called.
func NewDynamic(ctx context.Context, size int) *DynamicPool {
	if size <= 0 {
		size = workers.DefaultPoolSize()
	}
	ctx, cancel := context.WithCancel(ctx)
	pool := workers.NewPool(ctx, workers.PoolParams[func()]{
		Workers: size, QueueSize: size,
		Callback: func(task func()) error {
			runSafely(task)
			return nil
		},
	})
	pool.Run()
	dynamic := &DynamicPool{ctx: ctx, cancel: cancel, pool: pool, size: size, signal: make(chan struct{}, 1), done: make(chan struct{})}
	go dynamic.manage()
	return dynamic
}

// Size is the number of tasks the pool runs at once.
func (pool *DynamicPool) Size() int { return pool.size }

// Backlog is the number of pushed tasks not yet handed to a worker queue.
func (pool *DynamicPool) Backlog() int {
	pool.mu.Lock()
	defer pool.mu.Unlock()
	return pool.waiting
}

// Push schedules task without blocking. It reports ErrClosed after Close or
// once the pool's context ended; the task then never runs.
func (pool *DynamicPool) Push(task func()) error {
	pool.mu.Lock()
	defer pool.mu.Unlock()
	if pool.closed || pool.ctx.Err() != nil {
		return ErrClosed
	}
	if pool.waiting == 0 {
		select {
		case pool.pool.Queue() <- task:
			return nil
		default:
		}
	}
	pool.backlog = append(pool.backlog, task)
	pool.waiting++
	select {
	case pool.signal <- struct{}{}:
	default:
	}
	return nil
}

// Close stops the management goroutine and the workers. Running tasks finish;
// queued and backlog tasks are dropped.
func (pool *DynamicPool) Close() {
	pool.once.Do(func() {
		pool.mu.Lock()
		pool.closed = true
		pool.mu.Unlock()
		pool.cancel()
		<-pool.done
		pool.pool.Wait()
		pool.mu.Lock()
		pool.backlog, pool.waiting = nil, 0
		pool.mu.Unlock()
	})
}

// manage moves backlog tasks to the worker queue, oldest first, blocking only
// itself while the queue is full.
func (pool *DynamicPool) manage() {
	defer close(pool.done)
	for {
		select {
		case <-pool.ctx.Done():
			return
		case <-pool.signal:
		}
		for {
			pool.mu.Lock()
			if len(pool.backlog) == 0 {
				pool.mu.Unlock()
				break
			}
			task := pool.backlog[0]
			pool.backlog[0] = nil
			pool.backlog = pool.backlog[1:]
			pool.mu.Unlock()
			select {
			case pool.pool.Queue() <- task:
			case <-pool.ctx.Done():
				return
			}
			pool.mu.Lock()
			pool.waiting--
			pool.mu.Unlock()
		}
	}
}

// runSafely runs task; a panic ends only that task.
func runSafely(task func()) {
	defer func() { _ = recover() }()
	task()
}
