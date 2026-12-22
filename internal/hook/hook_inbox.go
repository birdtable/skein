package hook

import (
	"io"

	"github.com/birdtable/skein/internal/app/hooks"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Inbox is app/hooks's watcher of skein's notes to an agent.
type Inbox = hooks.Inbox

// fileChanged wakes the session through hooks.Wake when one of the
// watchers' files changes, however the runtime spells that file (sameFile),
// and records the change and whether it woke.
func fileChanged(in spec.Event, d Deps) int {
	ours := false
	for _, w := range d.Watchers {
		if path, err := w.Path(d.Env.Project, d.Env.Agent); err == nil && sameFile(path, in.File) {
			ours = true
		}
	}
	code := 0
	if ours {
		code = wakeWatchers(in, d)
	}
	d.record(in, spec.SpoolNative, map[string]any{"file": in.File, "woke": code == hooks.WakeExit})
	return code
}

// wakeWatchers writes hooks.Wake's wake to stderr and acks what it read only
// once the write went through: 2 when a watcher said something, else
// 0. It runs for a watched file's change, at the wait at a stop, and once at
// the bind, for what was held while the session started and so changed no
// file it watched.
func wakeWatchers(in spec.Event, d Deps) int {
	w := hooks.Wake(d.Env, in, d.Watchers)
	if w.Reply.Exit == 0 {
		return 0
	}
	if _, err := io.WriteString(d.Err, w.Reply.Wake); err == nil {
		w.Ack(d.Env)
	}
	return w.Reply.Exit
}
