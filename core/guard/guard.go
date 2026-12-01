// Package guard keeps a panic in one goroutine from ending the whole app.
//
// Go ends the program when any goroutine panics, so a bug met by one
// session (a parser, a server's odd answer, a plugin's reply) would close
// every terminal. Long-lived goroutines defer Recover: the panic and its
// stack are logged, the goroutine ends, and its own cleanup (deferred
// before Recover runs first) closes what it owned.
package guard

import (
	"log"
	"runtime/debug"
	"sync/atomic"
)

var panics atomic.Int64

// Recover, deferred at the top of a goroutine, stops a panic there. name
// says which goroutine it was in the log; onPanic (optional) runs after
// the log, for example to report the session as failed.
func Recover(name string, onPanic ...func(any)) {
	r := recover()
	if r == nil {
		return
	}
	panics.Add(1)
	log.Printf("panic in %s (recovered): %v\n%s", name, r, debug.Stack())
	for _, f := range onPanic {
		f(r)
	}
}

// Go runs fn in a new goroutine that recovers from a panic.
func Go(name string, fn func()) {
	go func() {
		defer Recover(name)
		fn()
	}()
}

// Panics counts the panics recovered since the app started (diagnostics).
func Panics() int64 { return panics.Load() }
