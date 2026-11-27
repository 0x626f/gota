package workers

import (
	"context"
	"errors"
	"runtime"
	"sync"
)

// ErrClosed reports a payload pushed to a pool that is closed or whose
// context ended; the payload is never processed.
var ErrClosed = errors.New("workers: pool is closed")

// IPool is the interface implemented by worker pools.
type IPool[T any] interface {
	Run()
	Queue() chan<- T
	Consume(<-chan T)
	Enqueue(T)
	Push(T) error
	Backlog() int
	Close()
	Wait()
	WorkerCount() int
	QueueSize() int
	OnError(ErrorHandler) IPool[T]
	OnRecovery(RecoveryHandler) IPool[T]
}

// Pool processes typed queue items from a channel with a fixed number of workers.
//
// Enqueue, Queue and Consume block while the queue is full. Push never blocks:
// a payload that does not fit waits in an unbounded backlog that the pool feeds
// to the queue, oldest first, so pushed payloads start in push order. Close
// stops Push, then the queue and the backlog drain; cancel the pool's context
// to drop pending payloads instead.
type Pool[T any] struct {
	ctx        context.Context
	callback   ArgTask[T]
	queue      chan T
	workers    int
	queueSize  int
	onError    ErrorHandler
	onRecovery RecoveryHandler
	runOnce    sync.Once
	closeOnce  sync.Once
	wg         sync.WaitGroup

	mu sync.Mutex
	// closed refuses Push and Batch sends; the queue closes once senders and
	// the backlog are done.
	closed  bool
	backlog []T
	// waiting counts backlog payloads plus the one being handed to the queue;
	// a pushed payload bypasses the backlog only when it is zero.
	waiting  int
	managed  bool
	signal   chan struct{}
	managing chan struct{}
	senders  sync.WaitGroup
}

// PoolParams contains configuration for a Pool.
type PoolParams[T any] struct {
	Callback  ArgTask[T]
	Workers   int
	QueueSize int
}

// DefaultPoolSize returns the default number of workers used by NewPool.
// It is runtime.NumCPU() - 1, with a minimum of 1.
func DefaultPoolSize() int {
	workers := runtime.NumCPU() - 1
	if workers < 1 {
		return 1
	}
	return workers
}

// NewPool creates a pool configured by params.
// Non-positive worker counts are replaced with DefaultPoolSize().
func NewPool[T any](ctx context.Context, params PoolParams[T]) *Pool[T] {
	if params.Workers <= 0 {
		params.Workers = DefaultPoolSize()
	}
	if params.QueueSize <= 0 {
		params.QueueSize = params.Workers
	}

	return &Pool[T]{
		ctx:       ctx,
		callback:  params.Callback,
		queue:     make(chan T, params.QueueSize),
		workers:   params.Workers,
		queueSize: params.QueueSize,
		signal:    make(chan struct{}, 1),
		managing:  make(chan struct{}),
	}
}

// Run starts the pool worker goroutines. Safe to call multiple times; only the
// first call has effect.
func (pool *Pool[T]) Run() {
	pool.runOnce.Do(func() {
		pool.wg.Add(pool.workers)
		for i := 0; i < pool.workers; i++ {
			go pool.runWorker()
		}
	})
}

func (pool *Pool[T]) runWorker() {
	defer pool.wg.Done()
	defer pool.recovery()

	for {
		select {
		case payload, ok := <-pool.queue:
			if !ok {
				return
			}
			pool.execute(payload)
		case <-pool.ctx.Done():
			return
		}
	}
}

func (pool *Pool[T]) execute(payload T) {
	defer pool.recovery()
	if err := pool.callback(payload); err != nil && pool.onError != nil {
		pool.onError(err)
	}
}

func (pool *Pool[T]) recovery() {
	if pool.onRecovery == nil {
		return
	}

	if err := recover(); err != nil {
		pool.onRecovery(err)
	}
}

// Queue returns the channel used to send items to the pool.
func (pool *Pool[T]) Queue() chan<- T {
	return pool.queue
}

// Consume starts a background worker that forwards values from source into the
// pool queue. The forwarding worker stops when source is closed or the pool
// context is cancelled.
//
// Forwarding uses the same queue as Enqueue and Queue, so it blocks while the
// pool queue is full.
func (pool *Pool[T]) Consume(source <-chan T) {
	NewWorkerOnEvent(pool.ctx, func(payload T) error {
		pool.queue <- payload
		return nil
	}, source).
		OnError(pool.onError).
		OnRecovery(pool.onRecovery).
		Run()
}

// Enqueue sends payload to the pool queue. It blocks while the queue is full.
func (pool *Pool[T]) Enqueue(payload T) {
	pool.queue <- payload
}

// Push queues payload without blocking. When the queue is full, or earlier
// pushed payloads still wait, it joins the backlog. It reports ErrClosed after
// Close or once the pool's context ended; the payload is then never processed.
func (pool *Pool[T]) Push(payload T) error {
	pool.mu.Lock()
	defer pool.mu.Unlock()
	if pool.closed || pool.ctx.Err() != nil {
		return ErrClosed
	}
	if pool.waiting == 0 {
		select {
		case pool.queue <- payload:
			return nil
		default:
		}
	}
	pool.backlog = append(pool.backlog, payload)
	pool.waiting++
	if !pool.managed {
		pool.managed = true
		go pool.manage()
	}
	select {
	case pool.signal <- struct{}{}:
	default:
	}
	return nil
}

// Backlog is the number of pushed payloads not yet handed to the queue.
func (pool *Pool[T]) Backlog() int {
	pool.mu.Lock()
	defer pool.mu.Unlock()
	return pool.waiting
}

// manage moves backlog payloads to the queue, oldest first, blocking only
// itself while the queue is full. After Close it drains the backlog and exits;
// when the pool's context ends it drops the backlog.
func (pool *Pool[T]) manage() {
	defer close(pool.managing)
	for {
		pool.mu.Lock()
		if len(pool.backlog) == 0 {
			closed := pool.closed
			pool.mu.Unlock()
			if closed {
				return
			}
			select {
			case <-pool.ctx.Done():
				pool.drop()
				return
			case <-pool.signal:
			}
			continue
		}
		payload := pool.backlog[0]
		var zero T
		pool.backlog[0] = zero
		pool.backlog = pool.backlog[1:]
		pool.mu.Unlock()
		select {
		case pool.queue <- payload:
		case <-pool.ctx.Done():
			pool.drop()
			return
		}
		pool.mu.Lock()
		pool.waiting--
		pool.mu.Unlock()
	}
}

func (pool *Pool[T]) drop() {
	pool.mu.Lock()
	pool.backlog, pool.waiting = nil, 0
	pool.mu.Unlock()
}

// send queues payload, blocking while the queue is full, unless the pool is
// closed (ErrClosed) or ctx or the pool's context ends.
func (pool *Pool[T]) send(ctx context.Context, payload T) error {
	pool.mu.Lock()
	if pool.closed {
		pool.mu.Unlock()
		return ErrClosed
	}
	pool.senders.Add(1)
	pool.mu.Unlock()
	defer pool.senders.Done()
	select {
	case pool.queue <- payload:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-pool.ctx.Done():
		return ErrClosed
	}
}

// Close stops Push, waits until the backlog and Batch sends in progress have
// reached the queue (workers must be running, or the pool's context ended),
// then closes the queue. Workers exit after queued items are processed or when
// ctx is cancelled; Wait waits for them. Enqueue, Queue and Consume must not
// send after Close.
func (pool *Pool[T]) Close() {
	pool.closeOnce.Do(func() {
		pool.mu.Lock()
		pool.closed = true
		managed := pool.managed
		pool.mu.Unlock()
		if managed {
			select {
			case pool.signal <- struct{}{}:
			default:
			}
		}
		pool.senders.Wait()
		if managed {
			<-pool.managing
		}
		close(pool.queue)
	})
}

// Wait blocks until all worker goroutines exit.
func (pool *Pool[T]) Wait() {
	pool.wg.Wait()
}

// WorkerCount returns the configured number of worker goroutines.
func (pool *Pool[T]) WorkerCount() int {
	return pool.workers
}

// QueueSize returns the configured queue capacity.
func (pool *Pool[T]) QueueSize() int {
	return pool.queueSize
}

func (pool *Pool[T]) OnError(onError ErrorHandler) IPool[T] {
	pool.onError = onError
	return pool
}

func (pool *Pool[T]) OnRecovery(onRecovery RecoveryHandler) IPool[T] {
	pool.onRecovery = onRecovery
	return pool
}
