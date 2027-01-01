package main

import (
	"context"
	"net"
	"time"

	"github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/app/hookask"
	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/engine/host/hookport"
	"github.com/birdtable/skein/internal/facts/hooktoken"
	"github.com/birdtable/skein/internal/facts/unsent"
	"github.com/birdtable/skein/internal/hook"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// hookPort serves the http hook's port where the machine file under d names
// one, [engine] http_hook, as it says when the Engine starts, and serves
// nothing where it names none or can't be read: off is the default. The port
// it serves is recorded while it does, for a start to read, and a record an
// Engine that was killed left is dropped first. What stops it is said, and
// the Engine goes on.
func hookPort(d paths.Dirs, say func(string, ...any), listen func(context.Context, int) (net.Listener, error)) func(context.Context) func(context.Context, door.Decider) {
	return func(opened context.Context) func(context.Context, door.Decider) {
		off := func(context.Context, door.Decider) {}
		record := func(port int) {
			if err := hooktoken.Serving(d.State, port); err != nil {
				say("%v", err)
			}
		}
		record(0)
		port := httpHookPort(d)
		if port == 0 {
			return off
		}
		key, err := hooktoken.Key(d.State)
		if err != nil {
			say("the http hook is off: %v", err)
			return off
		}
		l, err := listen(opened, port)
		if err != nil {
			say("the http hook is off: %v", err)
			return off
		}
		abandon := context.AfterFunc(opened, func() { _ = l.Close() }) //nolint:errcheck // never served: nothing waits on it
		return func(ctx context.Context, decider door.Decider) {
			abandon() // Serve closes it from here
			record(port)
			defer record(0)
			say("the http hook is on, at %s", hookport.Addr(port))
			err := hookport.Serve(ctx, l, hookport.Config{Port: port, Key: key, Decider: decider, Runtime: hookask.Runtime, Event: hook.EvPreToolUse, NewID: unsent.NewID, Encode: claude.Encode, Plain: hookask.Default().Plain,
				Budget: func(event, guard string) time.Duration {
					return time.Duration(hookask.Budget(event, guard))*time.Second - hookask.Margin
				}})
			if err != nil {
				say("the http hook's port %d stopped: %v", port, err)
			}
		}
	}
}

// httpHookPort is [engine] http_hook as the machine file under d says it, 0
// where it names no port or can't be read.
func httpHookPort(d paths.Dirs) int {
	path, err := d.MachineFile()
	if err != nil {
		return 0
	}
	c, err := rostertree.ReadMachine(path)
	if err != nil {
		return 0
	}
	return c.Engine.HTTPHookPort()
}
