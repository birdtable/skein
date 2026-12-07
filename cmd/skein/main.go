package main

// The binary is the one place that names both the commands and the adapters
// they reach only through the kernel. Each adapter is
// wired from a file of its own, wire_<adapter>.go, in an init that runs
// before main, so wiring an adapter adds a file and edits neither this one
// nor another adapter's. Each adapter value a command reaches is
// built through app/edges' Wrap for its port, so its calls are recorded as
// edge events; TestEveryAdapterIsWrapped
// holds it and names the ones not wrapped, each with its reason.

import (
	"context"
	"os"

	"github.com/birdtable/skein/internal/app/edges"
	dredact "github.com/birdtable/skein/internal/domain/redact"
	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/redact"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/root"
)

// recorder records every wrapped adapter's calls. wire_spool.go gives it
// the machine scope's spool, written only on a run that may change
// something.
var recorder = &edges.Recorder{}

// machineRecord is the recorder's events on their way to the spool and the
// engine; main flushes it as the program ends.
var machineRecord = &spool.Batch{} //nolint:gochecknoglobals // as recorder: wire_spool.go wires it

// Stamped at build time by the Makefile. Empty in a plain `go build`.
var (
	version = ""
	commit  = ""
)

func main() {
	// The secrets' shapes every caller takes out, built once:
	// go-run's redact/shape rules and skein's own beside them, the kernel's
	// and domain/redact's More. A project's own patterns, when skein reads
	// them, are appended before New.
	rules, err := dredact.New()
	if err != nil {
		panic(err) // rules New refuses are a bug, which every test meets
	}
	redact.Use(rules)
	os.Args = asShim(os.Args) // started as the forge program's shim (wire_shim.go)
	code := root.Execute(version, commit)
	machineRecord.Flush(context.Background())
	os.Exit(code)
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
		// command made on this run (#2509): a launcher with no Runner is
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

// getenv is the process's environment, read here at the entry, where the
// environment may be read; wire_dirs.go hands it to dirs.ReadHere.
func getenv(key string) string { return os.Getenv(key) }
