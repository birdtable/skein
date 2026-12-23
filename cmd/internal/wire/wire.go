// Package wire builds the adapters skein's commands and a fleet's loop reach
// only through the kernel, and hands each to what calls it. It is the one
// place that names both sides, for the two programs that run a fleet: skein,
// and skein-engine where it runs the loops in its own process. Each adapter
// is wired from a file of its own, wire_<adapter>.go, so wiring another adds
// a file and a line in Commands. Each adapter value a command reaches is
// built through app/edges' Wrap for its port, so its calls are recorded as
// edge events; TestEveryAdapterIsWrapped holds it and names the ones not
// wrapped, each with its reason. It links no C code, since skein does not.
package wire

import (
	"context"

	"github.com/birdtable/skein/internal/app/edges"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Program is what the wiring takes from the program it is for.
type Program struct {
	// Version and Commit are the build's stamp, empty in a plain go build.
	Version, Commit string
	// Skein is the skein program by its full path, where this program is not
	// it: what an agent's hooks, its gh and its setup run. "" is this program.
	Skein string
	// Getenv is the process's environment, which the entry alone may read.
	Getenv func(key string) string
	// Hook is whether this run answers a runtime's hook, asked at each use.
	Hook func() bool
	// Loops is a program that runs fleets' loops in its own process beside
	// other work, so nothing wired may end it: a hung round ends its fleet's
	// loop alone (plan.RoundWatchdog), and no round is profiled.
	Loops bool
}

// recorder records every wrapped adapter's calls. wire_event.go gives it
// the machine's database, only on a run that may change something.
var recorder = &edges.Recorder{} //nolint:gochecknoglobals // one a process, as the ports it wires are

// program is the program Commands was called for.
var program Program //nolint:gochecknoglobals // as recorder

// Commands wires every adapter for p, once a process, before a command or a
// loop runs: importing the package wires nothing. What a program wires for
// itself afterwards stands in place of what is wired here.
func Commands(p Program) {
	program = p
	if p.Skein != "" {
		cmd.SetSkein(p.Skein)
	}
	for _, wire := range []func(){
		wireAccount,
		wireClaude,
		wireClaudebg,
		wireClirun,
		wireCswap,
		wireDaylog,
		wireDerived,
		wireDirs,
		wireDisk,
		wireEngineclient,
		wireEvent,
		wireFile,
		wireGit,
		wireGithub,
		wireGitread,
		wireHatch,
		wireInbox,
		wireLedger,
		wireMachine,
		wireNotify,
		wireOrca,
		wireProc,
		wireReceipts,
		wireRegistry,
		wireRunlog,
		wireService,
		wireShim,
		wireSSH,
		wireSuperset,
		wireTmux,
		wireTranscript,
		wireTSA,
		wireWorker,
	} {
		wire()
	}
}

// Flush sends the calls recorded since the last sum, as the program ends.
func Flush(ctx context.Context) {
	recorder.Flush() // the calls counted since the last sum, before the batch goes
	machineRecord.Flush(ctx)
}

// wireLaunchers registers each launcher own holds into spec.Wired, its
// factory wrapped so every launcher it makes records its calls, with the
// Runner it was registered with, and own's job host where it has one. A
// launcher's optional roles stay its own: the callers follow Unwrap
// (spec.RoleOf).
func wireLaunchers(own *spec.Launchers) {
	for _, name := range own.Names() {
		f, err := own.Factory(name)
		if err != nil {
			panic(err)
		}
		// linked from the start, so doctor --edges lists a launcher no
		// command made on this run: a launcher with no Runner is
		// made and asked its capabilities only, and refuses every command
		if _, err := edges.WrapLauncher(recorder, f(spec.LauncherOptions{})); err != nil {
			panic(err)
		}
		wrapped := func(o spec.LauncherOptions) spec.Launcher {
			w, err := edges.WrapLauncher(recorder, f(o))
			if err != nil {
				panic(err) // a link that conflicts with one held is a wiring bug
			}
			return w
		}
		if err := spec.Wired.Add(name, wrapped, own.Runner(name)); err != nil {
			panic(err)
		}
	}
	if h, err := own.Job(); err == nil {
		if err := spec.Wired.SetJobHost(h); err != nil {
			panic(err)
		}
	}
}
