package safego

import (
	"fmt"
	"log/slog"
	"runtime/debug"
)

// Recover catches a panic when called directly via defer, logs the panic with
// component metadata and stack trace, and invokes onPanic if non-nil.
func Recover(name string, onPanic func(r any, stack []byte)) {
	if r := recover(); r != nil {
		stack := debug.Stack()
		slog.Error("panic recovered",
			slog.String("component", name),
			slog.Any("panic", r),
			slog.String("stack", string(stack)),
		)
		if onPanic != nil {
			onPanic(r, stack)
		}
	}
}

// Go launches fn in a new goroutine guarded by Recover.
func Go(name string, fn func()) {
	go func() {
		defer Recover(name, nil)
		fn()
	}()
}

// RunErr executes fn synchronously. If fn panics, Recover logs it and RunErr
// returns an error describing the panic.
func RunErr(name string, fn func() error) (err error) {
	defer Recover(name, func(r any, _ []byte) {
		err = fmt.Errorf("panic in %s: %v", name, r)
	})
	return fn()
}
