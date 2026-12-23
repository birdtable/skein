package acceptance

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// asCaller is env with the caller named: an agent's session, or with no agent a
// person's terminal.
func asCaller(env map[string]string, agent string) map[string]string {
	out := map[string]string{}
	for k, v := range env {
		out[k] = v
	}
	delete(out, "SKEIN_PROJECT")
	delete(out, "SKEIN_AGENT")
	if agent != "" {
		out["SKEIN_PROJECT"], out["SKEIN_AGENT"] = "acme", agent
	}
	return out
}

// heavyTestMachine is grown's confined machine, a home of the test's own, whose
// machine.toml declares the heavy-test job with one slot. The slot's lock lives
// in that home, so cases that call it never share one.
func heavyTestMachine(t *testing.T) map[string]string {
	t.Helper()
	_, env, _ := grown(t)
	mt := filepath.Join(env["XDG_CONFIG_HOME"], "skein", "machine.toml")
	_ = os.MkdirAll(filepath.Dir(mt), 0o700)
	_ = os.WriteFile(mt, enginetest.Machine("[jobs.heavy-test]\nslots = 1\ncommands = [\"Bash(npm test *)\"]\n"), 0o600)
	return env
}

// holdRun starts a run of heavy-test as agent, and waits until its command
// runs, holding the slot.
func holdRun(t *testing.T, env map[string]string, agent string) *clitest.Process {
	t.Helper()
	ready := filepath.Join(t.TempDir(), "ready")
	p := clitest.Start(t, t.TempDir(), asCaller(env, agent), "job", "heavy-test", "--", "sh", "-c", "echo up > "+ready+"; exec sleep 60")
	for i := 0; i < 500 && !fileHas(ready); i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if !fileHas(ready) {
		t.Fatalf("%s's run did not start:\n%s", agent, p.Out())
	}
	// The command writes ready as it starts, and skein job records the run's tree in the slot
	// a moment after: a stop or a listing before that finds no tree. Wait for the tree itself.
	deadline := time.Now().Add(time.Minute)
	for time.Now().Before(deadline) {
		if heldTree(t, env) != "" {
			return p
		}
		time.Sleep(20 * time.Millisecond) //nolint:forbidigo // sleep-polls: the slot file of a real child run, which signals nothing
	}
	t.Fatalf("%s's run holds the slot with no tree recorded after a minute:\n%s", agent, p.Out())
	return p
}

// heldTree is the tree id skein job --json lists for heavy-test's first holder, "" while the
// slot is free or the tree is not recorded yet.
func heldTree(t *testing.T, env map[string]string) string {
	t.Helper()
	r := clitest.RunIn(t, isolate.TempDir(t), asCaller(env, ""), "job", "--json")
	var got struct {
		Jobs map[string]struct{ Holders []struct{ Tree string } }
	}
	if r.Code != 0 || json.Unmarshal([]byte(r.Stdout), &got) != nil || len(got.Jobs["heavy-test"].Holders) != 1 {
		return ""
	}
	return got.Jobs["heavy-test"].Holders[0].Tree
}

// Through the binary: skein job stop from an agent's session
// refuses a neighbour's run, naming whose it is, and the run goes on; the
// same agent's own stop ends its run and says which. From a terminal it
// stops the run, whoever's it is. A --dry-run of either names the run and
// stops nothing. A session id is refused as a usage error.
//
// What it costs when this fails: an agent ends a neighbour's gate, as the
// 25 Oct pattern kills did, or a dry run stops a run (R1).
func TestJobStopEndsAnAgentsOwnRunAndAPersonsAnyAfterThePlan(t *testing.T) {
	t.Parallel()
	env := heavyTestMachine(t)
	stop := func(agent string, args ...string) clitest.Result {
		t.Helper()
		return clitest.RunIn(t, t.TempDir(), asCaller(env, agent), append([]string{"job", "stop"}, args...)...)
	}
	held := func() bool {
		r := clitest.RunIn(t, t.TempDir(), asCaller(env, ""), "job")
		return strings.Contains(r.Stdout, "0 of 1 slots free")
	}

	run := holdRun(t, env, "builder-3")
	if r := stop("builder-2", "heavy-test", "--apply"); r.Code != ending.Code(ending.Refused) || !strings.Contains(r.Out(), "slot 0 is acme/builder-3's") || strings.Contains(r.Out(), "stopped heavy-test") {
		t.Fatalf("builder-2 stopping builder-3's run: exit %d:\n%s", r.Code, r.Out())
	}
	if !held() {
		t.Fatal("the neighbour's run was ended")
	}
	if r := stop("builder-3", "heavy-test", "--dry-run"); r.Code != 0 || !strings.Contains(r.Out(), "would stop heavy-test slot 0") || !held() {
		t.Fatalf("builder-3's dry run: exit %d, the run held %t:\n%s", r.Code, held(), r.Out())
	}
	if r := stop("builder-3", "heavy-test", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "stopped heavy-test slot 0: acme/builder-3's sh -c") {
		t.Fatalf("builder-3 stopping its own run: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run.Wait(); r.Code == 0 {
		t.Errorf("the stopped run exited 0:\n%s", r.Out())
	}
	if held() {
		t.Error("the slot is held after the stop")
	}

	run = holdRun(t, env, "builder-3")
	if r := stop("", "--dry-run"); r.Code != 0 || !strings.Contains(r.Out(), "would stop heavy-test slot 0: acme/builder-3's") {
		t.Fatalf("a person's plan: exit %d:\n%s", r.Code, r.Out())
	}
	if !held() {
		t.Fatal("the plan stopped the run")
	}
	if r := stop("", "heavy-test"); r.Code != 0 || !strings.Contains(r.Out(), "stopped heavy-test slot 0: acme/builder-3's") {
		t.Fatalf("a person's stop: exit %d:\n%s", r.Code, r.Out())
	}
	_ = run.Wait()
	if held() {
		t.Error("the slot is held after a person's stop")
	}

	if r := stop("builder-2", "0f1e2d3c-4b5a-4968-8776-655443322110", "--apply"); r.Code != ending.Code(ending.Usage) || !strings.Contains(r.Out(), "a job is not a session") {
		t.Errorf("a session id: exit %d:\n%s", r.Code, r.Out())
	}
}

// Through the binary: skein job and skein job --json
// show each running job's agent, pid, tree and start, the tree the one
// skein job stop ends, so nobody reaches for ps and a pattern.
//
// What it costs when this fails: an agent that wants its run's process
// greps ps for it, and ends what else matches, as the 25 Oct pattern kills did.
func TestJobListsEachRunsAgentPidTreeAndStart(t *testing.T) {
	t.Parallel()
	env := heavyTestMachine(t)
	run := holdRun(t, env, "builder-3")
	defer func() {
		_ = clitest.RunIn(t, t.TempDir(), asCaller(env, "builder-3"), "job", "stop", "heavy-test", "--apply")
		_ = run.Wait()
	}()

	r := clitest.RunIn(t, t.TempDir(), asCaller(env, ""), "job", "--json")
	var got struct {
		Jobs map[string]struct {
			Holders []struct {
				Agent string
				PID   int
				Tree  string
				Since time.Time
			}
		}
	}
	if r.Code != 0 || json.Unmarshal([]byte(r.Stdout), &got) != nil || len(got.Jobs["heavy-test"].Holders) != 1 {
		t.Fatalf("skein job --json: exit %d:\n%s", r.Code, r.Out())
	}
	h := got.Jobs["heavy-test"].Holders[0]
	if h.Agent != "builder-3" || h.PID <= 0 || h.Tree == "" || h.Since.IsZero() {
		t.Errorf("the run as --json lists it: %+v", h)
	}

	r = clitest.RunIn(t, t.TempDir(), asCaller(env, ""), "job")
	want := fmt.Sprintf("pid %d, tree %s", h.PID, h.Tree)
	if line := lineWith(r.Stdout, "acme/builder-3"); r.Code != 0 || !strings.Contains(line, want) || !strings.Contains(line, "since ") {
		t.Errorf("skein job's line for the run names no %q and start: exit %d:\n%s", want, r.Code, r.Out())
	}
}

// lineWith is the first line of s holding sub, "" for none.
func lineWith(s, sub string) string {
	for _, l := range strings.Split(s, "\n") {
		if strings.Contains(l, sub) {
			return l
		}
	}
	return ""
}
