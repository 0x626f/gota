package scheduler

import (
	"cmp"
	"context"
	"slices"
	"sync"
	"testing"
	"time"
)

type testClock struct {
	mu    sync.Mutex
	now   time.Time
	timer *testTimer
	armed chan struct{}
}
type testTimer struct {
	clock   *testClock
	channel chan time.Time
	at      time.Time
	active  bool
}

func newTestClock() *testClock {
	return &testClock{now: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), armed: make(chan struct{}, 64)}
}
func (clock *testClock) Now() time.Time { clock.mu.Lock(); defer clock.mu.Unlock(); return clock.now }
func (clock *testClock) NewTimer(d time.Duration) Timer {
	clock.mu.Lock()
	t := &testTimer{clock: clock, channel: make(chan time.Time, 1)}
	clock.timer = t
	clock.mu.Unlock()
	t.Reset(d)
	return t
}
func (timer *testTimer) C() <-chan time.Time { return timer.channel }
func (timer *testTimer) Reset(d time.Duration) {
	c := timer.clock
	c.mu.Lock()
	timer.at = c.now.Add(d)
	timer.active = true
	if d <= 0 {
		timer.active = false
		select {
		case timer.channel <- c.now:
		default:
		}
	}
	c.mu.Unlock()
	select {
	case c.armed <- struct{}{}:
	default:
	}
}
func (timer *testTimer) Stop() { timer.clock.mu.Lock(); timer.active = false; timer.clock.mu.Unlock() }
func (clock *testClock) advance(d time.Duration) {
	clock.mu.Lock()
	clock.now = clock.now.Add(d)
	if clock.timer != nil && clock.timer.active && !clock.timer.at.After(clock.now) {
		clock.timer.active = false
		select {
		case clock.timer.channel <- clock.now:
		default:
		}
	}
	clock.mu.Unlock()
}
func (clock *testClock) awaitArm(t *testing.T) {
	t.Helper()
	select {
	case <-clock.armed:
	case <-time.After(2 * time.Second):
		t.Fatal("scheduler did not rearm")
	}
}

type testSource struct {
	mu      sync.Mutex
	clock   *testClock
	entries map[string]Deadline
	// calls records the order of reads and claims.
	calls []string
}

func (source *testSource) put(id string, at time.Time, revision int64) {
	source.mu.Lock()
	source.entries[id] = Deadline{ID: id, At: at, Revision: revision}
	source.mu.Unlock()
}
func (source *testSource) Inspect(_ context.Context, horizon time.Duration, limit int) (Snapshot, error) {
	source.mu.Lock()
	defer source.mu.Unlock()
	source.calls = append(source.calls, "inspect")
	now := source.clock.Now()
	result := Snapshot{DatabaseTime: now}
	for _, value := range source.entries {
		if result.Next == nil || value.At.Before(*result.Next) {
			at := value.At
			result.Next = &at
		}
		if !value.At.After(now.Add(horizon)) {
			result.Deadlines = append(result.Deadlines, value)
		}
	}
	slices.SortFunc(result.Deadlines, func(left, right Deadline) int { return left.At.Compare(right.At) })
	if len(result.Deadlines) > limit {
		result.Deadlines = result.Deadlines[:limit]
	}
	return result, nil
}
func (source *testSource) Claim(_ context.Context, limit int) ([]Work, error) {
	source.mu.Lock()
	defer source.mu.Unlock()
	source.calls = append(source.calls, "claim")
	due := deadlines{}
	for _, entry := range source.entries {
		if !entry.At.After(source.clock.Now()) {
			due = append(due, entry)
		}
	}
	slices.SortFunc(due, func(left, right Deadline) int {
		return cmp.Or(left.At.Compare(right.At), cmp.Compare(left.ID, right.ID))
	})
	result := []Work{}
	for _, value := range due[:min(limit, len(due))] {
		delete(source.entries, value.ID)
		result = append(result, Work{ID: value.ID, Revision: value.Revision, ScheduledFor: value.At})
	}
	return result, nil
}

type testDispatch struct {
	calls   chan Work
	release chan struct{}
}

func (dispatch *testDispatch) Dispatch(ctx context.Context, work Work) error {
	select {
	case dispatch.calls <- work:
	case <-ctx.Done():
		return ctx.Err()
	}
	if dispatch.release != nil {
		select {
		case <-dispatch.release:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}
func testConfig() Config {
	return Config{MaximumBatch: 2, MaximumCache: 16, LookAhead: time.Minute, ReconcileInterval: time.Second, DatabaseTimeout: time.Second, LeaseDuration: 30 * time.Second, RenewInterval: 5 * time.Second}
}
func setupEngine(t *testing.T, blocked bool) (*Engine, *testClock, *testSource, *testDispatch) {
	t.Helper()
	clock := newTestClock()
	source := &testSource{clock: clock, entries: map[string]Deadline{}}
	dispatch := &testDispatch{calls: make(chan Work, 32)}
	if blocked {
		dispatch.release = make(chan struct{}, 32)
	}
	slots, _ := NewSlots(1)
	engine, err := New(testConfig(), source, dispatch, slots, clock, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := engine.Stop(ctx); err != nil {
			t.Error(err)
		}
	})
	return engine, clock, source, dispatch
}
func dispatched(t *testing.T, dispatch *testDispatch, id string) Work {
	t.Helper()
	select {
	case value := <-dispatch.calls:
		if value.ID != id {
			t.Fatalf("want %s got %s", id, value.ID)
		}
		return value
	case <-time.After(2 * time.Second):
		t.Fatalf("work %s not dispatched", id)
		return Work{}
	}
}
func TestAbsoluteDeadlinesEarlierInsertionAndLostWake(t *testing.T) {
	engine, clock, source, dispatch := setupEngine(t, false)
	start := clock.Now()
	source.put("A", start.Add(60*time.Second), 1)
	if err := engine.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	clock.awaitArm(t)
	clock.awaitArm(t)
	clock.advance(20 * time.Second)
	clock.awaitArm(t)
	source.put("B", start.Add(30*time.Second), 1)
	engine.Wake()
	clock.awaitArm(t)
	select {
	case value := <-dispatch.calls:
		t.Fatal("early execution", value)
	default:
	}
	clock.advance(10 * time.Second)
	dispatched(t, dispatch, "B")
	clock.awaitArm(t)
	clock.advance(30 * time.Second)
	dispatched(t, dispatch, "A")
	clock.awaitArm(t)
	// Omit all mutation wakes. The next bounded reconciliation discovers C.
	source.put("C", clock.Now(), 1)
	clock.advance(time.Second)
	dispatched(t, dispatch, "C")
}
func TestSaturationResumeRevisionCancellationAndClockShift(t *testing.T) {
	engine, clock, source, dispatch := setupEngine(t, true)
	now := clock.Now()
	source.put("A", now, 1)
	source.put("B", now, 1)
	source.put("cancelled", now.Add(time.Minute), 1)
	if err := engine.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	dispatched(t, dispatch, "A")
	clock.awaitArm(t)
	clock.awaitArm(t)
	clock.advance(time.Second)
	clock.awaitArm(t)
	reads := engine.metrics.Reads.Load()
	for range 10 {
		engine.Wake()
	}
	clock.awaitArm(t)
	if engine.metrics.Dispatched.Load() != 1 {
		t.Fatal("saturated worker overclaimed")
	}
	if engine.metrics.Reads.Load() > reads+10 {
		t.Fatal("saturation spun")
	}
	source.mu.Lock()
	delete(source.entries, "cancelled")
	source.mu.Unlock()
	source.put("B", now.Add(20*time.Second), 2)
	dispatch.release <- struct{}{}
	engine.Wake()
	clock.awaitArm(t)
	clock.advance(-10 * time.Second)
	engine.Wake()
	clock.awaitArm(t)
	select {
	case value := <-dispatch.calls:
		t.Fatal("clock reversal dispatched", value)
	default:
	}
	clock.advance(30 * time.Second)
	work := dispatched(t, dispatch, "B")
	if work.Revision != 2 {
		t.Fatal("stale revision dispatched")
	}
	dispatch.release <- struct{}{}
}

func TestHorizonRefillAndLifecycleUpdate(t *testing.T) {
	engine, clock, source, dispatch := setupEngine(t, false)
	config := testConfig()
	config.MaximumCache = 1
	config.LookAhead = time.Second
	if err := engine.Update(config); err != nil {
		t.Fatal(err)
	}
	source.put("outside", clock.Now().Add(10*time.Second), 1)
	if err := engine.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	clock.awaitArm(t)
	clock.awaitArm(t)
	// No cached entry exists, but authoritative next-deadline/fallback still wakes.
	if engine.metrics.CacheDepth.Load() != 0 {
		t.Fatal("horizon exceeded")
	}
	clock.advance(10 * time.Second)
	dispatched(t, dispatch, "outside")
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if err := engine.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	source.put("after-restart", clock.Now(), 1)
	if err := engine.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	dispatched(t, dispatch, "after-restart")
}

func (source *testSource) Relinquish(context.Context) error { return nil }

// TestArmedDeadlineClaimsBeforeReading keeps a database read off the path from
// a known deadline to its dispatch.
func TestArmedDeadlineClaimsBeforeReading(t *testing.T) {
	engine, clock, source, dispatch := setupEngine(t, false)
	source.put("A", clock.Now().Add(500*time.Millisecond), 1)
	if err := engine.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	clock.awaitArm(t)
	clock.awaitArm(t)
	source.mu.Lock()
	before := len(source.calls)
	source.mu.Unlock()
	clock.advance(500 * time.Millisecond)
	dispatched(t, dispatch, "A")
	source.mu.Lock()
	defer source.mu.Unlock()
	if len(source.calls) <= before || source.calls[before] != "claim" {
		t.Fatalf("calls after the deadline: %v", source.calls[before:])
	}
}
