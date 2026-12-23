package runcost

import (
	"fmt"
	"io"
	"os"
	"sync/atomic"
	"time"
)

// TraceEnv is the switch that has a command say where its time went: with it
// set to 1, each external read and each Engine ask prints one line on stderr,
// "trace <what> <elapsed>", when it ends. Off, nothing prints.
const TraceEnv = "SKEIN_STATUS_TRACE"

// debug is --debug, the same switch for one run.
var debug atomic.Bool //nolint:gochecknoglobals // one run's, set once as the root reads its line

// Debug turns the trace on for this run, or leaves it to TraceEnv.
func Debug(on bool) { debug.Store(on) }

// Trace starts the clock on one read, what its line names, and returns the
// call that ends it: `defer runcost.Trace("git status")()`. Off, it reads
// no clock and the call it returns does nothing.
func Trace(what string) func() {
	return TraceTo(debug.Load() || os.Getenv(TraceEnv) == "1", os.Stderr, what) //nolint:forbidigo // a switch for a person's own diagnosis, read where it is used and never a setting, written beside the stream it is for
}

// TraceTo is Trace with its switch and its writer handed in.
func TraceTo(on bool, w io.Writer, what string) func() {
	if !on {
		return func() {}
	}
	began := time.Now()
	return func() {
		if _, err := fmt.Fprintf(w, "trace %s %s\n", what, time.Since(began).Round(time.Millisecond)); err != nil {
			return // a trace that cannot be written is left unsaid
		}
	}
}
