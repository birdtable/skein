// Command skein-engine starts, takes the user's one engine lock in skein's
// state folder, so a second skein-engine of the same user is refused,
// naming the process that holds it, has skein-database run, which alone opens
// the databases' files, listens on a local socket in skein's sockets folder (the
// run folder, else its own temp folder for skein), writes the socket's path
// to the state folder's engine/socket, where every client reads it, answers
// "are you up" with
// the contract version it speaks, owns the fleets it is told to own, each
// with a loop inside this process, and lets them go, says
// which it owns, and stops cleanly on Ctrl+C or SIGTERM, every loop
// ended, the socket removed and every write confirmed or counted. The fleets it owns
// are kept in the machine's database, so a new process owns them again. A
// hook puts its events to it, all but those only the hook's own process
// answers, and it answers them for a fleet that has a database or is
// set up on this machine, owned or not, a guard's recorded as a decision. When its own program or the skein beside it is
// replaced, as an upgrade does, it ends so, not 0, and its login unit starts
// the new one. skein-database, which it starts where none answers and again
// where one ended, is the program beside it. `skein-engine --version` says its build:
// the version and commit a build stamps (task candidate stamps both), else
// what Go recorded of the module.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	look "github.com/birdtable/go-console/ui"
	goproc "github.com/birdtable/go-proc/proc"
	goversion "github.com/birdtable/go-run/version"

	"github.com/birdtable/skein/cmd/internal/wire"
	"github.com/birdtable/skein/internal/adapters/dirs"
	"github.com/birdtable/skein/internal/adapters/engineclient"
	osmachine "github.com/birdtable/skein/internal/adapters/machine"
	"github.com/birdtable/skein/internal/adapters/probe"
	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/app/nowline"
	"github.com/birdtable/skein/internal/app/prune"
	dredact "github.com/birdtable/skein/internal/domain/redact"
	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/engine/host/hookport"
	"github.com/birdtable/skein/internal/engine/host/process"
	"github.com/birdtable/skein/internal/engine/host/worker"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/facts/selfprofile"
	"github.com/birdtable/skein/internal/facts/unsent"
	"github.com/birdtable/skein/internal/kernel/buildname"
	"github.com/birdtable/skein/internal/kernel/commitstream"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/kernel/names"
	kredact "github.com/birdtable/skein/internal/kernel/redact"
	skeinui "github.com/birdtable/skein/internal/surfaces/cli/ui"

	"github.com/birdtable/skein/internal/facts/registry"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// name is the program's name, as a person types it.
const name = spec.EngineProgram

// busy is the code of a start refused because another skein-engine runs
// for this user: skein's busy, another run holds what this one needs.
const busy = 3

// idleClose is how long a fleet's database goes unused, no hook, command or
// worker round asking for it, before the Engine closes it to give its memory
// back; the fleet's next call opens it again.
const idleClose = 10 * time.Minute

// replaced is the code of an engine that ended because its program, or the
// skein its workers run, was replaced: not 0, since its login unit starts
// it again only after a failure, and not 1, since nothing failed.
func replaced() int { return ending.Code(ending.NotReady) }

// version and commit are the build's stamp, set with -ldflags -X main.version
// and main.commit; empty in a build that stamps neither.
var (
	version = ""
	commit  = "" //nolint:gochecknoglobals // set by the linker, beside version
)

// versionLine is what --version says: the program and its build, the stamp
// first, else what Go recorded of the module.
func versionLine(stamped, commit string) string {
	return name + " " + build(stamped, commit)
}

// build is this build's name, as each program of one release says it.
func build(stamped, commit string) string {
	r := goversion.Read()
	return buildname.From(buildname.Recorded{Version: r.Version, Commit: r.Commit, Modified: r.Modified}, stamped, commit).String()
}

func main() {
	goproc.NarrowUmask() // first: a service manager may start the Engine under a umask of 0002
	engineclient.NameSelf(name)
	os.Exit(look.MainFunc(name, func(ctx context.Context, args []string) int {
		if len(args) == 1 && args[0] == "--version" {
			_, _ = fmt.Fprintln(os.Stdout, versionLine(version, commit)) //nolint:errcheck // a closed stdout has no one left to tell
			return 0
		}
		stop := sync.OnceFunc(dayLog(os.Getenv))
		defer stop()
		flushLog = stop
		return runOn(ctx, args, os.Getenv, os.Stderr, skeinsLoop, throughDatabase) // the day log's, where it took the streams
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

// held are the Engine's databases as its process takes them. end is called
// once the process has let them go, and asked is what was asked so far of a
// fleet's and the machine's, nil where nobody counts it.
type held struct {
	databases process.Databases
	upkeep    process.Upkeep
	moves     func(ctx context.Context, projects func() []string, do func(spec.Moved)) error
	end       func()
	asked     func(fleet string) map[string]int64
}

// throughDatabase are the databases under d through the skein-database beside
// exe, this program.
func throughDatabase(ctx context.Context, d paths.Dirs, exe string, say func(string, ...any)) held {
	c, end := newClients(ctx, d, say, startsDatabase(d, exe, say))
	return held{databases: c, upkeep: clientUpkeep{c}, moves: c.reads.EachMove, end: end, asked: c.asks.of}
}

// runOn is the program over the databases on makes: no arguments, skein's
// folders read from getenv, and what it says written to errw, each fleet's
// loop the one loops makes of the wiring it is given. It answers until ctx ends, or until its
// program is replaced, and its code is 0 after a clean stop, 1 when it
// could not start, 2 for an argument, 3 when another skein-engine runs for
// this user and 4 when its program or the skein beside it was replaced.
func runOn(ctx context.Context, args []string, getenv func(string) string, errw io.Writer, loops func(loopsWiring) fleetLoop, on func(ctx context.Context, d paths.Dirs, exe string, say func(string, ...any)) held) int {
	say := func(format string, a ...any) {
		_, _ = fmt.Fprintf(errw, name+": "+format+"\n", a...) //nolint:errcheck // the program's one place to say it; a write there that fails has no one left to tell
	}
	if len(args) > 0 {
		say("takes no arguments but --version, and was given %q", args)
		return 2
	}
	rules, err := dredact.New()
	if err != nil {
		say("could not build the secrets' shapes: %v", err)
		return 1
	}
	// Every line the Engine seals takes out the shapes skein's own commands
	// take out: go-run's, the kernel's and domain/redact's More.
	kredact.Use(rules)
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
	exe, err := os.Executable()
	if err != nil {
		say("could not find its own program, beside which skein is: %v", err)
		return 1
	}
	skein := beside(exe)
	ctx, end := context.WithCancelCause(ctx)
	defer end(nil)
	var runs []osmachine.Started
	for _, p := range []string{exe, skein} {
		if r, err := osmachine.Running(p); err == nil { // one not there, as skein after go install of the engine alone, is not watched
			runs = append(runs, r)
		}
	}
	go whenReplaced(ctx, watching(ctx, say, "an upgrade is noticed"), runs, end)
	go selfprofile.Serve(ctx, d.State, selfprofile.Every, folderMoves(ctx), say)
	machine := event.LocalMachine()
	rows, own := &ownRows{}, withoutUnit(os.Environ())
	useInbox(rows, d.State, machine)
	wireHolds(rows, d.State)
	wireSeams(rows, d.State, say)
	logs, rounds := &loopLogs{state: d.State, errw: errw}, &loopRounds{}
	defer func() { _ = logs.close() }() //nolint:errcheck // each line was written as it was said
	made := loops(loopsWiring{commands: wire.Commands, getenv: getenv, skein: skein, state: d.State, machine: machine, rows: rows, logs: logs, rounds: rounds, say: say})
	work := looped(bounded(d, workers(d, own, say), say), made, rounds)
	work.Grace = loop.PlantedLimit(getenv(loop.PlantedFaultEnv), work.Grace) // a test's planted hang names its own
	ctx = environ.With(ctx, "", own)                                         // the Engine's own work; a fleet's loop has its fleet's over it
	if err := unwired(d.State); err != nil {
		say("does not start: %v", err)
		return 1
	}
	dbs := on(context.WithoutCancel(ctx), d, exe, say) // the writes of the Engine's own stop are still sent
	defer dbs.end()
	rounds.counts(dbs.asked)
	procs := &processReader{read: proc.ReadTable, wait: tableWait}
	c := process.Config{
		Lock:    filepath.Join(d.State, process.LockName),
		Abandon: abandons(startedBy(getenv)),
		Log:     errw,
		Folder:  door.Dir(sockets),
		Record: func(addr string) error {
			if err := door.Record(d.State, addr); err != nil {
				return err
			}
			if err := engineclient.ClearRestart(d.State); err != nil { // it is back
				say("%v", err)
			}
			return nil
		},
		Listening: func(addr string) {
			say("listening at %s", addr)
			// a door that stops answering ends the Engine, its stacks in its log, and its unit starts it again
			limit, every := doorBounds(d)
			go worker.Door(ctx, limit, every, engineclient.AtSocket(d.State).Up, errw)
		},
		Databases:      dbs.databases,
		Moves:          dbs.moves,
		Stream:         commitStream,
		HandRows:       rows.hand,
		HandTakeIn:     rows.handTakeIn,
		HandOwned:      rows.handOwned,
		HandMachine:    rows.handMachine,
		HandInside:     rows.handInside,
		Processes:      func() []spec.EngineProcess { return append(procs.processes(), rounds.loops(os.Getpid())...) },
		OwnCPU:         proc.OwnCPU,
		Exits:          proc.WatchExits,
		Traces:         engineclient.TracesAt(d.State),
		Workers:        work,
		LastRound:      rounds.of,
		OwnCall:        engineclient.OwnCall,
		StartedBy:      startedBy(getenv),
		Say:            say,
		JobHistoryKeep: jobHistoryKeep(d),
		Decide:         answersIn(own, decide(getenv, skein)),
		HookPort:       hookPort(d, say, hookport.Listen),
		Down:           ledger.DownLine,
		Sweep:          sweepRule(d), //nolint:contextcheck // the registry bounds its own wait on the Engine
		Schedule:       backupSchedule(d),
		Upkeep:         dbs.upkeep,
		Probes:         probes(d), //nolint:contextcheck // the registry bounds its own wait on the Engine
		ProbeRun:       probe.Runner{}.RunProbe,
		ProbeLine:      ledger.ProbeLine,
		Wake:           wakes(skein, own),
		IdleClose:      idleClose,
		Weigh:          func(ctx context.Context, fleet string) error { return prune.Weigh(ctx, d, fleet, time.Now()) },
		Notes:          inbox.Bodies{Dirs: d},
		Registered: func(fleet string) (bool, error) { //nolint:contextcheck // the registry bounds its own wait on the Engine
			_, ok, err := registry.Lookup(d, fleet)
			return ok, err
		},
		Machine:     machine,
		State:       d.State,
		Inbox:       hostInbox(machine),
		UnsentMoved: unsentMoved(d.State, watching(ctx, say, "an event kept unsent is taken in"), say),
		TakeIn:      func(put func(spec.SpoolEvent, []byte) error) error { return unsent.TakeIn(d.State, put) },
		Waiting:     func() (int, time.Time, error) { return unsent.Waiting(d.State) },
		KeepUnsent:  func(p spec.EventPut) error { return keepUnsent(d.State, p) },
		Answers:     func(ctx context.Context) bool { return engineclient.AtSocket(d.State).Up(ctx) == nil },
		RestAfter:   restAfter(d),
		Rested:      ledger.RestedLine,
		Alive:       proc.Alive,
		Leads:       leads(d),
		Lines:       nowline.Untold(d.State),
		Jobs:        jobRuns(d),
		Slots:       jobSlots(d, watching(ctx, say, "who holds a job slot is read")),
		Accounts:    accountReads(ctx, watching(ctx, say, "the accounts' limits are read")),
		Stopped:     func(s spec.EngineStop) error { return door.RecordStop(d.State, s) },
		LastStop:    engineclient.TracesAt(d.State).LastStop,
		Build:       versionLine(version, commit),
		TakeInFleet: func(fleet string, put func(spec.SpoolEvent, []byte) error) error {
			return unsent.TakeInProject(d.State, fleet, put)
		},
	}
	c.Stopped = marksRestart(c.StartedBy, d.State, c.Stopped)
	err = process.Run(ctx, c)
	if why := context.Cause(ctx); errors.Is(why, spec.ErrEngineReplaced) {
		say("%v: it ends, and its login unit starts the new one", why)
		return replaced()
	}
	if err != nil {
		say("%v", err)
	}
	code := codeOf(err, c.StartedBy)
	if code == 0 {
		say("stopped")
	}
	return code
}

// codeOf is the exit code of a run that by started and that ended on err. One
// whose end was asked for is 0 to its login unit though it failed as it
// stopped, since the unit starts it again after any other code.
func codeOf(err error, by string) int {
	switch {
	case err == nil || cleanly(by, process.EndWasAsked(err)):
		return 0
	case errors.Is(err, process.ErrRunning):
		return busy
	}
	return 1
}

// whenReplaced ends ctx, with spec.ErrEngineReplaced naming how, once one of runs is
// another file than the one read as the engine started. It looks when n
// tells one of them moved, again programAgain later while one is not there,
// as between an install's remove and its write, and after programMost
// whatever was told: a link put in a link's place moves no file it watches.
// It ends the engine only once the files are quiet for programAgain, so an
// install still writing one, or yet to write the other, is waited out and
// the login unit starts whole programs, once.
func whenReplaced(ctx context.Context, n notices, runs []osmachine.Started, end context.CancelCauseFunc) {
	for {
		next := programMost
		for _, r := range runs {
			// Watched before it is read, so what moves after the read is told,
			// and again at each look: a file put back is a new one to watch.
			if err := n.Watch(r.Path); errors.Is(err, fs.ErrNotExist) {
				next = programAgain
			}
			if r.Changed() == "" {
				continue
			}
			if !settled(ctx, n.Moved(), runs) {
				return
			}
			if why := r.Changed(); why != "" { // "" while it is gone again: the next look says
				end(fmt.Errorf("%w: %s", spec.ErrEngineReplaced, why))
				return
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-n.Moved():
		case <-time.After(next):
		}
	}
}

// settled waits until runs' files have not moved for programAgain, told or
// read; false when ctx ends first. They are read as well since Windows tells
// of no write to a file still open.
func settled(ctx context.Context, moved <-chan struct{}, runs []osmachine.Started) bool {
	for {
		var now []osmachine.Started
		for _, r := range runs {
			if s, err := osmachine.Running(r.Path); err == nil {
				now = append(now, s)
			}
		}
		select {
		case <-ctx.Done():
			return false
		case <-moved:
			continue
		case <-time.After(programAgain):
		}
		if !slices.ContainsFunc(now, func(s osmachine.Started) bool { return s.Changed() != "" }) {
			return true
		}
	}
}

// marksRestart is stopped, which first leaves the mark of a planned restart
// where this run, by, is its login unit's and ends since its program was
// replaced: the unit starts the new one. With no unit nothing does, so none
// is left.
func marksRestart(by, state string, stopped func(spec.EngineStop) error) func(spec.EngineStop) error {
	return func(s spec.EngineStop) error {
		var err error
		if s.Reason == spec.EngineStopReplaced && by == spec.EngineStartedByService {
			err = engineclient.MarkRestart(state, s.At)
		}
		return errors.Join(err, stopped(s))
	}
}

// startedBy is who started this engine: its login unit where the unit's
// variable is set, a person otherwise.
func startedBy(getenv func(string) string) string {
	if getenv(spec.EngineServiceEnv) != "" {
		return spec.EngineStartedByService
	}
	return spec.EngineStartedByHand
}

// withoutUnit is environ without the unit's variable, so an engine run by
// hand from something a worker started is not taken for the unit's, and
// without the day log's, which is the Engine's alone.
func withoutUnit(environ []string) []string {
	return slices.DeleteFunc(environ, func(kv string) bool {
		return strings.HasPrefix(kv, spec.EngineServiceEnv+"=") || strings.HasPrefix(kv, spec.EngineDayLogEnv+"=")
	})
}

// commitStream is the stream of the owned fleets' commits, as the Engine
// heard them of skein-database, which its own clients follow.
func commitStream(projects func() []string) spec.CommitStream {
	return commitstream.New(spec.EngineProgram, projects)
}
