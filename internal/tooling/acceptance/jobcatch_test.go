package acceptance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// jobCatchRoster is two builders on two repos, neither of which has a
// main clone: what a job catches is read from machine.toml alone.
const jobCatchRoster = `project  = "tidy"
skein    = "0.1"
launcher = "tmux"
cap      = 2

[agents]
builder   = { kind = "builder", repo = "me/app" }
builder-2 = { kind = "builder", repo = "me/site" }
`

// jobCatchMachine is two jobs whose globs overlap on gates:e2e, one of them
// with an except, and the lines they are tested on.
const jobCatchMachine = `[jobs.heavy-test]
slots = 1
commands = ["Bash(npm run gates*)"]
except = ["Bash(npm run gates:lint)"]
examples = ["npm run gates:lint", "npm run gates:e2e", "npm run gates:unit", "npm run test"]

[jobs.check]
slots = 2
commands = ["Bash(make verify*)", "Bash(npm run gates:e2e)"]
examples = ["make verify", "npm run gates:e2e"]
`

// R9. Through the binary: check and doctor list, per job, the example
// lines machine.toml names that its commands catch and its except leaves
// out. A glob that catches more than one example and an example two jobs
// take are warnings, and check still ends 0. No repo is read for them.
//
// What it costs when this fails: a gates glob's overlap is found only once
// light runs have held the slot (#433).
func TestCheckAndDoctorListWhatEachJobsGlobsCatchAmongItsExamples(t *testing.T) {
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
	write(filepath.Join(dir, "skein.toml"), jobCatchRoster)
	write(filepath.Join(env["XDG_CONFIG_HOME"], "skein", "machine.toml"), string(enginetest.Machine(jobCatchMachine)))

	listed := []string{
		"jobs  check catches make verify, npm run gates:e2e",
		"jobs  heavy-test catches npm run gates:e2e, npm run gates:unit",
	}
	warned := []string{
		"jobs.heavy-test: Bash(npm run gates*) catches 2 examples: npm run gates:e2e, npm run gates:unit",
		"npm run gates:e2e is caught by jobs check and heavy-test; a run of it waits for heavy-test",
	}
	r := run("fleet", "check")
	if r.Code != 0 {
		t.Errorf("check with overlapping globs: exit %d, want 0 (warnings only):\n%s", r.Code, r.Out())
	}
	for _, want := range append(listed, warned...) {
		if !strings.Contains(r.Out(), want) {
			t.Errorf("check does not say %q:\n%s", want, r.Out())
		}
	}
	if strings.Contains(r.Out(), "can't be read") {
		t.Errorf("check tried to read a repo for the jobs:\n%s", r.Out())
	}

	d := clitest.RunIn(t, dir, env, "doctor")
	for _, want := range append(listed, warned[1]) {
		if !strings.Contains(d.Out(), want) {
			t.Errorf("doctor does not say %q:\n%s", want, d.Out())
		}
	}
}
