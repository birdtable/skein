package cmd

// skein engine start: a person's start of a stopped Engine, through the
// service manager where its unit is installed, else the program beside
// skein, started as a terminal would (startIt), which is all that can act
// while its socket takes no call. It shows what it would start, and the fleets the Engine resumes,
// and starts nothing under --dry-run (R1). An agent is refused.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// EngineStart starts the Engine's registered unit, waits for its socket to
// answer (awaitUnit), and lists every fleet it resumes with its roster's
// agents.
func EngineStart(ctx context.Context, d paths.Dirs) int {
	return engineStart(ctx, d, os.Getenv("SKEIN_AGENT")) //nolint:forbidigo // who runs the command: skein sets SKEIN_AGENT in every session it starts
}

// engineStart is EngineStart with who, the command's SKEIN_AGENT, read.
func engineStart(ctx context.Context, d paths.Dirs, who string) int {
	if who != "" {
		return ending.As(ending.Refused, ui.End(ui.Refused("the Engine was not started: "+who+" is an agent, and only a person starts the Engine")))
	}
	if EngineDoor == nil || d.State == "" {
		return ending.As(ending.Failed, ui.Die("this skein can't ask the Engine: it has no client of its socket, or no state folder"))
	}
	door := EngineDoor(d.State)
	switch err := door.Up(ctx); {
	case err == nil:
		return ui.End(ui.Done("the Engine is up already"))
	case !errors.Is(err, spec.ErrEngineDown):
		return because(engineCause(err), ending.As(ending.Failed, ui.Die("the Engine could not be read: %v", err)))
	}
	label, job, code := engineInstalled(ctx)
	if code != 0 {
		return code
	}
	runs := job.Phase == spec.PhaseRunning
	if !runs && (label != "" || con.DryRun()) {
		con.Change("start %s  the Engine", cmp.Or(label, engineLine()))
	}
	if con.DryRun() {
		sayResumed(ctx, d, "would resume")
		return dryRan("nothing started")
	}
	start := spec.Service.Start
	if runs {
		start = nil
	}
	return startEngine(ctx, d, door, label, start, func() string { return "" })
}

// engineInstalled is the Engine's unit and its job: no label where no
// login service runs or none is installed, which starts the program
// beside skein itself (startIt), and the end of a command that could not
// read it.
func engineInstalled(ctx context.Context) (string, spec.ServiceJob, int) {
	l := launchd()
	if !loginServiceHere || l == nil {
		return "", spec.ServiceJob{}, 0
	}
	label := l.EngineLabel()
	job, _, err := unitJob(ctx, l) // startIt says why there is none
	switch {
	case err != nil:
		return "", job, ending.As(ending.Failed, ui.Die("could not read whether %s is loaded: %v%s", label, err, noSession(err)))
	case !job.Installed:
		return "", job, 0
	}
	return label, job, 0
}

// startEngine runs the unit label by start, a Start or, after a stop, whose
// process may not be gone yet, a Restart, and nil where it runs; or with no
// label the program beside skein (bringUp). It waits for the Engine's socket
// and lists what it resumes. now is what its last line adds of the release
// that runs.
func startEngine(ctx context.Context, d paths.Dirs, door spec.EngineDoor, label string, start func(spec.Service, context.Context, string) error, now func() string) int {
	if label == "" {
		if err := BringUp(ctx, d, door); err != nil {
			return because(engineCause(err), ending.As(ending.NotReady, ui.Die("%v", err)))
		}
		return ui.End(ui.Done("the Engine is up" + now() + sayResumed(ctx, d, "resumed")))
	}
	if start != nil {
		if err := start(launchd(), ctx, label); err != nil {
			return ending.As(ending.Failed, ui.Die("could not start %s: %v", label, err))
		}
	}
	switch err := awaitUnit(ctx, d, door, label, aloud{}); {
	case errors.Is(err, spec.ErrEngineRestarting):
		return ending.As(ending.NotReady, ui.End(ui.Refused(err.Error()).Because(engineCause(err))))
	case err != nil:
		return because(engineCause(err), ending.As(ending.Failed, ui.Die("%v", err)))
	}
	return ui.End(ui.Done("the Engine is up" + now() + sayResumed(ctx, d, "resumed")))
}

// sayResumed is a line for each fleet on the Engine's list, with its
// roster's agents, and is the closing words' count of them, ": 3 fleets
// resumed"; a list or a roster that can't be read is said (R9).
func sayResumed(ctx context.Context, d paths.Dirs, verb string) string {
	list, err := fleets(d)
	var have []spec.Fleet
	if err == nil {
		have, err = list.Read(ctx)
	}
	if err != nil {
		con.Info("%s", con.Attn("the Engine's list could not be read: "+err.Error()))
		return ""
	}
	if len(have) == 0 {
		con.Info("%s", con.Note("no fleet is handed to the Engine"))
		return ""
	}
	for _, f := range have {
		sayFleet(d, verb, f.Name, f.File)
	}
	if len(have) == 1 {
		return ": 1 fleet " + verb
	}
	return fmt.Sprintf(": %d fleets %s", len(have), verb)
}

// sayFleet is one fleet's line: its name and its roster's agents.
func sayFleet(d paths.Dirs, verb, name, file string) {
	con.Info("%s", verb+" "+name+"  "+agentNames(d, file))
}

// agentNames is the agents the roster at file declares by name; the agents
// of a roster that can't be read are unread (R9).
func agentNames(d paths.Dirs, file string) string {
	f, err := rostertree.LoadRoster(d, file)
	switch {
	case err != nil:
		return "its agents are unread: its skein.toml can't be read"
	case len(f.Agents) == 0:
		return "no agent declared by name"
	}
	all := make([]string, 0, len(f.Agents))
	for _, a := range f.Agents {
		all = append(all, a.Name)
	}
	return strings.Join(all, ", ")
}
