package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/facts/registry"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// What skein agent, fleet show and their --json mark and count, and what the
// count lines count (seenOf), is contract.NeedFor's and contract.Tally's. The
// view and the report are held to the same rule by their own packages' tests.
func TestStatusNeedsAreNeedFors(t *testing.T) { //nolint:paralleltest // serial: it swaps the package's seams
	d := envDirs(t)
	d.State = isolate.TempDir(t)
	for agent, why := range map[string]string{"capped": "cap 2 reached", "full": "disk below floor"} {
		if err := ledger.Append(d, ledger.Line{At: time.Now(), Project: "acme", Agent: agent, Action: ledger.Queued, Reason: why}); err != nil {
			t.Fatal(err)
		}
	}
	swap(t, &stalledRead, func(paths.Dirs, string, map[string]roster.Job, time.Time) ([]spec.StalledSlot, []spec.UnreadSlot, string) {
		return []spec.StalledSlot{{Holder: spec.SlotHolder{Project: "acme", Agent: "stuck"}}}, nil, ""
	})
	for _, c := range []struct {
		name, state, note string
		want              contract.Need
	}{
		{"asks", string(contract.WaitingOnYou), "permission prompt", contract.NeedPermission},
		{"stuck", string(contract.Working), "", contract.NeedStalled},
		{"full", string(contract.Queued), "", contract.NeedGuard},
		{"capped", string(contract.Queued), "", ""},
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
	swap(t, &holdsRead, func(paths.Dirs, string) (func(string) (string, bool), error) { return nil, errors.New("no ledger") })
	unheld := StatusReport{Project: "acme", Agents: []AgentStatus{{Name: "capped", State: string(contract.Queued)}}}
	unheld.markNeeds(d)
	if len(unheld.Unread) != 1 || !strings.Contains(unheld.Unread[0], "no ledger") {
		t.Errorf("a hold not read is said as %q, want why", unheld.Unread)
	}
	down := StatusReport{Project: "acme", Unread: []string{"hook events: " + spec.ErrEngineDown.Error()},
		Agents: []AgentStatus{{Name: "asks", State: string(contract.WaitingOnYou)}}}
	down.markNeeds(d)
	if down.NeedsYou != 2 {
		t.Errorf("with the Engine down, needsYou %d, want 2: the agent and the Engine", down.NeedsYou)
	}
}

// With the Engine down, status and the fleet's count line count the same, the
// Engine one of what needs a person; a hold that can't be read is said.
func TestStatusAndTheFleetCountAgreeWithTheEngineDown(t *testing.T) { //nolint:paralleltest // serial: it swaps the package's seams
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	d := envDirs(t)
	if _, err := registry.Register(d, "acme", p.file, time.Unix(1, 0)); err != nil {
		t.Fatal(err)
	}
	// a queued start is one that needs the Engine
	if err := ledger.Append(d, ledger.Line{At: time.Now(), Project: "acme", Agent: "builder", Action: ledger.Queued, Reason: "behind hub"}); err != nil {
		t.Fatal(err)
	}
	swap(t, &EngineReads, func(string) spec.EngineReads { return engineReads{err: spec.ErrEngineDown} })
	out, _ := capture(t, func() int { return Status(d, StatusOptions{File: p.file, JSON: true}) })
	var r StatusReport
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatal(err, "\n", out)
	}
	count, err := tallyFleet(t.Context(), d, "acme")
	if err != nil {
		t.Fatal(err)
	}
	if r.NeedsYou == 0 || r.NeedsYou != count.NeedsYou {
		t.Errorf("status needsYou %d, the count line's %d, want the same and the Engine in it\n%s", r.NeedsYou, count.NeedsYou, out)
	}
}
