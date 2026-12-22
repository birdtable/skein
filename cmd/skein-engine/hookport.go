package main

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/app/hookask"
	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/engine/host/hookport"
	"github.com/birdtable/skein/internal/facts/hooktoken"
	"github.com/birdtable/skein/internal/facts/unsent"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/machine"
)

// hookPort serves the http hook's port where the machine file under d names
// one, [engine] http_hook, as it says when the Engine starts, and is nil
// where it names none or can't be read: off is the default. What stops it is
// said, and the Engine goes on.
func hookPort(d paths.Dirs, say func(string, ...any)) func(context.Context, door.Decider) {
	path, err := machine.ConfigPath(d)
	if err != nil {
		return nil
	}
	c, err := machine.ReadConfig(path)
	if err != nil || c.Engine.HTTPHookPort() == 0 {
		return nil
	}
	port := c.Engine.HTTPHookPort()
	return func(ctx context.Context, decider door.Decider) {
		key, err := hooktoken.Key(d.State)
		if err != nil {
			say("the http hook is off: %v", err)
			return
		}
		l, err := hookport.Listen(ctx, port)
		if err != nil {
			say("the http hook is off: %v", err)
			return
		}
		say("the http hook is on, at %s", hookport.Addr(port))
		err = hookport.Serve(ctx, l, hookport.Config{Port: port, Key: key, Decider: decider, Runtime: hookask.Runtime, NewID: unsent.NewID,
			Budget: func(event, guard string) time.Duration {
				return time.Duration(hookask.Budget(event, guard))*time.Second - hookask.Margin
			}})
		if err != nil {
			say("the http hook's port %d stopped: %v", port, err)
		}
	}
}
