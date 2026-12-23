package cmd

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/facts/ledger"
)

// a run through the real wait path writes one line saying what held
// the slot, who took it and for how long, with a secret in the command
// masked, why its signals were open, on a build with no block of them, and
// naming no agent, whose last line says whether it runs.
//
// What it costs when this fails: nobody can say which scripts take a job's
// slot, so a light run in the heavy-test slot goes unseen.
func TestAJobRunWritesOneTakeLine(t *testing.T) {
	jobHome(t, "[jobs.check]\nslots = 1\ncommands = [\"Bash(make check*)\"]\n")
	t.Setenv("SKEIN_PROJECT", "acme")
	t.Setenv("SKEIN_AGENT", "builder-2")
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
