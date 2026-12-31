// Command skein-database holds skein's databases: one runs per user on a
// machine, by its lock in skein's state folder, and a second is refused with
// the process that holds it. It listens on a local socket in skein's sockets
// folder and writes that socket's path to the state folder's database/socket,
// where every client reads it (internal/adapters/databaseclient). A person's
// command or the Engine starts it, never an agent's command. It ends five
// minutes after its last connection closed, and on Ctrl+C or SIGTERM: it
// stops listening, closes every database and lets the lock go last. A
// database that does not open is named with its reason, and the others are
// served. It reads no roster and no machine file: each database's share of
// the machine and how much of its log it keeps are its flags. Its databases
// are DuckDB's, so a build without cgo opens none.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	look "github.com/birdtable/go-console/ui"
	goproc "github.com/birdtable/go-proc/proc"
	goversion "github.com/birdtable/go-run/version"

	"github.com/birdtable/skein/internal/adapters/daylog"
	"github.com/birdtable/skein/internal/adapters/dirs"
	osmachine "github.com/birdtable/skein/internal/adapters/machine"
	"github.com/birdtable/skein/internal/adapters/proc"
	appengine "github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/database/process"
	"github.com/birdtable/skein/internal/database/upkeep"
	dredact "github.com/birdtable/skein/internal/domain/redact"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/facts/unsent"
	"github.com/birdtable/skein/internal/kernel/buildname"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	kredact "github.com/birdtable/skein/internal/kernel/redact"
	"github.com/birdtable/skein/internal/kernel/spec"
	skeinui "github.com/birdtable/skein/internal/surfaces/cli/ui"
)

const name = spec.DatabaseProgram

// version and commit are the build's stamp, set with -ldflags -X main.version
// and main.commit; empty in a build that stamps neither.
var (
	version = ""
	commit  = "" //nolint:gochecknoglobals // set by the linker, beside version
)

func versionLine(stamped, commit string) string {
	r := goversion.Read()
	return name + " " + buildname.From(buildname.Recorded{Version: r.Version, Commit: r.Commit, Modified: r.Modified}, stamped, commit).String()
}

func main() {
	goproc.NarrowUmask() // first: its starter's umask may be 0002
	os.Exit(look.MainFunc(name, func(ctx context.Context, args []string) int {
		if len(args) == 1 && args[0] == "--version" {
			_, _ = fmt.Fprintln(os.Stdout, versionLine(version, commit)) //nolint:errcheck // a closed stdout has no one left to tell
			return 0
		}
		o, err := optionsOf(args)
		stop := dayLog(os.Getenv, o.logKeep)
		defer stop()
		if err != nil {
			_, _ = fmt.Fprintf(os.Stderr, "%s: %v\n", name, err)
			return ending.Code(ending.Usage)
		}
		return run(ctx, o, os.Getenv, os.Stderr, nil) // the day log's, where it took the streams
	}, look.Brand{Name: names.Tool}, look.WithSession(session()...)))
}

// session is what go-console's session needs before it runs anything, as
// skein-engine's.
func session() []look.SessionOption {
	return []look.SessionOption{
		look.WithMessages(skeinui.Words()),
		look.Endings(ending.Table(), look.EndKinds{
			Failed: ending.Failed, Usage: ending.Usage, Declined: ending.Declined,
			Busy: ending.Busy, NotReady: ending.NotReady, Refused: ending.Refused,
		}),
	}
}

// options are what whoever starts it hands over. A share's 0 is not set: the
// default, whose memory grows with the database's file.
type options struct {
	fleet, machine spec.DatabaseShare
	logKeep        int
}

func optionsOf(args []string) (options, error) {
	o := options{logKeep: daylog.Kept}
	f := flag.NewFlagSet(name, flag.ContinueOnError)
	f.SetOutput(io.Discard) // its error is said by main, once
	f.IntVar(&o.fleet.Threads, "fleet-threads", 0, "threads a fleet's database runs on")
	f.Int64Var(&o.fleet.Memory, "fleet-memory", 0, "a fleet's database's memory limit, in bytes")
	f.IntVar(&o.machine.Threads, "machine-threads", 0, "threads the machine's database runs on")
	f.Int64Var(&o.machine.Memory, "machine-memory", 0, "the machine's database's memory limit, in bytes")
	f.IntVar(&o.logKeep, "log-keep", o.logKeep, "days of its log it keeps")
	if err := f.Parse(args); err != nil {
		return o, err
	}
	if f.NArg() > 0 {
		return o, fmt.Errorf("takes flags alone, and was given %q", f.Args())
	}
	if o.fleet.Threads < 0 || o.fleet.Memory < 0 || o.machine.Threads < 0 || o.machine.Memory < 0 || o.logKeep < 1 {
		return options{logKeep: daylog.Kept}, errors.New("a flag's number is below what it may be")
	}
	return o, nil
}

// shareOf is asked for a database whose file is size bytes, unset where asked
// says nothing.
func shareOf(asked, unset spec.DatabaseShare, size int64) spec.DatabaseShare {
	out := unset.Fit(size)
	if asked.Threads > 0 {
		out.Threads = asked.Threads
	}
	if asked.Memory > 0 {
		out.Memory = asked.Memory
	}
	return out
}

// dayLog sends its streams to its day log, keep files kept, until the func
// it returns runs, where its starter set spec.DatabaseDayLogEnv.
func dayLog(getenv func(string) string, keep int) func() {
	if getenv(spec.DatabaseDayLogEnv) == "" {
		return func() {}
	}
	d, err := dirs.ReadHere(getenv)
	if err != nil || d.State == "" {
		return func() {} // run says why
	}
	return daylog.StreamsKeeping(filepath.Join(d.State, names.Engine, spec.DatabaseLogFile), keep)
}

// run is the program: skein's folders read from getenv, and what it says
// written to errw. Its code is 0 after a clean stop, 1 when it failed and 3
// when another runs for this user. step, where not nil, is told each step of
// the start.
func run(ctx context.Context, o options, getenv func(string) string, errw io.Writer, step func(string)) int {
	say := func(format string, a ...any) {
		_, _ = fmt.Fprintf(errw, name+": "+format+"\n", a...) //nolint:errcheck // the program's one place to say it
	}
	rules, err := dredact.New()
	if err != nil {
		say("could not build the secrets' shapes: %v", err)
		return ending.Code(ending.Failed)
	}
	kredact.Use(rules)
	d, err := dirs.ReadHere(getenv)
	if err != nil {
		say("could not read skein's folders: %v", err)
		return ending.Code(ending.Failed)
	}
	sockets, err := dirs.Sockets(d)
	if err != nil {
		say("could not make the folder skein's sockets go in: %v", err)
		return ending.Code(ending.Failed)
	}
	machine := event.LocalMachine()
	all := databases{dirs: d, options: o, say: say}
	keeper := &upkeep.Keeper{Disk: all.disk(machine), Host: machine, By: spec.DatabaseProgram, Say: say, Rule: upkeep.RuleIn, Schedule: upkeep.ScheduleIn,
		Compact: upkeep.CompactRuleOn(func() spec.DiskReading { return osmachine.Disk(d.State) })}
	self, err := os.Executable()
	if err != nil {
		say("where this program is can't be read, so nothing may write: %v", err)
	}
	err = process.Run(ctx, process.Config{
		State: d.State, Sockets: sockets, Start: ownStart(say), Build: versionLine(version, commit), Program: self,
		Databases:  all,
		Machine:    machine,
		Upkeep:     keeper.Order,
		Keep:       keeper.Keep,
		Footprints: keeper.Footprints,
		Installed:  installedEngine(self),
		Say:        say,
		Waiting: func() (int, error) {
			n, _, err := unsent.Waiting(d.State)
			return n, err
		},
		Step: func(s string) {
			say("%s", s)
			if step != nil {
				step(s)
			}
		},
	})
	switch {
	case errors.Is(err, process.ErrRunning):
		say("%v", err)
		return ending.Code(ending.Busy)
	case err != nil:
		say("%v", err)
		return ending.Code(ending.Failed)
	}
	say("stopped")
	return 0
}

// installedEngine says whether a process runs the skein-engine beside self,
// this program, where a release puts both.
func installedEngine(self string) func(context.Context, int) (bool, error) {
	return func(ctx context.Context, pid int) (bool, error) {
		if self == "" {
			return false, errors.New("where skein-database is can't be read")
		}
		engines, err := proc.Args(ctx, spec.EngineProgram)
		if err != nil {
			return false, err
		}
		for _, e := range engines {
			if e.PID == pid {
				return samePath(e.Argv[0], appengine.Beside(self)), nil
			}
		}
		return false, nil
	}
}

// samePath is whether the two name one file, their links followed.
func samePath(a, b string) bool {
	x, err := os.Stat(a)
	if err != nil {
		return false
	}
	y, err := os.Stat(b)
	return err == nil && os.SameFile(x, y)
}

// ownStart is when this process started, as its lock's note says it, by which
// another tells it from a later process with its pid. "" where it can't be
// read: this one is then never ended for hanging.
func ownStart(say func(string, ...any)) string {
	born, err := goproc.StartOf(os.Getpid())
	if err != nil {
		say("when this process started can't be read, so none can end it if it hangs: %v", err)
		return ""
	}
	return proc.FormatStart(born)
}

// databases opens them on disk.
type databases struct {
	dirs    paths.Dirs
	options options
	say     func(format string, a ...any)
}
