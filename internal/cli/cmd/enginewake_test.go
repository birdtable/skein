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

// wakeBackups, wakeExports and wakeLedger are the Engine down until its
// unit is started.
type (
	wakeBackups struct {
		*fakeBackups
		unit *fakeEngineUnit
	}
	wakeExports struct {
		*fakeExports
		unit *fakeEngineUnit
	}
	wakeLedger struct{ unit *fakeEngineUnit }
)

// saysStart is the start's one line, by its verb: its words are wakeEngine's.
var saysStart = regexp.MustCompile(`(?m)^\s*start\s`)

func downUntil(u *fakeEngineUnit) error {
	if u.starts == 0 {
		return spec.ErrEngineDown
	}
	return nil
}

func (w wakeBackups) Held(ctx context.Context) (spec.EngineFleets, error) {
	h, _ := w.fakeBackups.Held(ctx) // the fake's held is unset here: down is the unit's
	return h, downUntil(w.unit)
}

func (w wakeExports) Export(ctx context.Context, fleet, name string) (spec.EngineExported, error) {
	if err := downUntil(w.unit); err != nil {
		return spec.EngineExported{}, err
	}
	return w.fakeExports.Export(ctx, fleet, name)
}

func (w wakeLedger) Ledger(context.Context, string, string, io.Writer) error {
	return downUntil(w.unit)
}

func (w wakeLedger) LedgerAfter(context.Context, string, string, uint64, io.Writer) error {
	return downUntil(w.unit)
}

// backup, export and verify, run by a person while the Engine is down,
// have its unit started, say so, and go on, except verify,
// which has no --apply and starts nothing; an agent's run and
// a dry run start nothing, and end as the Engine down ends.
//
// What it costs when this fails: a person told a command can't run while
// the Engine it needs could have been started, or an agent's command
// starting the Engine, which only a person does.
func TestAPersonsBackupExportAndVerifyStartTheEngine(t *testing.T) {
	swap(t, &launchdHere, true) // the unit is the fake's, whatever system this is
	root := isolate.TempDir(t)
	d := paths.Dirs{Home: root, State: root, Config: root}
	roster := filepath.Join(root, "skein.toml")
	if err := os.WriteFile(roster, []byte("project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 1\n[agents]\nhub = { kind = \"lead\", repo = \"acme/hq\" }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		run  func(*fakeEngineUnit) int
	}{
		{"backup", func(u *fakeEngineUnit) int {
			swap(t, &EngineBackups, func(string) spec.EngineBackups { return wakeBackups{&fakeBackups{}, u} })
			return Backup(t.Context(), d, BackupOptions{To: filepath.Join(root, "backups"), Keep: 1})
		}},
		{"export", func(u *fakeEngineUnit) int {
			swap(t, &EngineExports, func(string) spec.EngineExports { return wakeExports{&fakeExports{}, u} })
			return Export(t.Context(), d, ExportOptions{Fleet: "acme", Name: "first"})
		}},
		{"verify", func(u *fakeEngineUnit) int {
			swap(t, &EngineLedger, func(string) spec.EngineLedger { return wakeLedger{u} })
			return Verify(t.Context(), d, VerifyOptions{File: roster})
		}},
	} {
		for _, who := range []string{"person", "agent", "dry run"} {
			t.Run(c.name+" by "+who, func(t *testing.T) {
				unit := &fakeEngineUnit{job: spec.ServiceJob{Installed: true, Phase: spec.PhaseStopped}}
				engineHere(t, &fakeDoor{}, unit)
				dryRun(t, who == "dry run")
				if who == "agent" {
					t.Setenv("SKEIN_AGENT", "hub")
				}
				out, code := capture(t, func() int { return c.run(unit) })
				switch {
				case c.name == "verify": // it has no --apply, so it never starts the Engine, and says which command does
					if unit.starts != 0 || code != 4 || saysStart.MatchString(out) || !strings.Contains(out, "skein engine start starts it") {
						t.Errorf("verify: exit %d, %d starts, want 4 and none, naming skein engine start:\n%s", code, unit.starts, out)
					}
				case who == "person" && c.name == "export": // a read of the past: its start is one line (wakeForPast)
					if code != 0 || unit.starts != 1 || !strings.Contains(out, "Engine started to read the records (") {
						t.Errorf("exit %d, %d starts, want 0 and one, said:\n%s", code, unit.starts, out)
					}
				case who == "person" && (code != 0 || unit.starts != 1 || !saysStart.MatchString(out)):
					t.Errorf("exit %d, %d starts, want 0 and one, said:\n%s", code, unit.starts, out)
				case who != "person" && unit.starts != 0:
					t.Errorf("%d starts, want none, said:\n%s", unit.starts, out)
				}
			})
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
	swap(t, &launchdHere, true) // the unit is the fake's, whatever system this is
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
func TestTheHookNeverStartsTheEngine(t *testing.T) {
	unit := &fakeEngineUnit{job: spec.ServiceJob{Installed: true, Phase: spec.PhaseStopped}}
	door := &fakeDoor{}
	engineHere(t, door, unit)
	t.Setenv("XDG_STATE_HOME", isolate.TempDir(t))
	t.Setenv("LOCALAPPDATA", isolate.TempDir(t)) // where Windows has them
	for _, agent := range []string{"", "hub"} {
		t.Setenv("SKEIN_PROJECT", "acme")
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
