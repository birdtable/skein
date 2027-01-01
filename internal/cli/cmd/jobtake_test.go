package cmd

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/jobs"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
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
	t.Setenv("SKEIN_FLEET", "acme")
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
	if k := *l.Take; k.Job != "check" || strings.Contains(k.Command, fakeToken) || !strings.HasSuffix(k.Command, " true") || k.Start.IsZero() || k.End.Before(k.Start) || k.Unconfined == "" || !strings.Contains(out, k.Unconfined) {
		t.Errorf("take = %+v", k)
	}
	// how long is jobtake's to count, and its test sets both times: here it is
	// the machine's own speed
	if w := l.Take.WaitedS; w < 0 {
		t.Errorf("the line says a wait of %d s", w)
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

// skein job runs nothing where its command can't be read, detached or not,
// and says what to write instead; the same script in a file is run.
//
// What it costs when this fails: a heavy run in a script skein can't read
// takes a slot of another job, and nobody is told.
func TestAJobWhoseCommandCannotBeReadRunsNothing(t *testing.T) { //nolint:paralleltest // serial: jobHome sets the folders with t.Setenv
	jobHome(t, twoJobs)
	d := envDirs(t)
	dir := isolate.TempDir(t)
	ran := filepath.Join(dir, "ran")
	script := `echo yes > "` + filepath.ToSlash(ran) + `"` + "\nalias a=ls\n"
	for _, detach := range []bool{false, true} {
		out, code := capture(t, func() int {
			return Job(d, JobOptions{Name: "lint", Detach: detach, Argv: []string{"sh", "-c", script}})
		})
		if code != ending.Code(ending.Refused) || !strings.Contains(out, "can't be read") || !strings.Contains(out, "put the script in a file and run the file") {
			t.Errorf("detached %v: exit %d:\n%s", detach, code, out)
		}
		if _, err := os.Stat(ran); !os.IsNotExist(err) {
			t.Errorf("detached %v: the command ran: %v", detach, err)
		}
	}
	file := filepath.Join(dir, "script.sh")
	writeFile(t, file, script)
	out, code := capture(t, func() int { return Job(d, JobOptions{Name: "lint", Argv: []string{"sh", file}}) })
	if _, err := os.Stat(ran); code != 0 || err != nil {
		t.Errorf("the script in a file: exit %d, %v:\n%s", code, err, out)
	}
}

// A run that could not read what the jobs' last runs used says so once, and
// runs.
//
// What it costs when this fails: jobs stop waiting for memory and nobody is
// told why, or a job does not start because the Engine is slow.
func TestAJobSaysOnceThatItsMemoryWasNotRead(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineJobHistory
	jobHome(t, "[jobs.check]\nslots = 1\ncommands = [\"Bash(make check*)\"]\n")
	d := envDirs(t)
	run := func(kept *contract.Kept) string {
		t.Helper()
		swap(t, &EngineJobHistory, func(string) spec.JobHistory { return kept })
		out, code := capture(t, func() int { return Job(d, JobOptions{Name: "check", Argv: []string{"true"}}) })
		if code != 0 {
			t.Fatalf("exit %d:\n%s", code, out)
		}
		return out
	}
	const said = "skein: what the last runs used was not read"
	if out := run(&contract.Kept{Down: errors.New("skein is not up")}); strings.Count(out, said) != 1 || !strings.Contains(out, "machine.toml's sizes: skein is not up") {
		t.Errorf("an unread history was not said once:\n%s", out)
	}
	if out := run(&contract.Kept{}); strings.Contains(out, said) {
		t.Errorf("a history with no runs was said unread:\n%s", out)
	}
}
