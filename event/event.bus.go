package event

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/0x626f/gota/workers"
)

// Bus dispatches events to registered handlers by event ID through a worker pool.
type Bus struct {
	params          *BusParams
	cancel          context.CancelFunc
	routes          map[string]Handler
	onError         ErrorHandler
	preProcessHook  Hook
	postProcessHook Hook
	workerPool      *workers.Pool[Event]
	executionSync   sync.RWMutex
	routingSync     sync.RWMutex
	closeOnce       sync.Once
}

// BusParams configures a Bus.
type BusParams struct {
	// Context is used as the parent for bus calls and worker lifetime. If nil,
	// context.Background() is used. NewBus stores a cancellable child context
	// here, and Close cancels it.
	Context context.Context
	// Workers is the number of worker goroutines used to handle events.
	// Non-positive values use workers.DefaultPoolSize().
	Workers int
	// QueueSize is the event queue capacity. Non-positive values default to the
	// resolved worker count.
	QueueSize int
	// SendTimeout is how long Send waits for queue capacity. Zero means Send
	// returns immediately with ErrBusFull when the queue is full.
	SendTimeout time.Duration
	// OnErr is called whenever a handler returns an error or no handler is
	// registered for a dispatched event. Maybe nil.
	OnErr ErrorHandler
	// BypassHookFailure keeps event processing running after a hook returns an
	// error. Hook errors are still reported through OnErr when configured.
	BypassHookFailure bool
}

// NewBus creates a new Bus. An optional BusParams may be provided to configure
// worker pool size, queue size, and error handling; zero values are used otherwise.
func NewBus(params ...BusParams) *Bus {
	var p BusParams
	if len(params) > 0 {
		p = params[0]
	}
	parent := p.Context
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	p.Context = ctx

	bus := &Bus{
		cancel:  cancel,
		params:  &p,
		routes:  make(map[string]Handler),
		onError: p.OnErr,
	}

	bus.workerPool = workers.NewPool[Event](parent, workers.PoolParams[Event]{
		Callback:  bus.handle,
		Workers:   p.Workers,
		QueueSize: p.QueueSize,
	})
	bus.workerPool.Run()

	return bus
}

// Listen registers handler for events with the given ids.
func (bus *Bus) Listen(handler Handler, ids ...ID) error {
	if len(ids) == 0 {
		return errors.New("no events specified for handler")
	}
	if bus.params.Context.Err() != nil {
		return ErrBusClosed
	}

	counts := make(map[ID]int, len(ids))
	for _, id := range ids {
		counts[id]++
	}

	duplicates := make([]ID, 0)
	seenDuplicate := make(map[string]struct{})
	bus.executionSync.Lock()
	defer bus.executionSync.Unlock()
	if bus.params.Context.Err() != nil {
		return ErrBusClosed
	}
	for _, id := range ids {
		if _, ok := seenDuplicate[id]; ok {
			continue
		}
		_, registered := bus.routes[id]
		if counts[id] > 1 || registered {
			duplicates = append(duplicates, id)
			seenDuplicate[id] = struct{}{}
			continue
		}
		bus.routes[id] = handler
	}

	if len(duplicates) > 0 {
		return fmt.Errorf("events [%s] have been registered several times", strings.Join(duplicates, ", "))
	}

	return nil
}

// OnPreProcess registers a hook called before event handlers.
func (bus *Bus) OnPreProcess(hook Hook) *Bus {
	bus.executionSync.Lock()
	defer bus.executionSync.Unlock()
	bus.preProcessHook = hook
	return bus
}

// OnPostProcess registers a hook called after event handlers.
func (bus *Bus) OnPostProcess(hook Hook) *Bus {
	bus.executionSync.Lock()
	defer bus.executionSync.Unlock()
	bus.postProcessHook = hook
	return bus
}

// Send dispatches an event to its registered handler. If no handler is registered
// and an ErrorHandler was configured, it is called with a "no handler registered"
// error. Events are queued and handled by the bus worker pool.
func (bus *Bus) Send(event Event) error {
	if bus.params.Context.Err() != nil {
		return ErrBusClosed
	}
	bus.routingSync.RLock()
	defer bus.routingSync.RUnlock()
	if bus.params.Context.Err() != nil {
		return ErrBusClosed
	}

	if bus.params.SendTimeout <= 0 {
		select {
		case bus.workerPool.Queue() <- event:
			return nil
		case <-bus.params.Context.Done():
			return ErrBusClosed
		default:
			return ErrBusFull
		}
	}

	timer := time.NewTimer(bus.params.SendTimeout)
	defer timer.Stop()

	select {
	case bus.workerPool.Queue() <- event:
		return nil
	case <-bus.params.Context.Done():
		return ErrBusClosed
	case <-timer.C:
		return ErrBusFull
	}
}

// Close closes the event queue, waits for queued events to be processed, and
// cancels the bus context.
func (bus *Bus) Close() {
	bus.closeOnce.Do(func() {
		bus.cancel()
		bus.routingSync.Lock()
		bus.workerPool.Close()
		bus.routingSync.Unlock()
		bus.workerPool.Wait()
	})
}

// Wait blocks until all worker goroutines exit.
func (bus *Bus) Wait() {
	bus.workerPool.Wait()
}

func (bus *Bus) handle(event Event) error {
	bus.executionSync.RLock()
	handler, ok := bus.routes[event.Id()]
	bus.executionSync.RUnlock()
	if !ok {
		bus.reportError(event, ErrorCauseMissingHandler, errors.New("no handler registered"))
		return nil
	}

	bus.call(event, handler)
	return nil
}

func (bus *Bus) call(event Event, handler Handler) {
	bus.executionSync.RLock()
	preProcessHook := bus.preProcessHook
	postProcessHook := bus.postProcessHook
	bus.executionSync.RUnlock()

	if !bus.runHook(event, preProcessHook, ErrorCausePreprocess) {
		return
	}

	bus.runHandler(event, handler)

	bus.runHook(event, postProcessHook, ErrorCausePostprocess)
}

func (bus *Bus) runHandler(event Event, handler Handler) {
	defer func() {
		if recovered := recover(); recovered != nil {
			bus.reportError(event, ErrorCauseHandler, panicError(recovered))
		}
	}()

	if err := handler(event); err != nil {
		bus.reportError(event, ErrorCauseHandler, err)
	}
}

func (bus *Bus) runHook(event Event, hook Hook, cause ErrorCause) (continueExecution bool) {
	if hook == nil {
		return true
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			bus.reportError(event, cause, panicError(recovered))
			continueExecution = bus.params.BypassHookFailure
		}
	}()

	err := hook(event)
	if err == nil {
		return true
	}

	bus.reportError(event, cause, err)
	return bus.params.BypassHookFailure
}

func (bus *Bus) reportError(event Event, cause ErrorCause, root error) {
	bus.executionSync.RLock()
	onError := bus.onError
	bus.executionSync.RUnlock()
	if onError == nil {
		return
	}

	defer func() {
		_ = recover()
	}()
	onError(ExecutionError{
		Root:  root,
		Cause: cause,
		Event: event,
	})
}

func panicError(recovered any) error {
	if err, ok := recovered.(error); ok {
		return err
	}
	return fmt.Errorf("panic: %v", recovered)
}
