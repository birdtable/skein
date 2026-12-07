package cmd

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// fakeRestores is the Engine's restore and ledger, its restores recorded.
type fakeRestores struct {
	asked []string
	lines string
	fails error
}

func (f *fakeRestores) Restore(_ context.Context, name, backup string) (string, error) {
	f.asked = append(f.asked, name+" "+backup)
	return "/state/replaced", f.fails
}

func (f *fakeRestores) Ledger(_ context.Context, _, _ string, w io.Writer) error {
	_, err := io.WriteString(w, f.lines)
	return err
}

func (f *fakeRestores) LedgerAfter(ctx context.Context, project, machine string, _ uint64, w io.Writer) error {
	return f.Ledger(ctx, project, machine, w)
}

// restore names the backup, its age and the lines written since in a dry run
// and asks the Engine for nothing (R1); --apply asks once for the backup the
// plan named; an agent's --apply, and a backup that is no longer the newest,
// are refused.
//
// What it costs when this fails: a fleet's record is put back without a
// person seeing what leaves it.
func TestRestorePlansThenAsksTheEngine(t *testing.T) {
	t.Setenv("SKEIN_AGENT", "")
	root := isolate.TempDir(t)
	d := paths.Dirs{Home: root, State: root, Config: root}
	file := filepath.Join(root, "skein.toml")
	if err := os.WriteFile(file, []byte("project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 1\n[agents]\nhub = { kind = \"lead\", repo = \"me/acme\" }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	taken := time.Now().Add(-3 * time.Hour)
	backups := &fakeBackups{made: []spec.DatabaseBackup{{Database: "fleet-acme", Path: "/b/new", Taken: taken}}}
	engine := &fakeRestores{lines: `{"at":"2000-01-01T00:00:00Z"}` + "\n" + `{"at":"` + time.Now().UTC().Format(time.RFC3339) + `"}` + "\n"}
	swap(t, &EngineBackups, func(string) spec.EngineBackups { return backups })
	swap(t, &EngineRestores, func(string) spec.EngineRestores { return engine })
	swap(t, &EngineLedger, func(string) spec.EngineLedger { return engine })
	run := func(o RestoreOptions) (string, int) {
		o.File, o.From = file, filepath.Join(root, "backups")
		return capture(t, func() int { return Restore(t.Context(), d, o) })
	}

	dryRun(t, true)
	out, code := run(RestoreOptions{})
	if code != 0 || len(engine.asked) != 0 {
		t.Fatalf("a dry run: code %d, asked %v:\n%s", code, engine.asked, out)
	}
	says(t, "the plan", out, "/b/new", "3 hours ago", "1 ledger line written since", "--apply")

	dryRun(t, false)
	if out, code = run(RestoreOptions{Backup: "/b/old"}); code == 0 || len(engine.asked) != 0 {
		t.Fatalf("a backup no longer the newest: code %d, asked %v", code, engine.asked)
	}
	says(t, "an old name", out, "read the plan again")
	out, _ = run(RestoreOptions{Backup: "/b/new"})
	if !slices.Equal(engine.asked, []string{"acme /b/new"}) {
		t.Fatalf("--apply asked %v:\n%s", engine.asked, out)
	}
	says(t, "the restore", out, "/state/replaced")
	engine.asked, backups.made = nil, []spec.DatabaseBackup{{Database: "machine", Path: "/b/machine", Taken: taken}}
	out, code = run(RestoreOptions{Machine: true})
	if code != 0 || !slices.Equal(engine.asked, []string{" /b/machine"}) {
		t.Fatalf("the machine's database: code %d, asked %q:\n%s", code, engine.asked, out)
	}
	says(t, "the machine's restore", out, "restored the machine's database")
	engine.asked, backups.made = []string{"acme /b/new"}, []spec.DatabaseBackup{{Database: "fleet-acme", Path: "/b/new", Taken: taken}}
	engine.fails = errors.New("restored, but the ledger has no line for the gap")
	out, code = run(RestoreOptions{})
	if code == 0 || strings.Contains(out, "not restored") {
		t.Fatalf("a restore that did not finish: code %d:\n%s", code, out)
	}
	says(t, "a restore that did not finish", out, "did not finish", "no line for the gap")
	t.Setenv("SKEIN_AGENT", "builder-2")
	if out, code = run(RestoreOptions{}); code != ending.Code(ending.Refused) || len(engine.asked) != 2 {
		t.Fatalf("an agent's --apply: code %d, asked %v:\n%s", code, engine.asked, out)
	}
}
