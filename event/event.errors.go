package event

import "errors"

// ErrBusClosed is returned when routing is attempted after a Bus is closed.
var ErrBusClosed = errors.New("event bus is closed")

// ErrBusFull is returned when an event cannot be queued before SendTimeout.
var ErrBusFull = errors.New("event bus queue is full")

// ErrorCause identifies which execution stage produced an error.
type ErrorCause string

const (
	ErrorCausePreprocess     ErrorCause = "preprocess"
	ErrorCausePostprocess    ErrorCause = "postprocess"
	ErrorCauseHandler        ErrorCause = "handler"
	ErrorCauseMissingHandler ErrorCause = "missing_handler"
)

// ExecutionError describes an error produced while executing an event.
type ExecutionError struct {
	Root  error
	Cause ErrorCause
	Event Event
}

func (err ExecutionError) Error() string {
	if err.Root == nil {
		return string(err.Cause)
	}
	return err.Root.Error()
}

func (err ExecutionError) Unwrap() error {
	return err.Root
}
