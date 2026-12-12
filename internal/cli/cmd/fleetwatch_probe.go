package cmd

// The watch's run of the machine's probes, which tell their agent when
// a command exits non-zero (docs/configuration.md, Probes).

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/watch"
)

// ProbeRun runs one probe's command; cmd/skein wires the adapter's.
var ProbeRun spec.ProbeRun //nolint:gochecknoglobals // the binary's wiring, as EngineKept

// probeRound runs the probes that are due and returns their findings. It is
// the watch's, so it runs only where the round applies, and a run it cannot
// make is a ledger line and no finding (R9).
func probeRound(ctx context.Context, fl *crew) []watch.Finding {
	probes := machineOf(fl.Tree.Machine).Probes
	if len(probes) == 0 || ProbeRun == nil {
		return nil
	}
	dir := filepath.Join(fl.Dirs.State, fl.Roster.Project, "probes")
	_ = os.MkdirAll(dir, 0o700) //nolint:errcheck // a folder that cannot be made is a run that reads nothing, which the line says
	specs := make([]watch.ProbeSpec, 0, len(probes))
	for _, p := range probes {
		specs = append(specs, watch.ProbeSpec{Name: p.Name, Argv: p.Command, Every: p.Interval(), Timeout: p.Limit(), Agent: p.Agent, Dir: dir})
	}
	known := func(agent string) bool { _, ok := fl.Roster.Agent(agent); return ok }
	found, notes := watch.ProbeRound(ctx, fl.Roster.Project, specs, known, engineKept(fl.Dirs.State), ProbeRun, fl.Now())
	for _, n := range notes {
		_ = ledger.Append(fl.Dirs, ledger.Line{Project: fl.Roster.Project, Agent: n.Agent, Action: n.Action, Reason: n.Reason, By: fl.By}) //nolint:errcheck,contextcheck // a lost line is lost; ledger.Append is the surface's baselined call
	}
	return found
}

// probeNotes is the plan's line for each of the machine's probes: its argv
// whole and when the Engine's next round runs it, which a dry run only
// says (R1: nothing runs but under --apply). A record that cannot be read
// says so and gives no time, never "now".
func (fl *crew) probeNotes(ctx context.Context) []string {
	probes := machineOf(fl.Tree.Machine).Probes
	if len(probes) == 0 {
		return nil
	}
	rows, err := engineKept(fl.Dirs.State).Probes(ctx, fl.Roster.Project)
	kept := map[string]spec.ProbeState{}
	for _, r := range rows {
		kept[r.Name] = r
	}
	out := make([]string, 0, len(probes))
	for _, p := range probes {
		line := fmt.Sprintf("probe %s: %s, every %s, tells %s", p.Name, strings.Join(p.Command, " "), p.Every, p.Agent)
		switch r, ok := kept[p.Name]; {
		case err != nil:
			line += "; when it last ran is unread (" + err.Error() + ")"
		case !ok:
			line += "; never ran: due at the Engine's next round"
		default:
			line += "; next due " + r.LastRun.Add(p.Interval()).UTC().Format("15:04Z")
		}
		out = append(out, line)
	}
	return out
}
