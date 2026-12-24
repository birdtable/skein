package cmd

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	api "github.com/birdtable/skein/internal/app/query/shape"
	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/tui"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// Each of the eleven states stands where a start sees it: the five running
// states are running, an unknown state is unread and never off (R5), and an
// agent at the top has no lead.
//
// What it costs when this fails: the Start screen lists a running agent to
// start again, or an agent whose state was not read as off.
func TestTheStartScreenReadsEachState(t *testing.T) {
	t.Parallel()
	for s, want := range map[string]tui.Status{
		"working": tui.StatusRunning, "waiting on you": tui.StatusRunning, "idle": tui.StatusRunning,
		"starting": tui.StatusRunning, "standing down": tui.StatusRunning,
		"stopped unexpectedly": tui.StatusDown, "exited": tui.StatusOff, "done": tui.StatusOff,
		"not started": tui.StatusOff, "held by you": tui.StatusHeld, "queued": tui.StatusQueued,
		"unknown": tui.StatusUnread, "new to this build": tui.StatusUnread,
	} {
		if got := memberOf(api.Agent{Name: "hub", State: s}, time.Time{}).Status; got != want {
			t.Errorf("%q stands as %d, not %d", s, got, want)
		}
	}
	last := time.Date(2026, 12, 15, 10, 2, 0, 0, time.UTC)
	m := memberOf(api.Agent{Name: "hub", ReportsTo: "operator", State: "exited", Desired: "on demand", Last: &api.Doing{Since: last}}, last.Add(-time.Hour))
	if m.Lead != "" || m.Status != tui.StatusOff || !m.OnDemand || m.Last == nil || !m.Last.Equal(last) || m.Started == nil || !m.Started.Equal(last.Add(-time.Hour)) {
		t.Errorf("hub reads as %+v", m)
	}
	if m := memberOf(api.Agent{Name: "builder-2", ReportsTo: "hub", State: "unknown"}, time.Time{}); m.Lead != "hub" || m.Status != tui.StatusUnread || m.Last != nil || m.Started != nil {
		t.Errorf("builder-2 reads as %+v", m)
	}
}

// The roster's last start of an agent is the ledger's last start, resume or
// adopt of it, not a later line of another kind.
//
// What it costs when this fails: with none down, the Start screen opens on an
// agent because skein last parked or queued it.
func TestTheStartScreenReadsTheLastStart(t *testing.T) {
	t.Parallel()
	s := &appSource{d: paths.Dirs{State: isolate.TempDir(t)}}
	at := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	for i, action := range []string{ledger.Started, ledger.Resumed, ledger.Parked} {
		if err := ledger.Append(s.d, ledger.Line{At: at.Add(time.Duration(i) * time.Hour), Project: "acme", Agent: "hub", Action: action, Reason: "asked"}); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := statusread.LastStart(s.starts("acme"), "hub"), at.Add(time.Hour); !got.Equal(want) {
		t.Errorf("hub was last started %s, want %s", got, want)
	}
}

// A fleet's folder reads as New fleet writes one, ~ and forward slashes on
// every system, and Permissions says what permission_mode sets.
//
// What it costs when this fails: one folder is written two ways, or a person
// is told to set a key and not what it does.
func TestTheAppWritesFoldersAndPermissionsPlainly(t *testing.T) {
	t.Parallel()
	home := isolate.TempDir(t)
	if got := tilde(paths.Dirs{Home: home}, filepath.Join(home, "fleets", "acme")); got != "~/fleets/acme" {
		t.Errorf("acme's folder reads %q", got)
	}
	lines := modeLines(nil)
	if got := lines[len(lines)-1].Text; !strings.HasPrefix(got, "Whether agents ask before they act. Set permission_mode") {
		t.Errorf("Permissions ends on %q", got)
	}
}

// Since when an agent is down or off is the Engine's row of it: one that runs
// has none, nor has one whose row still says it runs.
//
// What it costs when this fails: the Start screen says an agent exited at the
// time it started.
func TestTheStartScreenReadsWhenAnAgentEnded(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 15, 10, 2, 0, 0, time.UTC)
	ms := []tui.Member{{Name: "fell", Status: tui.StatusDown}, {Name: "off", Status: tui.StatusOff}, {Name: "runs", Status: tui.StatusRunning}, {Name: "late", Status: tui.StatusOff}, {Name: "none", Status: tui.StatusOff}}
	endedAt(ms, []spec.AgentState{
		{Agent: "fell", State: spec.AgentStopped, Since: at}, {Agent: "off", State: spec.AgentParked, Since: at.Add(time.Hour)},
		{Agent: "runs", State: spec.AgentStopped, Since: at}, {Agent: "late", State: spec.AgentRunning, Since: at}, {Agent: "none", State: spec.AgentStopped},
	})
	for i, want := range []time.Time{at, at.Add(time.Hour), {}, {}, {}} {
		if got := ms[i].Ended; (got == nil) != want.IsZero() || got != nil && !got.Equal(want) {
			t.Errorf("%s ended %v, want %v", ms[i].Name, got, want)
		}
	}
}
