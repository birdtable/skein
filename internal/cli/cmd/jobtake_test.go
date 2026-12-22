package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// a run through the real wait path writes one line saying what held
// the slot, who took it and for how long, with a secret in the command
// masked, why its signals were open, on a build with no block of them, and
// naming no agent, whose last line says whether it runs.
//
// What it costs when this fails: nobody can say which scripts take a job's
// slot, so a light run in the heavy-test slot goes unseen.
func TestAJobRunWritesOneTakeLine(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("LOCALAPPDATA", isolate.TempDir(t)) // where Windows has them
	config := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", config)
	t.Setenv("LOCALAPPDATA", isolate.TempDir(t)) // where Windows has them
	t.Setenv("SKEIN_PROJECT", "acme")
	t.Setenv("SKEIN_AGENT", "builder-2")
	if err := os.MkdirAll(filepath.Join(config, "skein"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(envDirs(t).Config, "machine.toml"), "[jobs.check]\nslots = 1\ncommands = [\"Bash(make check*)\"]\n")
	d := envDirs(t)
	out, code := capture(t, func() int {
		return Job(d, JobOptions{Name: "check", Argv: []string{"env", "GITHUB_TOKEN=" + fakeToken, "true"}})
	})
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	lines, _, err := ledger.Read(d, "acme")
	if err != nil || len(lines) != 1 {
		t.Fatalf("ledger lines = %+v, %v; want one", lines, err)
	}
	l := lines[0]
	if l.Action != ledger.JobTaken || l.By != "builder-2" || l.Agent != "" || l.Take == nil {
		t.Fatalf("line = %+v", l)
	}
	if k := *l.Take; k.Job != "check" || strings.Contains(k.Command, fakeToken) || !strings.HasSuffix(k.Command, " true") || k.Start.IsZero() || k.End.Before(k.Start) || k.WaitedS != 0 || k.Unconfined == "" || !strings.Contains(out, k.Unconfined) {
		t.Errorf("take = %+v", k)
	}
}
