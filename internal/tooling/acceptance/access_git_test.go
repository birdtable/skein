package acceptance

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/birdtable/go-gitrun/gitenv/gittest"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// gitless is a machine whose roster, acme, is n builders in me/acme under a
// cap of n, so the plan starts all of them, with git's config a home of the
// test's own: github.com goes to remote, a URL base the case picks. It is
// the machine and its run.
func gitless(t *testing.T, remote string, n int) (map[string]string, func(args ...string) clitest.Result) {
	t.Helper()
	dir, env, run := fleetMachine(t)
	home := t.TempDir()
	env["HOME"] = home
	gittest.Rewrite(t, home, remote, "https://github.com/")
	if r := run("fleet", "init", "--name", "acme", "--repo", "me/acme", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	for i := 2; i <= n; i++ {
		if name := fmt.Sprintf("builder-%d", i); run("agent", "add", name, "--kind", "builder", "--apply").Code != 0 {
			t.Fatalf("add %s failed", name)
		}
	}
	roster := filepath.Join(dir, "skein.toml")
	b, err := os.ReadFile(roster)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(roster, regexp.MustCompile(`(?m)^cap\s*=.*$`).ReplaceAll(b, []byte(fmt.Sprintf("cap = %d", n))), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := run("fleet", "init", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	return env, run
}

// flat is s with its runs of space, line breaks among them, as one space:
// a long line folded at the terminal's width reads as the one line it is.
func flat(s string) string { return strings.Join(strings.Fields(s), " ") }

// lineFrom is the plan's finding line in out: from "git: <repo>:" to the
// end of its line, "" when there is none.
func lineFrom(out, repo string) string {
	i := strings.Index(out, "git: "+repo+":")
	if i < 0 {
		return ""
	}
	line, _, _ := strings.Cut(out[i:], "\n")
	return strings.TrimSpace(line)
}

// #571, through the binary: a roster repo the machine's git login
// does not reach is one finding, whatever the count of agents in it. doctor
// prints it once, naming the repo and where the login is set, and whom it
// holds back, and ends not ready; up --apply ends with the same code,
// printing that same line once and pointing each start to it, and
// clones nothing. The control: with the repo there, doctor reads it reached and the
// plan would clone it, blocking nothing.
//
// What it costs when this fails: a hundred agents each print a finding for
// one missing login, or doctor and the start word it two ways and the
// operator mends the wrong thing.
func TestAGitLoginThatReachesNoRosterRepoIsOneFindingDoctorAndUpShare(t *testing.T) {
	t.Parallel()
	remote := t.TempDir() + "/"
	env, run := gitless(t, remote, 3)
	const finding = "me/acme: no access (ls-remote: "
	doctor := run("doctor")
	out := flat(doctor.Out())
	if n := strings.Count(out, finding); doctor.Code != ending.Code(ending.NotReady) || n != 1 {
		t.Fatalf("doctor: exit %d, want %d, with %d findings for me/acme, want 1:\n%s", doctor.Code, ending.Code(ending.NotReady), n, doctor.Out())
	}
	for _, want := range []string{"where it's set: no git credential helper is set for github.com", "blocks: every agent of acme (3)"} {
		if !strings.Contains(out, want) {
			t.Errorf("doctor does not say %q:\n%s", want, doctor.Out())
		}
	}

	up := run("fleet", "start", "--apply")
	line := lineFrom(up.Out(), "me/acme")
	if up.Code != doctor.Code || line == "" || strings.Count(up.Out(), finding) != 1 || !strings.Contains(flat(up.Out()), "3 blocked") || strings.Count(up.Out(), "see git: me/acme") != 3 {
		t.Fatalf("up: exit %d, doctor's %d, the finding %q, want it once with 3 blocked:\n%s", up.Code, doctor.Code, line, up.Out())
	}
	if !strings.Contains(out, flat(strings.TrimPrefix(line, "git: "))) {
		t.Errorf("up refuses with %q, which doctor does not print:\n%s", line, doctor.Out())
	}
	agents, _ := os.ReadDir(filepath.Join(env["XDG_DATA_HOME"], "skein", "acme", "agents"))
	if len(agents) != 0 {
		t.Errorf("up made %d agents' folders with the login missing", len(agents))
	}

	gittest.InitBare(t, filepath.Join(remote, "me", "acme"))
	doctor = run("doctor")
	if out := flat(doctor.Out()); strings.Contains(out, "me/acme: no access") || !strings.Contains(out, "1 of 1 roster repos reached") {
		t.Errorf("doctor with the repo there:\n%s", doctor.Out())
	}
	// Asked on a machine where nothing was started: the Engine looks after acme
	// from its start on, and may have cloned the repo before the plan is read.
	_, fresh := gitless(t, remote, 3)
	if plan := flat(fresh("fleet", "start", "--dry-run").Out()); strings.Contains(plan, "blocked") || !strings.Contains(plan, "would clone me/acme") {
		t.Errorf("the plan with the repo there:\n%s", plan)
	}
}

// A remote git could not ask is a login not read: one finding that says so,
// blocks every start as a missing one does and ends doctor not ready, never a
// repo read as reached (R5, R9).
//
// What it costs when this fails: a remote that does not answer reads as
// reached, and every clone waits on it.
func TestAGitRemoteThatCannotBeAskedIsALoginNotRead(t *testing.T) {
	t.Parallel()
	_, run := gitless(t, "http://127.0.0.1:1/", 3)
	const finding = "me/acme: access not read (ls-remote: "
	doctor := run("doctor")
	if n := strings.Count(flat(doctor.Out()), finding); doctor.Code != ending.Code(ending.NotReady) || n != 1 {
		t.Fatalf("doctor: exit %d, with %d unread findings for me/acme, want 1:\n%s", doctor.Code, n, doctor.Out())
	}
	if up := run("fleet", "start", "--apply"); up.Code != doctor.Code || strings.Count(up.Out(), finding) != 1 {
		t.Errorf("up: exit %d, doctor's %d:\n%s", up.Code, doctor.Code, up.Out())
	}
}

// Through the binary: with no git login for the one repo of
// ten agents, plan prints the finding once, in doctor's words, and each of
// the ten blocked starts points to it by its id; a start of one of them
// refuses with that same line. The drive: a plan that prints the finding on
// every start's line counts ten, not one.
//
// What it costs when this fails: a hundred agents print the finding a
// hundred times, or the start refuses in words doctor does not print.
func TestPlanPrintsAMissingLoginOnceAndTenStartsReferToIt(t *testing.T) {
	t.Parallel()
	_, run := gitless(t, isolate.TempDir(t)+"/", 10)
	const finding = "me/acme: no access (ls-remote: "
	doctor := flat(run("doctor").Out())
	p := run("fleet", "start", "-n")
	line := lineFrom(p.Out(), "me/acme")
	if n := strings.Count(p.Out(), finding); line == "" || n != 1 || !strings.Contains(flat(p.Out()), "10 blocked") {
		t.Fatalf("plan: the finding %d times, want once with 10 blocked:\n%s", n, p.Out())
	}
	if n := strings.Count(p.Out(), "see git: me/acme"); n != 10 {
		t.Errorf("plan: %d starts point to the finding, want 10:\n%s", n, p.Out())
	}
	if !strings.Contains(doctor, flat(strings.TrimPrefix(line, "git: "))) {
		t.Errorf("plan prints %q, which doctor does not:\n%s", line, doctor)
	}
	start := run("agent", "start", "builder-7", "--apply")
	if start.Code != ending.Code(ending.NotReady) || !strings.Contains(flat(start.Out()), flat(line)) {
		t.Errorf("start: exit %d, want %d, refusing with the plan's line %q:\n%s", start.Code, ending.Code(ending.NotReady), line, start.Out())
	}
}
