package main

// The fleets' loops inside this process, unless SKEIN_ENGINE_LOOPS says
// worker: a loop reaches its adapters as skein's own commands do, through the wiring
// the two programs share (cmd/internal/wire), and its fleet's rows with no
// call to this engine's own door (inprocess.go). At worker, nothing here runs
// and each fleet has a worker process of its own (workers.go), which is there
// to measure the one against the other.

import (
	"context"
	"fmt"

	"github.com/birdtable/skein/cmd/internal/wire"
	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/engine/host/process"
	"github.com/birdtable/skein/internal/hook"
	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/registry"
)

const (
	// loopsEnv has the Engine run each fleet's loop in its own process,
	// loopsInside and what it does unset, or in a worker process a fleet,
	// loopsWorker.
	loopsEnv    = "SKEIN_ENGINE_LOOPS"
	loopsInside = "inside"
	loopsWorker = "worker"
)

// runsLoops is whether the Engine runs the loops itself, on unless getenv
// says worker, and an error naming a value that is neither, which is on.
func runsLoops(getenv func(string) string) (bool, error) {
	switch v := getenv(loopsEnv); v {
	case "", loopsInside:
		return true, nil
	case loopsWorker:
		return false, nil
	default:
		return true, fmt.Errorf("%s is %q, which is neither %q nor %q: the fleets' loops run in this process", loopsEnv, v, loopsInside, loopsWorker)
	}
}

// loopsWiring is what wiring the loops takes: the wiring the two programs
// share, the skein beside this engine, its folders, machine and environment, the fleets' rows,
// logs and last rounds, and where it says a thing.
type loopsWiring struct {
	commands func(wire.Program) // wire.Commands
	getenv   func(string) string
	skein    string // the skein beside this program
	state    string
	machine  string
	rows     *ownRows
	logs     *loopLogs
	rounds   *loopRounds
	say      func(format string, a ...any)
}

// wire gives the loops what skein gives its commands, once a process and
// before any runs: their adapters, and a session that applies, as a worker
// is started with --apply. What the Engine answers in its own way is wired
// after it, since the last one wired stands. No loop takes the process's
// streams, which are every fleet's here: its lines go to its fleet's log.
// From here on work that carries no environment is refused one, since this
// process's own is no fleet's.
func (l loopsWiring) wire() {
	s := cmd.NewConsole()
	s.SetDryRun(false)
	cmd.SetConsole(s)
	cmd.SetBuild(version, commit)
	l.commands(wire.Program{Version: version, Commit: commit, Skein: l.skein, Getenv: l.getenv, Hook: func() bool { return false }, Loops: true})
	wireOwn(l.machine)
	wireSeams(l.rows, l.state, l.say)
	cmd.Lines = l.logs.session
	cmd.WatchLog = func(string) func() { return func() {} }
	cmd.LoopRounds = l.rounds.measure
	environ.MustBeCarried()
}

// inside is w with each fleet's worker run in this process by loop, and no
// program. The calls recorded and not yet sent go through flush as a loop
// ends, however it ended, its context over by then, and a fleet the workers
// forget is forgotten by rounds.
func inside(w spec.Workers, loop func(context.Context, spec.Fleet) error, flush func(context.Context), rounds *loopRounds) spec.Workers {
	w.Program, w.Args = "", nil
	w.Keeping.Forgot = rounds.drop
	w.Inside = func(ctx context.Context, f spec.Fleet) error {
		defer flush(context.WithoutCancel(ctx))
		return loop(ctx, f)
	}
	return w
}

// answersIn is decide answering in own, this engine's environment, under
// what the fleet's names: a request's context carries none, and git, asked
// for a guard, reads its PATH there.
func answersIn(own []string, decide process.Decide) process.Decide {
	return func(ctx context.Context, ask spec.HookAsk, fleet spec.Fleet, put process.PutEvent, binds spec.BindingRows) (spec.HookAnswer, error) {
		return decide(environ.With(ctx, "", own), ask, fleet, put, binds)
	}
}

// wireOwn wires what this process answers in its own way: its transcripts'
// memo, its registry of projects, its holds and the inbox of a hook's
// answers. It takes out what is a client's alone: a way to start the Engine,
// which this one, as it stops, would use to start another, and a hook's way
// to ask it.
func wireOwn(machine string) {
	registry.Up, cmd.RunEngine = nil, nil
	hook.Engine, hook.Traces = nil, nil
	wireTranscripts()
	wireProjects()
	wireHolds()
	useInbox(machine)
}

// wireHolds is the way to a fleet's stop holds: this engine's own door.
func wireHolds() {
	spec.RegisterHolds(func(state string) spec.HoldRows { return engineclient.AtSocket(state) })
}
