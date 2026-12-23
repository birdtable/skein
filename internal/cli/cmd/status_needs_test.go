package cmd

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// What skein agent, fleet show and their --json mark and count, and what the
// count lines count (seenOf), is contract.NeedFor's and contract.Tally's. The
// view and the report are held to the same rule by their own packages' tests.
func TestStatusNeedsAreNeedFors(t *testing.T) { //nolint:paralleltest // serial: it swaps the package's seams
	d := envDirs(t)
	d.State = isolate.TempDir(t)
	if err := ledger.Append(d, ledger.Line{At: time.Now(), Project: "acme", Agent: "capped", Action: ledger.Queued, Reason: "cap 2 reached"}); err != nil {
		t.Fatal(err)
	}
	swap(t, &stalledRead, func(paths.Dirs, string, map[string]machine.Job, time.Time) ([]spec.StalledSlot, []spec.UnreadSlot, string) {
		return []spec.StalledSlot{{Holder: spec.SlotHolder{Project: "acme", Agent: "stuck"}}}, nil, ""
	})
	for _, c := range []struct {
		name, state, note string
		want              contract.Need
	}{
		{"asks", string(contract.WaitingOnYou), "permission prompt", contract.NeedPermission},
		{"stuck", string(contract.Working), "", contract.NeedStalled},
		{"capped", string(contract.Queued), "", contract.NeedGuard},
		{"behind", string(contract.Queued), "", ""},
		{"off", string(contract.Held), "", ""},
	} {
		r := StatusReport{Project: "acme", Agents: []AgentStatus{{Name: c.name, State: c.state, Note: c.note}}}
		r.markNeeds(d)
		if got := contract.Need(r.Agents[0].Needs); got != c.want {
			t.Errorf("%s: needs %q, want %q", c.name, got, c.want)
		}
		if want := contract.Tally(seenOf(d, "acme", r.Agents), false).NeedsYou; r.NeedsYou != want {
			t.Errorf("%s: needsYou %d, the count line's %d", c.name, r.NeedsYou, want)
		}
	}
	down := StatusReport{Project: "acme", Unread: []string{"hook events: " + spec.ErrEngineDown.Error()},
		Agents: []AgentStatus{{Name: "asks", State: string(contract.WaitingOnYou)}}}
	down.markNeeds(d)
	if down.NeedsYou != 2 {
		t.Errorf("with the Engine down, needsYou %d, want 2: the agent and the Engine", down.NeedsYou)
	}
}
