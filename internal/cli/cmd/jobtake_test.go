package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/jobs"
	"github.com/birdtable/skein/internal/kernel/spec"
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

// A skein job started inside a run that holds its queue's one slot runs at
// once in that slot, exits with its command's status and says the line to add
// to machine.toml. What it starts is told the same slot, and the slot stays
// its holder's when it ends.
//
// What it costs when this fails: on a machine whose machine.toml has no own,
// a gate that takes its slot itself waits for ever behind its own wrapper.
func TestAJobInsideItsQueuesHolderRunsInItsSlot(t *testing.T) {
	jobHome(t, "[jobs.check]\nslots = 1\ncommands = [\"Bash(npm run verify *)\"]\n")
	d := envDirs(t)
	all, err := jobs.Machine(d)
	if err != nil {
		t.Fatal(err)
	}
	dir, err := jobs.DirOf(d, "check", all["check"])
	if err != nil {
		t.Fatal(err)
	}
	h, err := jobs.Acquire(t.Context(), jobs.Spec{Dir: dir, Slots: 1, Holder: jobs.Holder{Job: "check", PID: os.Getpid(), Command: "npm run verify"}})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Release() // the test's own slot
	mark := fmt.Sprintf("check/%d/%d", h.Slot, os.Getpid())
	t.Setenv(spec.EnvJob, mark)
	told := filepath.Join(isolate.TempDir(t), "told")
	type ended struct {
		out  string
		code int
	}
	done := make(chan ended, 1)
	go func() {
		out, code := capture(t, func() int {
			return Job(d, JobOptions{Name: "check", Argv: []string{"sh", "-c", `printf %s "$SKEIN_JOB" > "` + filepath.ToSlash(told) + `"; exit 3`}})
		})
		done <- ended{out, code}
	}()
	select {
	case <-time.After(20 * time.Second):
		_ = h.Release() // lets the run that waits behind it end
		<-done
		t.Fatal("the run waited behind the slot of the run it is inside")
	case got := <-done:
		if got.code != 3 || !strings.Contains(got.out, `add own = ["Bash(npm run verify)"] to [jobs.check] in machine.toml`) {
			t.Errorf("exit %d, said:\n%s", got.code, got.out)
		}
	}
	if b, err := os.ReadFile(told); err != nil || string(b) != mark {
		t.Errorf("its command was told slot %q (%v), want %q", b, err, mark)
	}
	if st, err := jobs.Read(dir, 1); err != nil || len(st.Holders) != 1 || st.Holders[0].Command != "npm run verify" {
		t.Errorf("the slot after it: %+v, %v", st, err)
	}
}
