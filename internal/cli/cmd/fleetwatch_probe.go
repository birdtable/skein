package cmd

// The round's run of the machine's probes, which tell their agent when a
// command exits non-zero (docs/configuration.md, Probes).

import (
	"context"
	"path/filepath"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/watch"
)

// ProbeRun runs one probe's command; cmd/skein wires the adapter's.
var ProbeRun spec.ProbeRun //nolint:gochecknoglobals // the binary's wiring, as EngineKept

// probeSpecs are the machine's probes as a round runs them.
func probeSpecs(fl *crew) []watch.ProbeSpec {
	dir := filepath.Join(fl.Dirs.State, fl.Roster.Project, "probes")
	var out []watch.ProbeSpec
	for _, p := range machineOf(fl.Tree.Machine).Probes {
		out = append(out, watch.ProbeSpec{Name: p.Name, Argv: p.Command, Every: p.Interval(), Timeout: p.Limit(), Agent: p.Agent, Dir: dir})
	}
	return out
}

// probeRound runs the probes that are due and returns their findings.
func probeRound(ctx context.Context, fl *crew) []watch.Finding {
	led, _ := spec.WiredLedger(fl.Dirs.State) //nolint:errcheck // no ledger is no line, never no run
	known := func(agent string) bool { _, ok := fl.Roster.Agent(agent); return ok }
	return watch.ProbeRound(ctx, fl.Roster.Project, probeSpecs(fl), watch.ProbeWiring{Known: known, Record: engineKept(fl.Dirs.State), Run: ProbeRun, Ledger: led}, fl.Now())
}
