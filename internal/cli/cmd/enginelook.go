package cmd

// skein engine, with no subcommand: the Engine's state in plain words (app/engine's
// Look), each fleet by its count line. It only reads and starts nothing, and with the Engine down it
// prints one line and ends not ready.

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// EngineLooks reads the running Engine's own run and its fleets' keeping
// state, which cmd/skein wires.
var EngineLooks func(state string) spec.EngineLook //nolint:gochecknoglobals // wired by cmd/skein

// engineLookClock is the time the block is read at; a test sets it.
var engineLookClock = time.Now //nolint:gochecknoglobals // a test's clock

// EngineLookRun prints the Engine's state: 0 where it answered, not ready
// where it is down, failed where the answer could not be read.
func EngineLookRun(ctx context.Context, d paths.Dirs, asJSON bool) int {
	if EngineLooks == nil || d.State == "" {
		return ending.As(ending.Failed, ui.Die("this skein can't read the Engine: it has no reader of it, or no state folder"))
	}
	got, err := engine.Look(ctx, EngineLooks(d.State), engineLookClock)
	switch {
	case engine.IsDown(err):
		con.Log("%s", engine.DownLine)
		if why := whyDown(ctx, d.State); why != "" {
			con.Log("  %s", why)
		}
		con.Log("  %s", atLoginLine(ctx))
		return because(reasons.CauseEngineDown, ending.Code(ending.NotReady))
	case err != nil:
		return because(engineCause(err), ending.As(ending.Failed, ui.Die("the Engine's own run could not be read: %v", err)))
	}
	got.SafetyRound, got.SilenceRead, got.AuditRead = safetyWords(d), silenceWords(d), auditReadWords(d)
	got.Worker = workerWords(d)
	got.HTTPHook = httpHookWords(ctx, d)
	readAtLogin(ctx, &got)
	countFleets(ctx, d, &got)
	if asJSON {
		return printJSON(got)
	}
	for _, l := range got.Lines() {
		con.Log("%s", l)
	}
	con.Log("%s", atLoginLine(ctx))
	return 0
}

// safetyWords is machine.toml's [engine] safety_round as skein engine says
// it, "" where machine.toml can't be read.
func safetyWords(d paths.Dirs) string {
	c, err := thisMachineConfig(d)
	if err != nil {
		return ""
	}
	every, set := c.Engine.SafetyRounds()
	switch {
	case every == 0:
		return "off: engine.safety_round in machine.toml; the rounds run only on what the Engine is told"
	case !set:
		return "every " + every.String() + " unless the roster's [sweep] every says otherwise; engine.safety_round in machine.toml sets it, off turns it off"
	}
	return "every " + every.String() + ": engine.safety_round in machine.toml"
}

// silenceWords is machine.toml's [engine] silence_read as skein engine says
// it, "" where machine.toml can't be read.
func silenceWords(d paths.Dirs) string {
	c, err := thisMachineConfig(d)
	if err != nil {
		return ""
	}
	after := c.Engine.SilenceReads()
	if after == 0 {
		return "off: engine.silence_read in machine.toml; a working agent that says nothing is read by the safety round alone"
	}
	return "a working agent unheard for " + after.String() + " is read: engine.silence_read in machine.toml sets it, off turns it off"
}

// auditReadWords is machine.toml's [engine] audit_read as skein engine says
// it, "" where machine.toml can't be read.
func auditReadWords(d paths.Dirs) string {
	c, err := thisMachineConfig(d)
	if err != nil {
		return ""
	}
	every := c.Engine.AuditReads()
	if every == 0 {
		return "off: engine.audit_read in machine.toml; an event the Engine is never told of is not counted"
	}
	return "every " + every.String() + " while a session lives, against Claude's own list: engine.audit_read in machine.toml sets it, off turns it off"
}

// workerWords is each setting of a worker's memory and profile as skein
// engine says it, with where it came from, nil where machine.toml can't be
// read. A person's shell is not the Engine's environment, so a variable
// set here is said to be this shell's: the Engine takes it from its own.
func workerWords(d paths.Dirs) []string {
	c, err := thisMachineConfig(d)
	if err != nil {
		return nil
	}
	e := c.Engine
	var memory string
	switch limit, off := e.WorkerMemoryLimit(); {
	case off:
		memory = "worker_memory: no limit (engine.worker_memory = off in machine.toml)"
	case limit > 0:
		memory = fmt.Sprintf("worker_memory: %d MiB (engine.worker_memory in machine.toml)", limit>>20)
	default:
		memory = fmt.Sprintf("worker_memory: follows the live heap, %d times it, at least %d MiB (the default; engine.worker_memory in machine.toml sets it)", engine.WorkerMemoryTimes, engine.WorkerMemoryFloor>>20)
	}
	gc := "worker_gc: Go's own 100 (the default; engine.worker_gc in machine.toml sets it)"
	if n := e.WorkerGCPercent(); n > 0 {
		gc = fmt.Sprintf("worker_gc: %d (engine.worker_gc in machine.toml)", n)
	}
	profile := "worker_profile: none (the default; engine.worker_profile in machine.toml sets a folder)"
	if v := e.WorkerProfile; v != "" {
		profile = "worker_profile: " + v + " (engine.worker_profile in machine.toml)"
	}
	out := []string{memory, gc, profile}
	for _, env := range []struct{ name, key string }{{"GOMEMLIMIT", "worker_memory"}, {"GOGC", "worker_gc"}, {machine.WorkerProfileEnv, "worker_profile"}} {
		if v, ok := os.LookupEnv(env.name); ok { //nolint:forbidigo // read to say it: the Engine's own environment, not this shell's, decides
			out = append(out, fmt.Sprintf("%s is %q in this shell; the Engine's own environment, where set, wins over %s", env.name, v, env.key))
		}
	}
	return out
}
