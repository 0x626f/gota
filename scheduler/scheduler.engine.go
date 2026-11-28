package scheduler

import (
	"container/heap"
	"context"
	"errors"
	"sync"
	"time"
)

type deadlines []Deadline

func (queue deadlines) Len() int { return len(queue) }
func (queue deadlines) Less(i, j int) bool {
	if queue[i].At.Equal(queue[j].At) {
		return queue[i].ID < queue[j].ID
	}
	return queue[i].At.Before(queue[j].At)
}
func (queue deadlines) Swap(i, j int)   { queue[i], queue[j] = queue[j], queue[i] }
func (queue *deadlines) Push(value any) { *queue = append(*queue, value.(Deadline)) }
func (queue *deadlines) Pop() any {
	old := *queue
	value := old[len(old)-1]
	*queue = old[:len(old)-1]
	return value
}

// Engine reads deadlines from a Source and dispatches due work. Start it
// once per owner; Stop drains the dispatched work and relinquishes the source.
type Engine struct {
	source   Source
	dispatch Dispatcher
	capacity Capacity
	clock    Clock
	metrics  *Metrics
	config   Config
	wake     chan struct{}
	mu       sync.Mutex
	cancel   context.CancelFunc
	done     chan struct{}
}

// New validates config and builds a stopped engine. metrics may be nil.
func New(config Config, source Source, dispatch Dispatcher, capacity Capacity, clock Clock, metrics *Metrics) (*Engine, error) {
	if err := config.Validate(); err != nil {
		return nil, err
	}
	if source == nil || dispatch == nil || capacity == nil || clock == nil {
		return nil, ErrConfiguration
	}
	if metrics == nil {
		metrics = new(Metrics)
	}
	return &Engine{config: config, source: source, dispatch: dispatch, capacity: capacity, clock: clock, metrics: metrics, wake: make(chan struct{}, 1)}, nil
}

// Wake is a coalesced post-commit hint. A lost hint is covered by reconciliation.
func (engine *Engine) Wake() {
	select {
	case engine.wake <- struct{}{}:
	default:
	}
}

// Start runs the engine until parent ends or Stop is called. It fails with
// ErrState while a previous run is still active.
func (engine *Engine) Start(parent context.Context) error {
	engine.mu.Lock()
	defer engine.mu.Unlock()
	if engine.done != nil {
		select {
		case <-engine.done:
			engine.done = nil
		default:
			return ErrState
		}
	}
	ctx, cancel := context.WithCancel(parent)
	engine.cancel = cancel
	engine.done = make(chan struct{})
	go engine.loop(ctx, engine.done)
	return nil
}

// Stop ends the run and waits until dispatched work returned and the source
// was relinquished, or ctx ends.
func (engine *Engine) Stop(ctx context.Context) error {
	engine.mu.Lock()
	done := engine.done
	if engine.cancel != nil {
		engine.cancel()
	}
	engine.mu.Unlock()
	if done == nil {
		return nil
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Update replaces the configuration of a running or stopped engine.
func (engine *Engine) Update(config Config) error {
	if err := config.Validate(); err != nil {
		return err
	}
	engine.mu.Lock()
	engine.config = config
	engine.mu.Unlock()
	engine.Wake()
	return nil
}
func (engine *Engine) configuration() Config {
	engine.mu.Lock()
	defer engine.mu.Unlock()
	return engine.config
}
func (engine *Engine) loop(ctx context.Context, done chan struct{}) {
	var active sync.WaitGroup
	defer func() {
		active.Wait()
		cleanup, cancel := context.WithTimeout(context.Background(), engine.configuration().DatabaseTimeout)
		defer cancel()
		_ = engine.source.Relinquish(cleanup)
		close(done)
	}()
	timer := engine.clock.NewTimer(0)
	defer timer.Stop()
	// armed is the deadline the timer was set for from the last read; when the
	// timer fires for it, the work is claimed before the next read, keeping a
	// database read off the path from a deadline to its dispatch.
	var armed *time.Time
	for {
		fired := false
		select {
		case <-ctx.Done():
			return
		case <-timer.C():
			fired = true
		case <-engine.wake:
		case <-engine.capacity.Changed():
		}
		if ctx.Err() != nil {
			return
		}
		config := engine.configuration()
		if fired && armed != nil {
			// Claim rechecks due work authoritatively: an early timer claims nothing.
			engine.claimDue(ctx, config, &active, *armed)
		}
		armed = nil
		delay := min(config.ReconcileInterval, config.RenewInterval)
		started := engine.clock.Now()
		query, cancel := context.WithTimeout(ctx, config.DatabaseTimeout)
		snapshot, err := engine.source.Inspect(query, config.LookAhead, config.MaximumCache)
		cancel()
		engine.metrics.Reads.Add(1)
		engine.metrics.DatabaseNanoseconds.Store(engine.clock.Now().Sub(started).Nanoseconds())
		if err != nil {
			engine.metrics.ReadErrors.Add(1)
			if errors.Is(err, ErrFence) {
				engine.metrics.LeaseLosses.Add(1)
			}
			timer.Reset(delay)
			continue
		}
		if len(snapshot.Deadlines) > config.MaximumCache || snapshot.DatabaseTime.IsZero() {
			engine.metrics.ReadErrors.Add(1)
			timer.Reset(delay)
			continue
		}
		// Replacing the bounded heap invalidates updated/cancelled revisions. No stale
		// callback or unbounded per-schedule timer remains after a configuration wake.
		cache := deadlines(snapshot.Deadlines)
		heap.Init(&cache)
		engine.metrics.CacheDepth.Store(int64(len(cache)))
		var nearest *time.Time
		if len(cache) > 0 {
			at := cache[0].At
			nearest = &at
		}
		if snapshot.Next != nil && (nearest == nil || snapshot.Next.Before(*nearest)) {
			nearest = snapshot.Next
		}
		engine.metrics.OldestDueNanoseconds.Store(0)
		due := nearest != nil && !nearest.After(snapshot.DatabaseTime)
		if due {
			engine.metrics.OldestDueNanoseconds.Store(snapshot.DatabaseTime.Sub(*nearest).Nanoseconds())
			if engine.claimDue(ctx, config, &active, snapshot.DatabaseTime) {
				delay = min(delay, time.Millisecond)
			}
		} else if nearest != nil {
			// The read's time is the database clock when the read started; the
			// time it took has already passed, so the timer fires on the deadline.
			until := nearest.Sub(snapshot.DatabaseTime) - engine.clock.Now().Sub(started)
			if until <= delay {
				delay, armed = until, nearest
			}
		}
		timer.Reset(max(time.Millisecond, delay))
	}
}

// claimDue claims as much due work as capacity allows and dispatches it
// without waiting. It reports whether the batch filled the free capacity, so
// more due work may remain.
func (engine *Engine) claimDue(ctx context.Context, config Config, active *sync.WaitGroup, now time.Time) bool {
	free := engine.capacity.Reserve(config.MaximumBatch)
	if free == 0 {
		return false
	}
	query, cancel := context.WithTimeout(ctx, config.DatabaseTimeout)
	batch, err := engine.source.Claim(query, free)
	cancel()
	engine.metrics.Claims.Add(1)
	if err != nil || len(batch) > free {
		engine.capacity.Release(free, false)
		engine.metrics.ClaimErrors.Add(1)
		return false
	}
	// Releasing zero unused slots must not create a self-wake busy loop.
	if free > len(batch) {
		engine.capacity.Release(free-len(batch), false)
	}
	for _, work := range batch {
		active.Add(1)
		engine.metrics.Active.Add(1)
		engine.metrics.Dispatched.Add(1)
		engine.metrics.DispatchLagNanoseconds.Store(max(0, now.Sub(work.ScheduledFor).Nanoseconds()))
		go func(work Work) {
			defer active.Done()
			defer engine.capacity.Release(1, true)
			defer engine.metrics.Active.Add(-1)
			if engine.dispatch.Dispatch(ctx, work) != nil {
				engine.metrics.DispatchErrors.Add(1)
			}
		}(work)
	}
	// Bounded refill when more due rows exist; capacity signaling handles saturation.
	return len(batch) == free
}
