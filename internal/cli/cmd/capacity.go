package cmd

// doctor --capacity, how many agents of each role fit on a machine.
// It is the view's /api/v1/capacity printed for a person:
// one model, read.Reader.Capacity, and two ways to show it.

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/birdtable/skein/internal/app/observe"
	observed "github.com/birdtable/skein/internal/app/observe/contract"
	"github.com/birdtable/skein/internal/app/projectscope"
	api "github.com/birdtable/skein/internal/app/query/shape"
	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/view/read"
)

// capacityConfig is what the plan reads the machine with: the reader's
// defaults with machine.toml's readers handed in, and the tests' made-up machine.
var capacityConfig = machineReaderConfig //nolint:gochecknoglobals // the seam the tests swap for their made-up machine

// machineReaderConfig is the reader over this machine, under d: the reader's
// defaults, with machine.toml's readers, the machine file's, the agents' rows
// in skein-engine, the starts it holds and the last round's end handed in.
func machineReaderConfig(d paths.Dirs) (read.Config, error) {
	cfg, err := read.Default(d, read.MachineFiles{Path: machine.ConfigPath, Read: rostertree.ReadMachineView})
	if err == nil && EngineShown != nil {
		cfg.Shown = EngineShown(d.State).AgentsShown
	}
	cfg.HeldStarts = func(ctx context.Context, project string) ([]spec.HostQueued, error) {
		return statusread.HeldStarts(ctx, Engine.List, EngineHostQueue, d.State, project)
	}
	cfg.LastRound = func(f *roster.Formation) (observed.Round, error) { return lastRoundOf(d, f) }
	return cfg, err
}

// CapacityPlan prints the plan for one machine.toml profile over the
// project's roster. Done with a cap, failed when a role's cost could not be
// read, so there is none (R5), usage for a profile machine.toml lacks.
func CapacityPlan(d paths.Dirs, file, profile string, asJSON bool) int {
	f, code := load(d, file)
	if f == nil {
		return code
	}
	cfg, err := capacityConfig(d)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not find the folders the plan reads: %v", err))
	}
	cfg.Observe, cfg.Projects = observe.Port{}, func() ([]projectscope.Project, error) {
		return []projectscope.Project{{Name: f.Project, File: f.Path(), Status: projectscope.OK, Formation: f}}, nil
	}
	c, err := read.New(cfg).Capacity(rootCtx(), profile)
	switch {
	case errors.Is(err, machine.ErrNoConfig):
		return ending.As(ending.NotReady, ui.Die("%s: there is no machine.toml, so no profile to plan for: write [profiles.%s] there (ram, cores, reserve, headroom, swap)", cfg.MachineFile, profile))
	case errors.Is(err, read.ErrNoProfile):
		return ending.As(ending.Usage, ui.End(ui.Refused(err.Error())))
	case err != nil:
		return ending.As(ending.Failed, ui.Die("%v", err))
	}
	code = 0
	if c.Cap == nil {
		code = ending.Code(ending.Failed)
	}
	if asJSON {
		if c := printJSON(c); c != 0 {
			return c
		}
		return code
	}
	printCapacity(c)
	return code
}

func printCapacity(c api.Capacity) {
	p := c.Profile
	swap := "swap " + p.Swap
	if p.Swap == "" || p.Swap == "none" {
		swap = "no swap"
	}
	row := func(k, format string, a ...any) { con.Log("%s %s", con.Column(k, 9), fmt.Sprintf(format, a...)) }
	row("profile", "%s  %s, %d cores, reserve %s, headroom %.0f%%, %s", p.Name, sizeOf(p.RAM), p.Cores, sizeOf(p.Reserve), p.Headroom*100, swap)
	row("usable", "%s", sizeOf(c.Usable))
	var mix []string
	var at int64
	measured := true
	for _, r := range c.Roles {
		mix = append(mix, each(r.Agents, r.Role))
		if r.Usage.MemP95 == nil {
			measured = false
			continue
		}
		at += int64(r.Agents) * *r.Usage.MemP95
	}
	cost := con.Bad("unread")
	if measured && len(c.Roles) > 0 {
		cost = sizeOf(at) + " at p95"
	}
	row("roster", "%s: %s", strings.Join(mix, ", "), cost)
	samples := 0
	for _, r := range c.Roles {
		samples += r.Usage.Samples
		line := con.Bad("not sampled: no live agent of the role")
		if u := r.Usage; u.MemP95 != nil && u.CPUMean != nil {
			line = fmt.Sprintf("p95 %s, peak %s, cpu %.0f%%, %s", sizeOf(*u.MemP95), sizeOf(*u.MemPeak), *u.CPUMean, each(u.Samples, "sample"))
		}
		con.Info("%s %s", con.Column(r.Role, 14), line)
	}
	if c.Cap != nil {
		var fits []string
		for _, x := range c.Fits {
			fits = append(fits, each(x.Count, x.Role))
		}
		times := 0
		if len(c.Roles) > 0 && len(c.Fits) > 0 && c.Roles[0].Agents > 0 {
			times = c.Fits[0].Count / c.Roles[0].Agents
		}
		binds, other := "Memory", "CPU"
		if c.Binds == "cpu" {
			binds, other = "CPU", "memory"
		}
		row("fits", "the roster %s: %s (%d agents). %s binds before %s", plural(times, "time", "times"), strings.Join(fits, ", "), *c.Cap, binds, other)
		row("cap", "suggested machine cap %d, for a person to write into machine.toml (R1)", *c.Cap)
	} else {
		row("fits", "%s", con.Bad("unread: a role's cost could not be read, so there is no fit and no cap (R5)"))
	}
	row("based on", "%s", con.Attn(fmt.Sprintf("%s, one per live agent taken now: thin", each(samples, "sample"))))
	for _, u := range c.Unread {
		con.Info("%s", con.Note("not read: "+u.What+": "+u.Why))
	}
}

func each(n int, what string) string { return plural(n, what, what+"s") }
