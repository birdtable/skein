package cmd

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// wakeLedger is the Engine down until its unit is started.
type wakeLedger struct{ unit *fakeEngineUnit }

// saysStart is the start's one line, by its verb: its words are wakeEngine's.
var saysStart = regexp.MustCompile(`(?m)^\s*start\s`)

func downUntil(u *fakeEngineUnit) error {
	if u.starts == 0 {
		return spec.ErrEngineDown
	}
	return nil
}

func (w wakeLedger) Ledger(context.Context, string, string, io.Writer) error {
	return downUntil(w.unit)
}

func (w wakeLedger) LedgerAfter(context.Context, string, string, uint64, io.Writer) error {
	return downUntil(w.unit)
}

// verify, whoever runs it while the Engine is down, starts nothing and says
// which command does.
//
// What it costs when this fails: a check that changes nothing starts the
// Engine and every fleet it keeps.
func TestVerifyStartsNoEngine(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineLedger and the Engine's door
	swap(t, &loginServiceHere, true) // the unit is the fake's, whatever system this is
	root := isolate.TempDir(t)
	d := paths.Dirs{Home: root, State: root, Config: root}
	roster := filepath.Join(root, "skein.toml")
	if err := os.WriteFile(roster, []byte("fleet = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 1\n[agents]\nhub = { kind = \"lead\", repo = \"acme/hq\" }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, agent := range []string{"", "hub"} {
		unit := &fakeEngineUnit{job: spec.ServiceJob{Installed: true, Phase: spec.PhaseStopped}}
		engineHere(t, &fakeDoor{}, unit)
		swap(t, &EngineLedger, func(string) spec.EngineLedger { return wakeLedger{unit} })
		t.Setenv("SKEIN_AGENT", agent)
		out, code := capture(t, func() int { return Verify(t.Context(), d, VerifyOptions{File: roster}) })
		if unit.starts != 0 || code != 4 || saysStart.MatchString(out) || !strings.Contains(out, "skein engine start starts it") {
			t.Errorf("by %q: exit %d, %d starts, want 4 and none, naming skein engine start:\n%s", agent, code, unit.starts, out)
		}
	}
}

// A read of the past under --dry-run finds the Engine down and starts
// nothing: it ends not ready and says why, under --quiet too, which leaves
// out the line of a start and never of an answer that is unread.
//
// What it costs when this fails: --dry-run, which changes nothing, starts
// the Engine and every fleet it keeps.
func TestADryRunOfAReadStartsNoEngine(t *testing.T) { //nolint:paralleltest // it swaps the Engine's door, and ui.Run is the run's
	swap(t, &loginServiceHere, true) // the unit is the fake's, whatever system this is
	root := isolate.TempDir(t)
	d := paths.Dirs{Home: root, State: root, Config: root}
	was := ui.Run
	t.Cleanup(func() { ui.Run = was })
	for _, c := range []struct {
		dry, quiet   bool
		starts, code int
		says         string
	}{
		{true, false, 0, 4, pastDry},
		{true, true, 0, 4, pastDry},
		{false, false, 1, 0, "Engine started to read the history ("},
		{false, true, 1, 0, ""},
	} {
		ui.Run.DryRun, ui.Run.Quiet = c.dry, c.quiet
		unit := &fakeEngineUnit{job: spec.ServiceJob{Installed: true, Phase: spec.PhaseStopped}}
		engineHere(t, &fakeDoor{}, unit)
		out, code := capture(t, func() int { return wakeForPast(t.Context(), d, "to read the history", false) })
		if unit.starts != c.starts || code != c.code || !strings.Contains(out, c.says) || c.says == "" && out != "" {
			t.Errorf("--dry-run=%v --quiet=%v: exit %d, %d starts, want %d and %d, saying %q:\n%s", c.dry, c.quiet, code, unit.starts, c.code, c.starts, c.says, out)
		}
	}
}

// The hook never starts the Engine: whatever the event, and whoever runs
// it.
//
// What it costs when this fails: an agent's session starts the Engine,
// which only a person does.
func TestTheHookNeverStartsTheEngine(t *testing.T) { //nolint:paralleltest // serial: engineHere swaps the Engine's door
	unit := &fakeEngineUnit{job: spec.ServiceJob{Installed: true, Phase: spec.PhaseStopped}}
	door := &fakeDoor{}
	engineHere(t, door, unit)
	isolate.Folders(t)
	for _, agent := range []string{"", "hub"} {
		t.Setenv("SKEIN_FLEET", "acme")
		t.Setenv("SKEIN_AGENT", agent)
		for _, event := range []string{"SessionStart", "UserPromptSubmit", "PreToolUse", "PostToolUse", "Notification", "Stop", "FileChanged", "SessionEnd"} {
			swap[io.Reader](t, &hookIn, strings.NewReader(`{"session_id":"0f1e2d3c-4b5a-4968-8776-655443322110","cwd":"/w/acme/hub"}`))
			capture(t, func() int { return Hook("claude", event, "") })
		}
	}
	if unit.starts != 0 {
		t.Errorf("the hook started the Engine %d times", unit.starts)
	}
}
