package cmd

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/agentrows"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// skein job history prints this machine's runs the Engine keeps, each with
// its wait, run time, exit and load, an unended one as such, narrowed to an
// agent where asked; --json gives each with waited_s and ran_s; and a down
// Engine is not ready, saying so.
//
// What it costs when this fails: a landing's wait and run time are read
// from lines agents wrote by hand again.
func TestJobHistoryPrintsTheRunsTheEngineKeeps(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineJobHistory
	kept := &contract.Kept{}
	swap(t, &EngineJobHistory, func(string) spec.JobHistory { return kept })
	box := agentrows.Machine()
	at := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	end, exit, l := at.Add(10*time.Minute), 1, 3.5
	for _, r := range []spec.JobRun{
		{Machine: box, Job: "check", Slot: 1, QueuedAt: at.Add(-2 * time.Minute), StartedAt: at, EndedAt: &end, Exit: &exit,
			Agent: "builder-2", Command: "task check", LoadStart: &l},
		{Machine: box, Job: "heavy-test", QueuedAt: at.Add(time.Minute), StartedAt: at.Add(time.Minute), Agent: "e2e", Command: "task verify"},
		{Machine: "other", Job: "check", QueuedAt: at, StartedAt: at, Agent: "builder-2", Command: "away"},
	} {
		if err := kept.KeepJobRun(t.Context(), r, time.Time{}); err != nil {
			t.Fatal(err)
		}
	}
	d := paths.Dirs{State: isolate.TempDir(t)}
	out, code := capture(t, func() int { return JobHistory(t.Context(), d, JobHistoryOptions{}) })
	if code != 0 || !strings.Contains(out, "builder-2") || !strings.Contains(out, "waited 2m0s, ran 10m0s, exit 1, load 3.5→?") ||
		!strings.Contains(out, "no end") || strings.Contains(out, "away") {
		t.Errorf("exit %d:\n%s", code, out)
	}
	out, code = capture(t, func() int { return JobHistory(t.Context(), d, JobHistoryOptions{Agent: "e2e", JSON: true}) })
	var got []struct {
		Job     string `json:"job"`
		WaitedS int64  `json:"waited_s"`
		RanS    *int64 `json:"ran_s"`
	}
	if err := json.Unmarshal([]byte(out), &got); code != 0 || err != nil || len(got) != 1 || got[0].Job != "heavy-test" || got[0].RanS != nil {
		t.Errorf("--agent e2e --json: exit %d, %+v (%v)\n%s", code, got, err, out)
	}
	for since, want := range map[string]int{"30m": 0, "2h": 2, at.Add(-time.Minute).Format(time.RFC3339): 2} {
		if out, code := capture(t, func() int { return JobHistory(t.Context(), d, JobHistoryOptions{Since: since}) }); code != 0 || strings.Count(out, "waited ") != want {
			t.Errorf("--since %s: exit %d, want %d runs:\n%s", since, code, want, out)
		}
	}
	if out, code := capture(t, func() int { return JobHistory(t.Context(), d, JobHistoryOptions{Since: "lately"}) }); code != 2 || !strings.Contains(out, "--since") {
		t.Errorf("--since lately: exit %d, want 2:\n%s", code, out)
	}
	kept.Down = spec.ErrEngineDown
	if out, code := capture(t, func() int { return JobHistory(t.Context(), d, JobHistoryOptions{}) }); code == 0 || !strings.Contains(out, "skein is not up") {
		t.Errorf("a down Engine: exit %d:\n%s", code, out)
	}
}
