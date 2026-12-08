package acceptance

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// jobCatchRoster is two builders on two repos: me/app, whose main clone the
// case makes, and me/site, which has none.
const jobCatchRoster = `project  = "tidy"
skein    = "0.1"
launcher = "tmux"
cap      = 2

[agents]
builder   = { kind = "builder", repo = "me/app" }
builder-2 = { kind = "builder", repo = "me/site" }
`

// jobCatchMachine is two jobs whose globs overlap on gates:e2e, one of them
// with an except.
const jobCatchMachine = `[jobs.heavy-test]
slots = 1
commands = ["Bash(npm run gates*)"]
except = ["Bash(npm run gates:lint)"]

[jobs.check]
slots = 2
commands = ["Bash(make verify*)", "Bash(npm run gates:e2e)"]
`

// #909, G-537, R9. Through the binary: check and doctor list, per job, the
// package.json scripts and Makefile targets its commands catch and its
// except leaves out, read at the commit origin's default branch names in
// the repo's main clone, never its working tree, which here is dirty with
// a script the branch does not hold. A glob that catches more than one
// script and a script two jobs take are warnings, a repo with no clone yet
// is said unread while the jobs still hold by their globs, and check still
// ends 0.
//
// What it costs when this fails: a steward reads what a half-edited tree
// declares, not what an agent's worktree runs, or finds a gates glob's
// overlap only once light runs have held the slot (#433).
func TestCheckAndDoctorListWhatEachJobsGlobsCatchAtTheRef(t *testing.T) {
	t.Parallel()
	dir, env, run := grown(t)
	write := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	gitEnv := append(testkit.Clean(os.Environ()), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@example.com", "GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@example.com")
	git := func(in string, args ...string) {
		t.Helper()
		c := exec.CommandContext(t.Context(), "git", args...) //nolint:gosec // the case's own git arguments, in its temp folders
		c.Dir, c.Env = in, gitEnv
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	mustLook(t, "git")

	write(filepath.Join(dir, "skein.toml"), jobCatchRoster)
	write(filepath.Join(env["XDG_CONFIG_HOME"], "skein", "machine.toml"), string(enginetest.Machine(jobCatchMachine)))

	// me/app's origin holds three scripts and a target; its main clone's tree adds one
	root := t.TempDir()
	seed, origin := filepath.Join(root, "seed"), filepath.Join(root, "app.git")
	git(root, "init", "-q", "--bare", "-b", "main", origin)
	git(root, "clone", "-q", origin, seed)
	write(filepath.Join(seed, "package.json"), `{"scripts": {"gates:lint": "eslint .", "gates:e2e": "playwright test", "gates:unit": "vitest run", "test": "vitest"}}`+"\n")
	write(filepath.Join(seed, "Makefile"), "verify:\n\tgo test ./...\n")
	git(seed, "add", "-A")
	git(seed, "commit", "-q", "-m", "scripts")
	git(seed, "push", "-q", "origin", "main")
	clone := filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "repos", "me", "app")
	if err := os.MkdirAll(filepath.Dir(clone), 0o750); err != nil {
		t.Fatal(err)
	}
	git(root, "clone", "-q", origin, clone)
	write(filepath.Join(clone, "package.json"), `{"scripts": {"gates:lint": "eslint .", "gates:e2e": "playwright test", "gates:unit": "vitest run", "gates:dirty": "half done", "test": "vitest"}}`+"\n")

	listed := []string{
		"jobs  check catches me/app: npm run gates:e2e, make verify",
		"jobs  heavy-test catches me/app: npm run gates:e2e, npm run gates:unit",
	}
	warned := []string{
		"jobs.heavy-test: Bash(npm run gates*) catches 2 scripts of me/app: npm run gates:e2e, npm run gates:unit",
		"me/app's npm run gates:e2e is caught by jobs check and heavy-test; a run of it waits for heavy-test",
		"jobs: me/site's scripts can't be read at its default branch",
		"the jobs still hold by their globs",
	}
	r := run("check")
	if r.Code != 0 {
		t.Errorf("check with overlapping globs and an unread repo: exit %d, want 0 (warnings only):\n%s", r.Code, r.Out())
	}
	for _, want := range append(listed, warned...) {
		if !strings.Contains(r.Out(), want) {
			t.Errorf("check does not say %q:\n%s", want, r.Out())
		}
	}
	if strings.Contains(r.Out(), "gates:dirty") {
		t.Errorf("check read the main clone's working tree, not origin's default branch:\n%s", r.Out())
	}

	d := clitest.RunIn(t, dir, env, "doctor")
	for _, want := range append(listed, warned[1]) {
		if !strings.Contains(d.Out(), want) {
			t.Errorf("doctor does not say %q:\n%s", want, d.Out())
		}
	}
	if strings.Contains(d.Out(), "gates:dirty") {
		t.Errorf("doctor read the main clone's working tree:\n%s", d.Out())
	}
}
