package main

import (
	"context"
	"os"

	"github.com/birdtable/go-proc/proc"
	"github.com/birdtable/skein/cmd/internal/wire"
	dredact "github.com/birdtable/skein/internal/domain/redact"
	"github.com/birdtable/skein/internal/kernel/redact"
	"github.com/birdtable/skein/internal/surfaces/cli/root"
)

// Stamped at build time by the Makefile. Empty in a plain `go build`.
var (
	version = ""
	commit  = ""
)

// wired gives the commands their adapters (cmd/internal/wire), which they
// reach only through the kernel, for this program and its environment.
func wired() {
	wire.Commands(wire.Program{Version: version, Commit: commit, Getenv: getenv, Hook: func() bool { return wire.IsHook(os.Args[1:]) }})
}

func main() {
	proc.NarrowUmask() // first: it covers every file and folder skein, and what it starts, makes
	wired()
	// The secrets' shapes every caller takes out, built once:
	// go-run's redact/shape rules and skein's own beside them, the kernel's
	// and domain/redact's More. A project's own patterns, when skein reads
	// them, are appended before New.
	rules, err := dredact.New()
	if err != nil {
		panic(err) // rules New refuses are a bug, which every test meets
	}
	redact.Use(rules)
	os.Args = wire.AsShim(os.Args) // started as the forge program's shim (cmd/internal/wire/wire_shim.go)
	code := root.Execute(version, commit)
	wire.Flush(context.Background())
	os.Exit(code)
}

// getenv is the process's environment, read here at the entry, where the
// environment may be read; the wiring hands it to dirs.ReadHere.
func getenv(key string) string { return os.Getenv(key) }
