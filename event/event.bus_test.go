package event

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/0x626f/gota/workers"
)

// testEvent is a minimal Event implementation for tests.
type testEvent struct {
	id   ID
	data any
}

func (event testEvent) Id() ID       { return event.id }
func (event testEvent) Payload() any { return event.data }

func closeBus(bus *Bus) {
	bus.Close()
	bus.Wait()
}

// --- NewBus ---

func TestNewBus_NoArgs(t *testing.T) {
	bus := NewBus()
	defer closeBus(bus)

	if bus == nil {
		t.Fatal("expected non-nil bus")
	}
	if bus.routes == nil {
		t.Error("routes map should be initialized")
	}
	if bus.onError != nil {
		t.Error("onError should default to nil")
	}
	if bus.workerPool == nil {
		t.Fatal("workerPool should be initialized")
	}
	if bus.workerPool.WorkerCount() != workers.DefaultPoolSize() {
		t.Errorf("worker count = %d, want %d", bus.workerPool.WorkerCount(), workers.DefaultPoolSize())
	}
	if bus.workerPool.QueueSize() != bus.workerPool.WorkerCount() {
		t.Errorf("queue size = %d, want worker count %d", bus.workerPool.QueueSize(), bus.workerPool.WorkerCount())
	}
}

func TestNewBus_WithParams(t *testing.T) {
	called := false
	errHandler := func(ExecutionError) { called = true }

	bus := NewBus(BusParams{Workers: 2, QueueSize: 8, OnErr: errHandler})
	defer closeBus(bus)

	if bus.onError == nil {
		t.Fatal("onError should be set")
	}
	bus.onError(ExecutionError{})
	if !called {
		t.Error("onError was not set correctly")
	}
	if bus.workerPool.WorkerCount() != 2 {
		t.Errorf("worker count = %d, want 2", bus.workerPool.WorkerCount())
	}
	if bus.workerPool.QueueSize() != 8 {
		t.Errorf("queue size = %d, want 8", bus.workerPool.QueueSize())
	}
}

func TestNewBus_DefaultQueueSizeUsesResolvedWorkerCount(t *testing.T) {
	bus := NewBus(BusParams{Workers: 3})
	defer closeBus(bus)

	if bus.workerPool.QueueSize() != 3 {
		t.Errorf("queue size = %d, want resolved worker count 3", bus.workerPool.QueueSize())
	}
}

func TestNewBus_DefaultContextIsCancelledOnClose(t *testing.T) {
	bus := NewBus(BusParams{Workers: 1})

	if bus.params.Context == nil {
		t.Fatal("expected resolved context on params")
	}
	if err := bus.params.Context.Err(); err != nil {
		t.Fatalf("context should not be cancelled before close: %v", err)
	}

	closeBus(bus)

	if !errors.Is(bus.params.Context.Err(), context.Canceled) {
		t.Fatalf("expected context.Canceled after close, got %v", bus.params.Context.Err())
	}
}

func TestNewBus_ProvidedContextIsParentOfResolvedContext(t *testing.T) {
	parent, cancel := context.WithCancel(t.Context())
	defer cancel()

	bus := NewBus(BusParams{Workers: 1, Context: parent})
	defer closeBus(bus)

	if bus.params.Context == parent {
		t.Fatal("expected bus to store a child context, not the parent context directly")
	}

	cancel()

	if !errors.Is(bus.params.Context.Err(), context.Canceled) {
		t.Fatalf("expected child context to follow parent cancellation, got %v", bus.params.Context.Err())
	}
}

// --- Listen ---

func TestListen_RegistersHandler(t *testing.T) {
	bus := NewBus()
	defer closeBus(bus)

	err := bus.Listen(func(Event) error { return nil }, "foo")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, ok := bus.routes["foo"]; !ok {
		t.Error("handler not registered for 'foo'")
	}
}

func TestListen_RegistersHandlerForMultipleEvents(t *testing.T) {
	bus := NewBus()
	defer closeBus(bus)

	err := bus.Listen(func(Event) error { return nil }, "foo", "bar")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, ok := bus.routes["foo"]; !ok {
		t.Error("handler not registered for 'foo'")
	}
	if _, ok := bus.routes["bar"]; !ok {
		t.Error("handler not registered for 'bar'")
	}
}

func TestListen_NoEvents_ReturnsError(t *testing.T) {
	bus := NewBus()
	defer closeBus(bus)

	err := bus.Listen(func(Event) error { return nil })
	if err == nil || err.Error() != "no events specified for handler" {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(bus.routes) != 0 {
		t.Errorf("expected no registered handlers, got %d", len(bus.routes))
	}
}

func TestListen_DuplicateEvents_ReturnsErrorAndRegistersNonDuplicates(t *testing.T) {
	bus := NewBus()
	defer closeBus(bus)

	err := bus.Listen(func(Event) error { return nil }, "foo", "bar", "foo", "baz", "bar")
	if err == nil || err.Error() != "events [foo, bar] have been registered several times" {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, ok := bus.routes["baz"]; !ok {
		t.Error("handler not registered for non-duplicate event 'baz'")
	}
	if _, ok := bus.routes["foo"]; ok {
		t.Error("handler registered for duplicate event 'foo'")
	}
	if _, ok := bus.routes["bar"]; ok {
		t.Error("handler registered for duplicate event 'bar'")
	}
}

func TestListen_AlreadyRegisteredEvent_ReturnsErrorAndRegistersNonDuplicates(t *testing.T) {
	bus := NewBus(BusParams{Workers: 1})
	defer closeBus(bus)

	err := bus.Listen(func(Event) error { return errors.New("first") }, "foo")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	err = bus.Listen(func(Event) error { return errors.New("second") }, "foo", "bar")
	if err == nil || err.Error() != "events [foo] have been registered several times" {
		t.Fatalf("unexpected error: %v", err)
	}

	var got error
	bus.onError = func(err ExecutionError) { got = err.Root }
	bus.Send(testEvent{id: "foo"})
	closeBus(bus)

	if got == nil || got.Error() != "first" {
		t.Errorf("expected original 'first' error, got %v", got)
	}
	if _, ok := bus.routes["bar"]; !ok {
		t.Error("handler not registered for non-duplicate event 'bar'")
	}
}

// --- Send ---

func TestSend_CallsRegisteredHandler(t *testing.T) {
	bus := NewBus(BusParams{Workers: 1})

	var received any
	err := bus.Listen(func(e Event) error {
		received = e.Payload()
		return nil
	}, "ping")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	ev := testEvent{id: "ping", data: "payload"}
	bus.Send(ev)
	closeBus(bus)

	if received != ev.data {
		t.Errorf("handler received %v, want %v", received, ev.data)
	}
}

func TestSend_NoHandler_CallsOnError(t *testing.T) {
	var gotErr ExecutionError

	bus := NewBus(BusParams{
		Workers: 1,
		OnErr:   func(err ExecutionError) { gotErr = err },
	})

	ev := testEvent{id: "unregistered"}
	bus.Send(ev)
	closeBus(bus)

	if gotErr.Event != ev {
		t.Errorf("onError received wrong event: %v", gotErr.Event)
	}
	if gotErr.Root == nil {
		t.Error("expected an error from onError, got nil")
	}
	if gotErr.Cause != ErrorCauseMissingHandler {
		t.Errorf("expected missing handler cause, got %v", gotErr.Cause)
	}
}

func TestSend_NoHandler_NoOnError_NoPanic(t *testing.T) {
	bus := NewBus(BusParams{Workers: 1})
	bus.Send(testEvent{id: "ghost"}) // must not panic
	closeBus(bus)
}

func TestSend_AfterClose_ReturnsError(t *testing.T) {
	bus := NewBus(BusParams{Workers: 1})
	closeBus(bus)

	err := bus.Send(testEvent{id: "closed"})
	if !errors.Is(err, ErrBusClosed) {
		t.Fatalf("expected ErrBusClosed, got %v", err)
	}
}

func TestSend_HandlerError_CallsOnError(t *testing.T) {
	handlerErr := errors.New("handler failed")

	var gotErr ExecutionError
	bus := NewBus(BusParams{
		Workers: 1,
		OnErr:   func(err ExecutionError) { gotErr = err },
	})
	err := bus.Listen(func(Event) error { return handlerErr }, "boom")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	bus.Send(testEvent{id: "boom"})
	closeBus(bus)

	if gotErr.Root != handlerErr {
		t.Errorf("expected handler error, got %v", gotErr.Root)
	}
	if gotErr.Cause != ErrorCauseHandler {
		t.Errorf("expected handler cause, got %v", gotErr.Cause)
	}
}

func TestSend_HandlerPanic_CallsOnError(t *testing.T) {
	panicErr := errors.New("handler panic")

	var gotErr ExecutionError
	bus := NewBus(BusParams{
		Workers: 1,
		OnErr:   func(err ExecutionError) { gotErr = err },
	})
	err := bus.Listen(func(Event) error { panic(panicErr) }, "boom")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	bus.Send(testEvent{id: "boom"})
	closeBus(bus)

	if gotErr.Root != panicErr {
		t.Errorf("expected panic error, got %v", gotErr.Root)
	}
	if gotErr.Cause != ErrorCauseHandler {
		t.Errorf("expected handler cause, got %v", gotErr.Cause)
	}
}

func TestSend_HandlerError_NoOnError_NoPanic(t *testing.T) {
	bus := NewBus(BusParams{Workers: 1})
	err := bus.Listen(func(Event) error { return errors.New("oops") }, "boom")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	bus.Send(testEvent{id: "boom"}) // must not panic
	closeBus(bus)
}

func TestSend_HandlerSuccess_OnErrorNotCalled(t *testing.T) {
	called := false
	bus := NewBus(BusParams{
		Workers: 1,
		OnErr:   func(ExecutionError) { called = true },
	})
	err := bus.Listen(func(Event) error { return nil }, "ok")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	bus.Send(testEvent{id: "ok"})
	closeBus(bus)

	if called {
		t.Error("onError should not be called on handler success")
	}
}

func TestSend_PreAndPostProcessHooksCalledAroundHandler(t *testing.T) {
	bus := NewBus(BusParams{Workers: 1})

	calls := []string{}
	bus.OnPreProcess(func(Event) error {
		calls = append(calls, "pre")
		return nil
	})
	bus.OnPostProcess(func(Event) error {
		calls = append(calls, "post")
		return nil
	})

	err := bus.Listen(func(Event) error {
		calls = append(calls, "handler")
		return nil
	}, "ok")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	bus.Send(testEvent{id: "ok"})
	closeBus(bus)

	want := []string{"pre", "handler", "post"}
	if len(calls) != len(want) {
		t.Fatalf("calls = %v, want %v", calls, want)
	}
	for i := range want {
		if calls[i] != want[i] {
			t.Fatalf("calls = %v, want %v", calls, want)
		}
	}
}

func TestSend_PreProcessHookErrorStopsWhenBypassDisabled(t *testing.T) {
	hookErr := errors.New("pre failed")

	var gotErr ExecutionError
	handlerCalled := false
	postCalled := false
	bus := NewBus(BusParams{
		Workers: 1,
		OnErr:   func(err ExecutionError) { gotErr = err },
	})
	bus.OnPreProcess(func(Event) error { return hookErr })
	bus.OnPostProcess(func(Event) error {
		postCalled = true
		return nil
	})

	err := bus.Listen(func(Event) error {
		handlerCalled = true
		return nil
	}, "ok")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	bus.Send(testEvent{id: "ok"})
	closeBus(bus)

	if gotErr.Root != hookErr {
		t.Errorf("expected hook error, got %v", gotErr.Root)
	}
	if gotErr.Cause != ErrorCausePreprocess {
		t.Errorf("expected preprocess cause, got %v", gotErr.Cause)
	}
	if handlerCalled {
		t.Error("handler should not be called after pre-process hook failure")
	}
	if postCalled {
		t.Error("post-process hook should not be called after pre-process hook failure")
	}
}

func TestSend_PreProcessHookPanicCallsOnError(t *testing.T) {
	panicErr := errors.New("pre panic")

	var gotErr ExecutionError
	handlerCalled := false
	bus := NewBus(BusParams{
		Workers: 1,
		OnErr:   func(err ExecutionError) { gotErr = err },
	})
	bus.OnPreProcess(func(Event) error { panic(panicErr) })

	err := bus.Listen(func(Event) error {
		handlerCalled = true
		return nil
	}, "ok")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	bus.Send(testEvent{id: "ok"})
	closeBus(bus)

	if gotErr.Root != panicErr {
		t.Errorf("expected panic error, got %v", gotErr.Root)
	}
	if gotErr.Cause != ErrorCausePreprocess {
		t.Errorf("expected preprocess cause, got %v", gotErr.Cause)
	}
	if handlerCalled {
		t.Error("handler should not be called after pre-process hook panic")
	}
}

func TestSend_PreProcessHookErrorContinuesWhenBypassEnabled(t *testing.T) {
	hookErr := errors.New("pre failed")

	var gotErr ExecutionError
	handlerCalled := false
	postCalled := false
	bus := NewBus(BusParams{
		Workers:           1,
		BypassHookFailure: true,
		OnErr:             func(err ExecutionError) { gotErr = err },
	})
	bus.OnPreProcess(func(Event) error { return hookErr })
	bus.OnPostProcess(func(Event) error {
		postCalled = true
		return nil
	})

	err := bus.Listen(func(Event) error {
		handlerCalled = true
		return nil
	}, "ok")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	bus.Send(testEvent{id: "ok"})
	closeBus(bus)

	if gotErr.Root != hookErr {
		t.Errorf("expected hook error, got %v", gotErr.Root)
	}
	if gotErr.Cause != ErrorCausePreprocess {
		t.Errorf("expected preprocess cause, got %v", gotErr.Cause)
	}
	if !handlerCalled {
		t.Error("handler should be called when hook failure is bypassed")
	}
	if !postCalled {
		t.Error("post-process hook should be called when hook failure is bypassed")
	}
}

func TestSend_PostProcessHookErrorCallsOnError(t *testing.T) {
	hookErr := errors.New("post failed")

	var gotErr ExecutionError
	bus := NewBus(BusParams{
		Workers: 1,
		OnErr:   func(err ExecutionError) { gotErr = err },
	})
	bus.OnPostProcess(func(Event) error { return hookErr })

	err := bus.Listen(func(Event) error { return nil }, "ok")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	bus.Send(testEvent{id: "ok"})
	closeBus(bus)

	if gotErr.Root != hookErr {
		t.Errorf("expected hook error, got %v", gotErr.Root)
	}
	if gotErr.Cause != ErrorCausePostprocess {
		t.Errorf("expected postprocess cause, got %v", gotErr.Cause)
	}
}

func TestSend_UsesWorkerPool(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	done := make(chan struct{})

	bus := NewBus(BusParams{Workers: 1, QueueSize: 1})
	err := bus.Listen(func(Event) error {
		close(started)
		<-release
		close(done)
		return nil
	}, "a")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	bus.Send(testEvent{id: "a"})

	<-started
	select {
	case <-done:
		t.Fatal("handler completed before it was released")
	default:
	}

	close(release)
	closeBus(bus)
	<-done
}

func TestSend_FullQueueWithZeroTimeoutReturnsErrBusFull(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var startedOnce sync.Once

	bus := NewBus(BusParams{Workers: 1, QueueSize: 1})
	err := bus.Listen(func(Event) error {
		startedOnce.Do(func() { close(started) })
		<-release
		return nil
	}, "a")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if err := bus.Send(testEvent{id: "a"}); err != nil {
		t.Fatalf("unexpected send error: %v", err)
	}
	<-started
	if err := bus.Send(testEvent{id: "a"}); err != nil {
		t.Fatalf("unexpected send error while filling queue: %v", err)
	}
	err = bus.Send(testEvent{id: "a"})
	if !errors.Is(err, ErrBusFull) {
		t.Fatalf("expected ErrBusFull, got %v", err)
	}

	close(release)
	closeBus(bus)
}

func TestSend_FullQueueAfterTimeoutReturnsErrBusFull(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var startedOnce sync.Once

	bus := NewBus(BusParams{Workers: 1, QueueSize: 1, SendTimeout: 10 * time.Millisecond})
	err := bus.Listen(func(Event) error {
		startedOnce.Do(func() { close(started) })
		<-release
		return nil
	}, "a")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if err := bus.Send(testEvent{id: "a"}); err != nil {
		t.Fatalf("unexpected send error: %v", err)
	}
	<-started
	if err := bus.Send(testEvent{id: "a"}); err != nil {
		t.Fatalf("unexpected send error while filling queue: %v", err)
	}
	err = bus.Send(testEvent{id: "a"})
	if !errors.Is(err, ErrBusFull) {
		t.Fatalf("expected ErrBusFull, got %v", err)
	}

	close(release)
	closeBus(bus)
}

func TestSend_MultipleEvents(t *testing.T) {
	bus := NewBus(BusParams{Workers: 1, QueueSize: 4})

	calls := map[string]int{}
	err := bus.Listen(func(e Event) error {
		calls[e.Id()]++
		return nil
	}, "a", "b", "c")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if err := bus.Send(testEvent{id: "a"}); err != nil {
		t.Fatalf("unexpected send error: %v", err)
	}
	if err := bus.Send(testEvent{id: "b"}); err != nil {
		t.Fatalf("unexpected send error: %v", err)
	}
	if err := bus.Send(testEvent{id: "b"}); err != nil {
		t.Fatalf("unexpected send error: %v", err)
	}
	if err := bus.Send(testEvent{id: "c"}); err != nil {
		t.Fatalf("unexpected send error: %v", err)
	}
	closeBus(bus)

	if calls["a"] != 1 || calls["b"] != 2 || calls["c"] != 1 {
		t.Errorf("unexpected call counts: %v", calls)
	}
}
