// Package scheduler dispatches durable deadlines. An Engine keeps a bounded
// heap of the nearest deadlines read from a Source, claims due work up to the
// free Capacity and hands each claim to a Dispatcher. The Source stays the
// authority: heap membership never authorizes dispatch, and every claim is
// rechecked by the Source. Applications own what work means and when it is
// eligible; persistence (for example a database table with fenced leases)
// implements Source.
package scheduler

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"
)

var (
	// ErrConfiguration rejects an invalid configuration.
	ErrConfiguration = errors.New("scheduler: invalid configuration")
	// ErrFence reports that the source's ownership or a work revision changed.
	ErrFence = errors.New("scheduler: ownership or revision changed")
	// ErrState rejects a request the engine or a work item cannot take in its state.
	ErrState = errors.New("scheduler: invalid work state")
)

// Config bounds one engine. MaximumBatch is the most work claimed at once,
// MaximumCache the most deadlines a read may return, LookAhead how far ahead a
// read looks. ReconcileInterval and RenewInterval bound the time between
// reads; DatabaseTimeout bounds each Source call and must stay below
// LeaseDuration, which RenewInterval renews at least three times.
type Config struct {
	MaximumBatch, MaximumCache                                                  int
	LookAhead, ReconcileInterval, DatabaseTimeout, LeaseDuration, RenewInterval time.Duration
}

// Validate checks that the configuration is internally consistent. It sets no
// upper limits: the application decides those.
func (config Config) Validate() error {
	if config.MaximumBatch < 1 || config.MaximumCache < 1 || config.LookAhead <= 0 || config.ReconcileInterval <= 0 || config.DatabaseTimeout <= 0 || config.LeaseDuration <= 0 || config.RenewInterval <= 0 || config.RenewInterval > config.LeaseDuration/3 || config.DatabaseTimeout >= config.LeaseDuration {
		return ErrConfiguration
	}
	return nil
}

// Deadline is one pending schedule: its revision changes when it is updated
// or cancelled.
type Deadline struct {
	ID       string
	Revision int64
	At       time.Time
}

// Snapshot is one bounded read: the source's clock when the read started, the
// nearest deadlines, and the next deadline beyond them, if any.
type Snapshot struct {
	DatabaseTime time.Time
	Deadlines    []Deadline
	Next         *time.Time
}

// Lease is the fenced ownership a source claims work under.
type Lease struct {
	Owner string
	Fence int64
}

// Work is one claimed run of a schedule.
type Work struct {
	ID, ScheduleID  string
	Revision, Fence int64
	Lease           Lease
	ScheduledFor    time.Time
}

// Source performs bounded authoritative reads/claims and applies application
// policy in its own transaction. Heap membership never authorizes dispatch.
type Source interface {
	Inspect(context.Context, time.Duration, int) (Snapshot, error)
	Claim(context.Context, int) ([]Work, error)
	Relinquish(context.Context) error
}

// Dispatcher runs one claimed work item. It runs on its own goroutine and
// holds one unit of capacity until it returns.
type Dispatcher interface {
	Dispatch(context.Context, Work) error
}

// Capacity limits how much claimed work runs at once. Changed signals that
// released capacity may admit more work.
type Capacity interface {
	Reserve(int) int
	Release(int, bool)
	Changed() <-chan struct{}
}

// Clock is the engine's time source; tests substitute their own.
type Clock interface {
	Now() time.Time
	NewTimer(time.Duration) Timer
}

// Timer is a resettable timer of a Clock.
type Timer interface {
	C() <-chan time.Time
	Reset(time.Duration)
	Stop()
}

// WallClock is the system clock.
type WallClock struct{}

func (clock WallClock) Now() time.Time                 { return time.Now() }
func (clock WallClock) NewTimer(d time.Duration) Timer { return wallTimer{time.NewTimer(d)} }

type wallTimer struct{ *time.Timer }

func (timer wallTimer) C() <-chan time.Time   { return timer.Timer.C }
func (timer wallTimer) Reset(d time.Duration) { timer.Timer.Reset(d) }
func (timer wallTimer) Stop()                 { timer.Timer.Stop() }

// Slots is a fixed number of capacity units.
type Slots struct {
	mu          sync.Mutex
	limit, used int
	wake        chan struct{}
}

// NewSlots creates limit units of capacity; limit must be positive.
func NewSlots(limit int) (*Slots, error) {
	if limit < 1 {
		return nil, ErrConfiguration
	}
	return &Slots{limit: limit, wake: make(chan struct{}, 1)}, nil
}
func (slots *Slots) Reserve(n int) int {
	slots.mu.Lock()
	defer slots.mu.Unlock()
	n = min(n, slots.limit-slots.used)
	if n < 0 {
		return 0
	}
	slots.used += n
	return n
}
func (slots *Slots) Release(n int, notify bool) {
	slots.mu.Lock()
	slots.used -= n
	if slots.used < 0 {
		panic("scheduler: capacity released twice")
	}
	slots.mu.Unlock()
	if !notify {
		return
	}
	select {
	case slots.wake <- struct{}{}:
	default:
	}
}
func (slots *Slots) Changed() <-chan struct{} { return slots.wake }

// Metrics counts the engine's reads, claims and dispatches. Every field is
// safe to read while the engine runs.
type Metrics struct {
	Reads, ReadErrors, Claims, ClaimErrors, Dispatched, DispatchErrors, LeaseLosses       atomic.Uint64
	Active, CacheDepth, OldestDueNanoseconds, DatabaseNanoseconds, DispatchLagNanoseconds atomic.Int64
}
