package cmd

// hook, what a runtime runs for each event: internal/hook
// does the work. A hook that only records exits 0 whatever went wrong;
// a closed guard denies what it could not read, and a wake exits 2.

import (
	"io"
	"time"

	"github.com/birdtable/skein/internal/hook"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// hookIn and briefOut are the payload and stdout, variables so the tests
// can hand them in.
var (
	hookIn   io.Reader
	briefOut io.Writer
	hookErr  io.Writer
	hookNow  = time.Now
)

// Hook handles one event of one runtime; guard is the closed guard a
// PreToolUse entry names, "" for the recording entry.
func Hook(release, runtime, event, guard string) int {
	if Root() {
		return hookAsRoot(guard)
	}
	// the run's folders, read once here; unread, every store refuses by name
	// and the hook fails as it says (R9)
	dirs, _ := FoldersOrUnread()
	d := hook.Machine(dirs).Told(spec.Wired.Runtime(runtime).StandDown)
	d.Now, d.Sends, d.Release = hookNow, engineKept(dirs.State), release
	if hookIn != nil {
		d.In = hookIn
	}
	if briefOut != nil {
		d.Out = briefOut
	}
	if hookErr != nil {
		d.Err = hookErr
	}
	return hook.Run(runtime, event, guard, d)
}
