package main

// The fleets' loops inside this process: a loop reaches its adapters as
// skein's own commands do, through the wiring the two programs share
// (cmd/internal/wire), and its fleet's rows with no call to this engine's own
// door (inprocess.go).

import (
	"context"

	"github.com/birdtable/skein/cmd/internal/wire"
	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/engine/host/process"
	"github.com/birdtable/skein/internal/facts/registry"
	"github.com/birdtable/skein/internal/hook"
	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A fleetLoop is a fleet's loop, run until its context ends, and flush what
// sends the calls it recorded and has not sent.
type fleetLoop struct {
	run   func(context.Context, spec.Fleet) error
	flush func(context.Context)
}

// skeinsLoop is the loop skein's commands are made of, its adapters wired by
// l, once a process.
func skeinsLoop(l loopsWiring) fleetLoop {
	l.wire()
	return fleetLoop{run: cmd.FleetLoop, flush: wire.Flush}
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
// before any runs: their adapters, and a session that applies. What the Engine answers in its own way is wired
// after it, since the last one wired stands. No loop takes the process's
// streams, which are every fleet's here: its lines go to its fleet's log.
// From here on work that carries no environment is refused one, since this
// process's own is no fleet's.
func (l loopsWiring) wire() {
	s := cmd.NewConsole()
	s.SetDryRun(false)
	cmd.SetConsole(s)
	cmd.SetBuild(version, commit)
	l.commands(wire.Program{Version: version, Commit: commit, Skein: l.skein, Getenv: l.getenv, Hook: func() bool { return false }})
	wireOwn(l.rows, l.state, l.machine)
	wireSeams(l.rows, l.state, l.say)
	cmd.Lines = l.logs.session
	cmd.LoopRounds = l.rounds.measure
	cmd.FileMoves = fileMoves
	environ.MustBeCarried()
}

// looped is w with loop as each fleet's worker. The calls recorded and not
// yet sent go through its flush as it ends, however it ended, its context over
// by then, and a fleet the workers forget is forgotten by rounds.
func looped(w spec.Workers, loop fleetLoop, rounds *loopRounds) spec.Workers {
	w.Keeping.Forgot = rounds.drop
	w.Loop = func(ctx context.Context, f spec.Fleet) error {
		defer loop.flush(context.WithoutCancel(ctx))
		return loop.run(ctx, f)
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
func wireOwn(rows *ownRows, state, machine string) {
	registry.Up, cmd.RunEngine = nil, nil
	hook.Engine, hook.Traces = nil, nil
	wireTranscripts()
	wireProjects(state)
	wireHolds(rows, state)
	wirePorts(rows, state)
	wireFleetRows(rows, state)
	wireMachine(rows, state)
	wireReadings(rows, state)
	wireDoor(rows, state)
	useInbox(rows, state, machine)
}

// wireHolds is the way to a fleet's stop holds: rows for the fleets under
// state, another state folder's Engine over its socket.
func wireHolds(rows *ownRows, state string) {
	spec.RegisterHolds(func(at string) spec.HoldRows {
		if at == state {
			return rows
		}
		return engineclient.AtSocket(at)
	})
}
