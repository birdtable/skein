// Command skein-engine starts, takes the user's one engine lock in skein's
// state folder, so a second skein-engine of the same user is refused,
// naming the process that holds it, opens the machine's database in skein's
// state folder, listens on a local socket there, answers "are you up" with
// the contract version it speaks, owns the fleets it is told to own, each
// with its database open, and lets them go, says which it owns, and stops
// cleanly on Ctrl+C or SIGTERM, the socket removed and every database
// closed. The fleets it owns are held in memory, so a new process owns none.
// Its databases are DuckDB's, so a build without cgo refuses to start. It is
// built with every other package and not released, so nothing stamps it.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	look "github.com/birdtable/go-console/ui"

	"github.com/birdtable/skein/internal/adapters/dirs"
	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/engine/host/process"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	skeinui "github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// name is the program's name, as a person types it.
const name = "skein-engine"

// busy is the code of a start refused because another skein-engine runs
// for this user: skein's busy, another run holds what this one needs.
const busy = 3

func main() {
	os.Exit(look.MainFunc(name, func(ctx context.Context, args []string) int {
		return run(ctx, args, os.Getenv, os.Stderr)
	}, look.Brand{Name: names.Tool}, look.WithSession(session()...)))
}

// session is what go-console's session needs before it runs anything:
// skein's words and its table of endings. Without them it refuses to run
// and says nothing, so the program would end 1 in silence; run says what
// it has to say itself.
func session() []look.SessionOption {
	return []look.SessionOption{
		look.WithMessages(skeinui.Words()),
		look.Endings(ending.Table(), look.EndKinds{
			Failed: ending.Failed, Usage: ending.Usage, Declined: ending.Declined,
			Busy: ending.Busy, NotReady: ending.NotReady, Refused: ending.Refused,
		}),
	}
}

// run is the program: no arguments, skein's folders read from getenv, and
// what it says written to errw. It answers until ctx ends, and its code is
// 0 after a clean stop, 1 when it could not start, 2 for an argument and 3
// when another skein-engine runs for this user.
func run(ctx context.Context, args []string, getenv func(string) string, errw io.Writer) int {
	say := func(format string, a ...any) {
		_, _ = fmt.Fprintf(errw, name+": "+format+"\n", a...) //nolint:errcheck // the program's one place to say it; a write there that fails has no one left to tell
	}
	if len(args) > 0 {
		say("takes no arguments, and was given %q", args)
		return 2
	}
	d, err := dirs.ReadHere(getenv)
	if err != nil {
		say("could not read skein's folders: %v", err)
		return 1
	}
	c := process.Config{
		Lock:      filepath.Join(d.State, process.LockName),
		Folder:    door.Dir(d.State),
		Listening: func(addr string) { say("listening at %s", addr) },
		Databases: databases{dirs: d},
	}
	switch err := process.Run(ctx, c); {
	case errors.Is(err, process.ErrRunning):
		say("%v", err)
		return busy
	case err != nil:
		say("%v", err)
		return 1
	}
	say("stopped")
	return 0
}
