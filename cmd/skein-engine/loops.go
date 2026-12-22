package main

// The fleets' loops inside this process, where SKEIN_ENGINE_LOOPS says so:
// a loop reaches its adapters as skein's own commands do, through the wiring
// the two programs share (cmd/internal/wire). Unset, nothing here runs and
// each fleet has a worker process of its own (workers.go).

import (
	"fmt"

	"github.com/birdtable/skein/cmd/internal/wire"
	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/hook"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/registry"
)

const (
	// loopsEnv has the Engine run each fleet's loop in its own process,
	// where it is loopsInside.
	loopsEnv    = "SKEIN_ENGINE_LOOPS"
	loopsInside = "inside"
)

// runsLoops is whether the Engine runs the loops itself, off unless getenv
// says inside, and an error naming a value that is neither.
func runsLoops(getenv func(string) string) (bool, error) {
	switch v := getenv(loopsEnv); v {
	case "":
		return false, nil
	case loopsInside:
		return true, nil
	default:
		return false, fmt.Errorf("%s is %q, which is not %q: each fleet has a worker process", loopsEnv, v, loopsInside)
	}
}

// wireLoops gives the loops what skein gives its commands, once a process
// and before any runs: their adapters, and a session that applies, as a
// worker is started with --apply. What the Engine answers in its own way is
// wired again after it, since the last one wired stands.
func wireLoops(getenv func(string) string, machine string) {
	s := cmd.NewConsole()
	s.SetDryRun(false)
	cmd.SetConsole(s)
	cmd.SetBuild(version, commit)
	wire.Commands(wire.Program{Version: version, Commit: commit, Getenv: getenv, Hook: func() bool { return false }, Loops: true})
	wireOwn(machine)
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
