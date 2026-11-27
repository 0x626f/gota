package workers

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
)

// NewTaskPool starts a pool of size workers, DefaultPoolSize() when size is
// not positive, with a queue of the same size, that runs each func() it
// receives. A task's panic is recovered and reported to OnError. Push runs a
// task without blocking; Batch runs a batch and waits for it.
func NewTaskPool(ctx context.Context, size int) *Pool[func()] {
	pool := NewPool(ctx, PoolParams[func()]{Workers: size, QueueSize: size, Callback: runTask})
	pool.Run()
	return pool
}

func runTask(task func()) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("workers: task panicked: %v", recovered)
		}
	}()
	task()
	return nil
}

// Batch runs task for every index in [0, count) on pool and returns each
// task's error by index; a panic becomes that task's error. It waits for every
// started task, so callers may read what the tasks wrote for their own index.
// A nil pool runs the tasks one after another. pool must run each func() it
// receives, as NewTaskPool's does. A task must not call Batch on its own pool:
// it would wait for workers it occupies.
//
// Tasks not started when ctx ends report ctx's error; tasks not started when
// the pool's context ends, or that the closed pool refused, report ErrClosed.
func Batch(ctx context.Context, pool *Pool[func()], count int, task func(context.Context, int) error) []error {
	failures := make([]error, count)
	if count == 0 {
		return failures
	}
	if pool == nil {
		for index := range count {
			if failures[index] = ctx.Err(); failures[index] == nil {
				failures[index] = batchTask(ctx, index, task)
			}
		}
		return failures
	}
	// Each job is claimed once: by the worker that runs it, or by the sweep
	// after the pool's workers stopped with jobs still queued.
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
				failures[index] = batchTask(ctx, index, task)
			}
		}
		if err := pool.send(ctx, job); err != nil {
			done.Done()
			failures[index] = err
			continue
		}
		enqueued[index] = true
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
		pool.Wait()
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

// batchTask runs one task, turning a panic into its error.
func batchTask(ctx context.Context, index int, task func(context.Context, int) error) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("workers: task %d panicked: %v", index, recovered)
		}
	}()
	return task(ctx, index)
}
