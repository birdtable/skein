// Command skein-engine starts, opens the machine's database in skein's
// state folder, listens on a local socket in skein's sockets folder (the
// run folder, else this account's temp folder for skein), answers "are you up" with
// the contract version it speaks, owns the fleets it is told to own, each
// with its database open, and lets them go, says which it owns, and stops
// cleanly on Ctrl+C or SIGTERM, the socket removed and every database
// closed. The fleets it owns are held in memory, so a new process owns none.
// Its databases are DuckDB's, so a build without cgo refuses to start. It is
// built with every other package and not released, so nothing stamps it.
package main

import (
	"context"
	"fmt"
	"io"
	"os"

	look "github.com/birdtable/go-console/ui"

	"github.com/birdtable/skein/internal/adapters/dirs"
	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/engine/host/process"
	"github.com/birdtable/skein/internal/kernel/names"
)

// name is the program's name, as a person types it.
const name = "skein-engine"

func main() {
	os.Exit(look.MainFunc(name, func(ctx context.Context, args []string) int {
		return run(ctx, args, os.Getenv, os.Stderr)
	}, look.Brand{Name: names.Tool}))
}

// run is the program: no arguments, skein's folders read from getenv, and
// what it says written to errw. It answers until ctx ends, and its code is
// 0 after a clean stop, 1 when it could not start and 2 for an argument.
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
	sockets, err := dirs.Sockets(d)
	if err != nil {
		say("could not make the folder skein's sockets go in: %v", err)
		return 1
	}
	c := process.Config{
		Folder:    door.Dir(sockets),
		Listening: func(addr string) { say("listening at %s", addr) },
		Databases: databases{dirs: d},
	}
	if err := process.Run(ctx, c); err != nil {
		say("%v", err)
		return 1
	}
	say("stopped")
	return 0
}
