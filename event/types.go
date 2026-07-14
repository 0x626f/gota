// Package event provides primitives for event-driven programming: a type-safe
// Bus that dispatches events to registered handlers through a worker pool, and
// a generic Stream that broadcasts values from a single source channel to
// multiple concurrent listeners.
package event

// ID is the unique identifier for an event type.
type ID = string

// Event represents a dispatchable message with a type identifier and payload.
type Event interface {
	// Id returns the event's type identifier, used to route it to the correct handler.
	Id() ID
	// Payload returns the event payload.
	Payload() any
}

// Handler is a function that processes an event.
// It returns an error if processing fails.
type Handler func(Event) error

// Hook is a function called before or after an event handler.
// It returns an error if hook processing fails.
type Hook func(Event) error

// ErrorHandler is a function called when an error occurs during event routing
// or handler execution.
type ErrorHandler func(ExecutionError)
