// Package safe keeps a mistake in the handling of one device from stopping the whole server. Whatever works on bytes from outside in
// a goroutine of its own defers one of these functions.
package safe

import (
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync/atomic"
)

var count atomic.Int64

// Count is the number of failures since the start.
func Count() int64 { return count.Load() }

func report(x any, what string, args []any) {
	count.Add(1)
	slog.Error("unexpected failure", append([]any{"in", what, "panic", fmt.Sprint(x), "stack", string(debug.Stack())}, args...)...)
}

// Catch writes the failure to the log and lets the function return.
func Catch(what string, args ...any) {
	if x := recover(); x != nil {
		report(x, what, args)
	}
}

// Failure is the error that the caller of a failed function gets. The same input would fail again.
type Failure struct{ X any }

func (f Failure) Error() string { return fmt.Sprintf("internal error: %v", f.X) }

// Error does the same as Catch and gives the caller an error.
func Error(err *error, what string, args ...any) {
	if x := recover(); x != nil {
		report(x, what, args)
		*err = Failure{x}
	}
}
