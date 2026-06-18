package workers

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"context"
)

// --- NewWorkerOnTicker ---

func TestNewWorkerOnTicker_ImmediateExecution(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	executed := make(chan struct{}, 1)
	task := func() error {
		select {
		case executed <- struct{}{}:
		default:
		}
		return nil
	}

	w := NewWorkerOnTicker(ctx, task, 10*time.Second)
	w.Run()

	select {
	case <-executed:
	case <-time.After(100 * time.Millisecond):
		t.Fatal("task was not executed immediately after Run()")
	}
}

func TestNewWorkerOnTicker_PeriodicExecution(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var count int32
	task := func() error {
		atomic.AddInt32(&count, 1)
		return nil
	}

	w := NewWorkerOnTicker(ctx, task, 40*time.Millisecond)
	w.Run()
	time.Sleep(220 * time.Millisecond)

	// immediate + ~4 ticks in 220ms with 40ms interval
	if atomic.LoadInt32(&count) < 4 {
		t.Errorf("expected at least 4 executions, got %d", atomic.LoadInt32(&count))
	}
}

func TestNewWorkerOnTicker_StopsOnContextCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())

	var count int32
	task := func() error {
		atomic.AddInt32(&count, 1)
		return nil
	}

	w := NewWorkerOnTicker(ctx, task, 20*time.Millisecond)
	w.Run()
	time.Sleep(80 * time.Millisecond)

	cancel()
	time.Sleep(30 * time.Millisecond)

	snapshot := atomic.LoadInt32(&count)
	time.Sleep(80 * time.Millisecond)

	if atomic.LoadInt32(&count) != snapshot {
		t.Errorf("task continued executing after context cancellation")
	}
}

func TestNewWorkerOnTicker_RunIsIdempotent(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var count int32
	task := func() error {
		atomic.AddInt32(&count, 1)
		return nil
	}

	w := NewWorkerOnTicker(ctx, task, 10*time.Second)
	w.Run()
	w.Run()
	w.Run()

	time.Sleep(50 * time.Millisecond)

	if atomic.LoadInt32(&count) != 1 {
		t.Errorf("expected exactly 1 execution from idempotent Run(), got %d", atomic.LoadInt32(&count))
	}
}

func TestNewWorkerOnTicker_OnErrorCalled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	expectedErr := errors.New("task failed")
	errCh := make(chan error, 1)

	task := func() error { return expectedErr }

	w := NewWorkerOnTicker(ctx, task, 10*time.Second)
	returned := w.OnError(func(err error) {
		select {
		case errCh <- err:
		default:
		}
	})
	if returned != w {
		t.Fatal("OnError did not return the worker instance")
	}
	w.Run()

	select {
	case err := <-errCh:
		if err != expectedErr {
			t.Errorf("expected %v, got %v", expectedErr, err)
		}
	case <-time.After(100 * time.Millisecond):
		t.Fatal("onError was not called after task returned error")
	}
}

func TestNewWorkerOnTicker_OnRecoveryCalled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	recovered := make(chan any, 1)

	task := func() error {
		panic("unexpected failure")
	}

	w := NewWorkerOnTicker(ctx, task, 10*time.Second)
	returned := w.OnRecovery(func(reason any) {
		select {
		case recovered <- reason:
		default:
		}
	})
	if returned != w {
		t.Fatal("OnRecovery did not return the worker instance")
	}
	w.Run()

	select {
	case reason := <-recovered:
		if reason != "unexpected failure" {
			t.Errorf("unexpected recovery value: %v", reason)
		}
	case <-time.After(100 * time.Millisecond):
		t.Fatal("onRecovery was not called after task panicked")
	}
}

func TestNewWorkerOnTicker_OnFinishCalledOnContextCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())

	finished := make(chan struct{}, 1)
	task := func() error { return nil }

	w := NewWorkerOnTicker(ctx, task, time.Hour)
	returned := w.OnFinish(func() {
		select {
		case finished <- struct{}{}:
		default:
		}
	})
	if returned != w {
		t.Fatal("OnFinish did not return the worker instance")
	}
	w.Run()

	cancel()

	select {
	case <-finished:
	case <-time.After(100 * time.Millisecond):
		t.Fatal("onFinish was not called after context cancellation")
	}
}

// --- NewWorkerOnSignal ---

func TestNewWorkerOnSignal_ExecutesOnSignal(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	executed := make(chan struct{}, 1)
	task := func() error {
		select {
		case executed <- struct{}{}:
		default:
		}
		return nil
	}

	signal := make(chan struct{}, 1)
	w := NewWorkerOnSignal(ctx, task, signal)
	w.Run()

	signal <- struct{}{}

	select {
	case <-executed:
	case <-time.After(100 * time.Millisecond):
		t.Fatal("task was not executed after signal")
	}
}

func TestNewWorkerOnSignal_MultipleSignals(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var count int32
	task := func() error {
		atomic.AddInt32(&count, 1)
		return nil
	}

	signal := make(chan struct{}, 5)
	w := NewWorkerOnSignal(ctx, task, signal)
	w.Run()

	for i := 0; i < 3; i++ {
		signal <- struct{}{}
	}
	time.Sleep(80 * time.Millisecond)

	if atomic.LoadInt32(&count) != 3 {
		t.Errorf("expected 3 executions, got %d", atomic.LoadInt32(&count))
	}
}

func TestNewWorkerOnSignal_StopsOnContextCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())

	var count int32
	task := func() error {
		atomic.AddInt32(&count, 1)
		return nil
	}

	signal := make(chan struct{}, 10)
	w := NewWorkerOnSignal(ctx, task, signal)
	w.Run()

	signal <- struct{}{}
	time.Sleep(30 * time.Millisecond)

	cancel()
	time.Sleep(30 * time.Millisecond)

	snapshot := atomic.LoadInt32(&count)

	signal <- struct{}{}
	signal <- struct{}{}
	time.Sleep(50 * time.Millisecond)

	if atomic.LoadInt32(&count) != snapshot {
		t.Errorf("task executed after context cancellation")
	}
}

func TestNewWorkerOnSignal_OnFinishCalledOnContextCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())

	finished := make(chan struct{}, 1)
	task := func() error { return nil }

	signal := make(chan struct{})
	w := NewWorkerOnSignal(ctx, task, signal)
	w.OnFinish(func() {
		select {
		case finished <- struct{}{}:
		default:
		}
	})
	w.Run()

	cancel()

	select {
	case <-finished:
	case <-time.After(100 * time.Millisecond):
		t.Fatal("onFinish was not called after context cancellation")
	}
}

func TestNewWorkerOnSignal_ClosedChannelStops(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var count int32
	task := func() error {
		atomic.AddInt32(&count, 1)
		return nil
	}

	signal := make(chan struct{}, 2)
	w := NewWorkerOnSignal(ctx, task, signal)
	w.Run()

	signal <- struct{}{}
	time.Sleep(30 * time.Millisecond)

	close(signal)
	time.Sleep(30 * time.Millisecond)

	snapshot := atomic.LoadInt32(&count)
	time.Sleep(50 * time.Millisecond)

	if atomic.LoadInt32(&count) != snapshot {
		t.Errorf("task executed after signal channel was closed")
	}
}

func TestNewWorkerOnSignal_OnFinishCalledOnClosedChannel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	finished := make(chan struct{}, 1)
	task := func() error { return nil }

	signal := make(chan struct{})
	w := NewWorkerOnSignal(ctx, task, signal)
	w.OnFinish(func() {
		select {
		case finished <- struct{}{}:
		default:
		}
	})
	w.Run()

	close(signal)

	select {
	case <-finished:
	case <-time.After(100 * time.Millisecond):
		t.Fatal("onFinish was not called after signal channel was closed")
	}
}

func TestNewWorkerOnSignal_OnErrorCalled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	expectedErr := errors.New("task failed")
	errCh := make(chan error, 1)

	task := func() error { return expectedErr }

	signal := make(chan struct{}, 1)
	w := NewWorkerOnSignal(ctx, task, signal)
	w.OnError(func(err error) {
		select {
		case errCh <- err:
		default:
		}
	})
	w.Run()

	signal <- struct{}{}

	select {
	case err := <-errCh:
		if err != expectedErr {
			t.Errorf("expected %v, got %v", expectedErr, err)
		}
	case <-time.After(100 * time.Millisecond):
		t.Fatal("onError was not called after task returned error")
	}
}

// --- NewWorkerOnEvent ---

func TestNewWorkerOnEvent_ExecutesWithPayload(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	result := make(chan string, 1)
	callback := func(val string) error {
		result <- val
		return nil
	}

	signal := make(chan string, 1)
	w := NewWorkerOnEvent(ctx, callback, signal)
	w.Run()

	signal <- "hello"

	select {
	case val := <-result:
		if val != "hello" {
			t.Errorf("expected %q, got %q", "hello", val)
		}
	case <-time.After(100 * time.Millisecond):
		t.Fatal("callback was not called after event")
	}
}

func TestNewWorkerOnEvent_MultipleEvents(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var count int32
	callback := func(_ int) error {
		atomic.AddInt32(&count, 1)
		return nil
	}

	signal := make(chan int, 10)
	w := NewWorkerOnEvent(ctx, callback, signal)
	w.Run()

	for i := 0; i < 5; i++ {
		signal <- i
	}
	time.Sleep(100 * time.Millisecond)

	if atomic.LoadInt32(&count) != 5 {
		t.Errorf("expected 5 executions, got %d", atomic.LoadInt32(&count))
	}
}

func TestNewWorkerOnEvent_StructPayload(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	type Message struct {
		ID   int
		Text string
	}

	result := make(chan Message, 1)
	callback := func(msg Message) error {
		result <- msg
		return nil
	}

	signal := make(chan Message, 1)
	w := NewWorkerOnEvent(ctx, callback, signal)
	w.Run()

	expected := Message{ID: 42, Text: "hello"}
	signal <- expected

	select {
	case msg := <-result:
		if msg != expected {
			t.Errorf("expected %+v, got %+v", expected, msg)
		}
	case <-time.After(100 * time.Millisecond):
		t.Fatal("callback was not called after event")
	}
}

func TestNewWorkerOnEvent_StopsOnContextCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())

	var count int32
	callback := func(_ int) error {
		atomic.AddInt32(&count, 1)
		return nil
	}

	signal := make(chan int, 10)
	w := NewWorkerOnEvent(ctx, callback, signal)
	w.Run()

	signal <- 1
	signal <- 2
	time.Sleep(50 * time.Millisecond)

	cancel()
	time.Sleep(30 * time.Millisecond)

	snapshot := atomic.LoadInt32(&count)

	signal <- 3
	signal <- 4
	time.Sleep(50 * time.Millisecond)

	if atomic.LoadInt32(&count) != snapshot {
		t.Errorf("callback executed after context cancellation")
	}
}

func TestNewWorkerOnEvent_OnFinishCalledOnContextCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())

	finished := make(chan struct{}, 1)
	callback := func(_ int) error { return nil }

	signal := make(chan int)
	w := NewWorkerOnEvent(ctx, callback, signal)
	w.OnFinish(func() {
		select {
		case finished <- struct{}{}:
		default:
		}
	})
	w.Run()

	cancel()

	select {
	case <-finished:
	case <-time.After(100 * time.Millisecond):
		t.Fatal("onFinish was not called after context cancellation")
	}
}

func TestNewWorkerOnEvent_ClosedChannelStops(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var count int32
	callback := func(_ int) error {
		atomic.AddInt32(&count, 1)
		return nil
	}

	signal := make(chan int, 2)
	w := NewWorkerOnEvent(ctx, callback, signal)
	w.Run()

	signal <- 1
	time.Sleep(30 * time.Millisecond)

	close(signal)
	time.Sleep(30 * time.Millisecond)

	snapshot := atomic.LoadInt32(&count)
	time.Sleep(50 * time.Millisecond)

	if atomic.LoadInt32(&count) != snapshot {
		t.Errorf("callback executed after event channel was closed")
	}
}

func TestNewWorkerOnEvent_OnFinishCalledOnClosedChannel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	finished := make(chan struct{}, 1)
	callback := func(_ int) error { return nil }

	signal := make(chan int)
	w := NewWorkerOnEvent(ctx, callback, signal)
	w.OnFinish(func() {
		select {
		case finished <- struct{}{}:
		default:
		}
	})
	w.Run()

	close(signal)

	select {
	case <-finished:
	case <-time.After(100 * time.Millisecond):
		t.Fatal("onFinish was not called after event channel was closed")
	}
}

func TestNewWorkerOnEvent_OnErrorCalled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	expectedErr := errors.New("callback failed")
	errCh := make(chan error, 1)

	callback := func(_ string) error { return expectedErr }

	signal := make(chan string, 1)
	w := NewWorkerOnEvent(ctx, callback, signal)
	w.OnError(func(err error) {
		select {
		case errCh <- err:
		default:
		}
	})
	w.Run()

	signal <- "trigger"

	select {
	case err := <-errCh:
		if err != expectedErr {
			t.Errorf("expected %v, got %v", expectedErr, err)
		}
	case <-time.After(100 * time.Millisecond):
		t.Fatal("onError was not called after callback returned error")
	}
}

// --- NewWorkerLoop ---

func TestNewWorkerLoop_ExecutesUntilContextCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())

	started := make(chan struct{}, 2)
	release := make(chan struct{})
	task := func() error {
		started <- struct{}{}
		<-release
		return nil
	}

	w := NewWorkerLoop(ctx, task)
	w.Run()

	select {
	case <-started:
	case <-time.After(100 * time.Millisecond):
		t.Fatal("task was not executed")
	}

	release <- struct{}{}

	select {
	case <-started:
	case <-time.After(100 * time.Millisecond):
		t.Fatal("task was not executed again")
	}

	cancel()
	release <- struct{}{}

	select {
	case <-started:
		t.Fatal("task executed after context cancellation")
	case <-time.After(30 * time.Millisecond):
	}
}

func TestNewWorkerLoop_OnFinishCalledOnContextCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())

	started := make(chan struct{}, 1)
	release := make(chan struct{})
	finished := make(chan struct{}, 1)
	task := func() error {
		started <- struct{}{}
		<-release
		return nil
	}

	w := NewWorkerLoop(ctx, task)
	w.OnFinish(func() {
		select {
		case finished <- struct{}{}:
		default:
		}
	})
	w.Run()

	select {
	case <-started:
	case <-time.After(100 * time.Millisecond):
		t.Fatal("task was not executed")
	}

	cancel()
	release <- struct{}{}

	select {
	case <-finished:
	case <-time.After(100 * time.Millisecond):
		t.Fatal("onFinish was not called after context cancellation")
	}
}

func TestNewWorkerLoop_RunIsIdempotent(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	started := make(chan struct{}, 3)
	release := make(chan struct{})
	task := func() error {
		started <- struct{}{}
		<-release
		return nil
	}

	w := NewWorkerLoop(ctx, task)
	w.Run()
	w.Run()
	w.Run()

	select {
	case <-started:
	case <-time.After(100 * time.Millisecond):
		t.Fatal("task was not executed")
	}

	select {
	case <-started:
		t.Fatal("expected only one running loop after repeated Run calls")
	case <-time.After(30 * time.Millisecond):
	}

	cancel()
	release <- struct{}{}
}

func TestNewWorkerLoop_OnErrorCalled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	expectedErr := errors.New("loop failed")
	errCh := make(chan error, 1)
	task := func() error { return expectedErr }

	w := NewWorkerLoop(ctx, task)
	w.OnError(func(err error) {
		select {
		case errCh <- err:
			cancel()
		default:
		}
	})
	w.Run()

	select {
	case err := <-errCh:
		if err != expectedErr {
			t.Errorf("expected %v, got %v", expectedErr, err)
		}
	case <-time.After(100 * time.Millisecond):
		t.Fatal("onError was not called after task returned error")
	}
}

func TestNewWorkerLoop_OnRecoveryCalled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	recovered := make(chan any, 1)
	task := func() error {
		panic("loop panic")
	}

	w := NewWorkerLoop(ctx, task)
	w.OnRecovery(func(reason any) {
		select {
		case recovered <- reason:
			cancel()
		default:
		}
	})
	w.Run()

	select {
	case reason := <-recovered:
		if reason != "loop panic" {
			t.Errorf("unexpected recovery value: %v", reason)
		}
	case <-time.After(100 * time.Millisecond):
		t.Fatal("onRecovery was not called after task panicked")
	}
}

// --- NewWorkerContextTrigger ---

func TestNewWorkerContextTrigger_ProducesNextContextOnTrigger(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	initial, cancelInitial := context.WithCancel(context.Background())
	next, cancelNext := context.WithCancel(context.Background())
	defer cancelNext()

	var count int32
	produced := make(chan int, 2)
	producer := func() (context.Context, error) {
		currentCount := int(atomic.AddInt32(&count, 1))
		produced <- currentCount
		if currentCount == 1 {
			return next, nil
		}
		cancel()
		return context.Background(), nil
	}

	w := NewWorkerContextTrigger(ctx, producer, initial)
	w.Run()

	cancelInitial()
	select {
	case count := <-produced:
		if count != 1 {
			t.Errorf("expected first production, got %d", count)
		}
	case <-time.After(100 * time.Millisecond):
		t.Fatal("producer was not called after initial context cancellation")
	}

	cancelNext()
	select {
	case count := <-produced:
		if count != 2 {
			t.Errorf("expected second production, got %d", count)
		}
	case <-time.After(100 * time.Millisecond):
		t.Fatal("producer was not called after next context cancellation")
	}
}

func TestNewWorkerContextTrigger_OnFinishCalledOnContextCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	initial := context.Background()
	finished := make(chan struct{}, 1)

	w := NewWorkerContextTrigger(ctx, func() (context.Context, error) {
		t.Fatal("producer should not run when worker context is cancelled first")
		return nil, nil
	}, initial)
	w.OnFinish(func() {
		select {
		case finished <- struct{}{}:
		default:
		}
	})
	w.Run()

	cancel()

	select {
	case <-finished:
	case <-time.After(100 * time.Millisecond):
		t.Fatal("onFinish was not called after context cancellation")
	}
}

func TestNewWorkerContextTrigger_ProducerErrorCallsOnErrorAndFinishes(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	initial, cancelInitial := context.WithCancel(context.Background())
	expectedErr := errors.New("producer failed")
	errCh := make(chan error, 1)
	finished := make(chan struct{}, 1)

	w := NewWorkerContextTrigger(ctx, func() (context.Context, error) {
		return nil, expectedErr
	}, initial)
	w.OnError(func(err error) {
		select {
		case errCh <- err:
		default:
		}
	})
	w.OnFinish(func() {
		select {
		case finished <- struct{}{}:
		default:
		}
	})
	w.Run()

	cancelInitial()

	select {
	case err := <-errCh:
		if err != expectedErr {
			t.Errorf("expected %v, got %v", expectedErr, err)
		}
	case <-time.After(100 * time.Millisecond):
		t.Fatal("onError was not called after producer returned error")
	}

	select {
	case <-finished:
	case <-time.After(100 * time.Millisecond):
		t.Fatal("onFinish was not called after producer returned error")
	}
}

func TestNewWorkerContextTrigger_ProducerErrorWithoutOnErrorFinishes(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	initial, cancelInitial := context.WithCancel(context.Background())
	finished := make(chan struct{}, 1)

	w := NewWorkerContextTrigger(ctx, func() (context.Context, error) {
		return nil, errors.New("producer failed")
	}, initial)
	w.OnFinish(func() {
		select {
		case finished <- struct{}{}:
		default:
		}
	})
	w.Run()

	cancelInitial()

	select {
	case <-finished:
	case <-time.After(100 * time.Millisecond):
		t.Fatal("onFinish was not called after producer returned error without onError")
	}
}

func TestNewWorkerContextTrigger_OnRecoveryCalled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	initial, cancelInitial := context.WithCancel(context.Background())
	recovered := make(chan any, 1)

	w := NewWorkerContextTrigger(ctx, func() (context.Context, error) {
		panic("producer panic")
	}, initial)
	w.OnRecovery(func(reason any) {
		select {
		case recovered <- reason:
		default:
		}
	})
	w.Run()

	cancelInitial()

	select {
	case reason := <-recovered:
		if reason != "producer panic" {
			t.Errorf("unexpected recovery value: %v", reason)
		}
	case <-time.After(100 * time.Millisecond):
		t.Fatal("onRecovery was not called after producer panicked")
	}
}
