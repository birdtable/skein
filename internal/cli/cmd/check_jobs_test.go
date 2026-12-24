package cmd

import (
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// check lists, per job, the example lines each rule catches among those
// the jobs name in machine.toml, and warns of a rule that catches more
// than one and of a gate no job catches, which leaves the check green.
//
// What it costs when this fails: Bash(npm run gates*) holds the heavy slot
// for gates:fast again, as on 26 Oct, and nothing a person runs shows it.
func TestCheckSaysWhatEachJobCatches(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("LOCALAPPDATA", isolate.TempDir(t)) // where Windows has them
	writeMachine(t, "[jobs.heavy-test]\nslots = 1\ncommands = [\"Bash(npm run gates*)\"]\n"+
		"examples = [\"npm run gates\", \"npm run gates:fast\", \"npm run test:e2e\"]\n")
	out, code := capture(t, func() int { return Check(teams) })
	if code != 0 {
		t.Fatalf("exit %d: a listing is said, never a refusal\n%s", code, out)
	}
	says(t, "check", out,
		"jobs  heavy-test catches npm run gates, npm run gates:fast",
		"jobs.heavy-test: Bash(npm run gates*) catches 2 examples: npm run gates, npm run gates:fast",
		"npm run test:e2e looks like a gate, and no job catches it",
	)
}

// A machine whose jobs have no commands, or no examples, says nothing of
// what a job catches.
//
// What it costs when this fails: check prints job lines for a machine that
// declares no job commands or nothing to test them on.
func TestCheckSaysNoCatchWithoutCommandsOrExamples(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("LOCALAPPDATA", isolate.TempDir(t)) // where Windows has them
	for name, body := range map[string]string{
		"no machine file": "",
		"no commands":     "[jobs.heavy-test]\nslots = 1\nexamples = [\"npm run gates\"]\n",
		"no examples":     "[jobs.heavy-test]\nslots = 1\ncommands = [\"Bash(npm run gates*)\"]\n",
	} {
		writeMachine(t, body)
		out, code := capture(t, func() int { return Check(teams) })
		if code != 0 || strings.Contains(out, "catches") {
			t.Errorf("%s: exit %d\n%s", name, code, out)
		}
	}
}

// check and doctor name a line of a job's env table that skein job does not
// follow, and the file is still read.
//
// What it costs when this fails: a person sets a job's temp folder or cores,
// the run takes its own, and neither command says why.
func TestCheckAndDoctorNameAnIgnoredEnvName(t *testing.T) { //nolint:paralleltest // serial: newProject sets the environment
	p := newProject(t, "project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 2\n\n[agents]\nhub = { kind = \"lead\", repo = \"acme/hq\" }\n")
	vars, err := proc.TempEnv(isolate.TempDir(t))
	if err != nil {
		t.Fatal(err)
	}
	name, _, _ := strings.Cut(vars[len(vars)-1], "=") // not the first, which machine.toml refuses
	small, cores := strings.ToLower(name), strings.ToLower(spec.EnvCores)
	writeMachine(t, "[jobs.tests]\nslots = 1\nenv = { "+name+" = \"/x\", "+small+" = \"/x\", "+cores+" = \"64\" }\n")
	wants := []string{"jobs.tests.env: " + name + " is ignored", "jobs.tests.env: " + small + " is ignored", "jobs.tests.env: " + cores + " is ignored"}
	out, code := capture(t, func() int { return Check(p.file) })
	if code != 0 {
		t.Fatalf("check: exit %d: the line is said, never a refusal\n%s", code, out)
	}
	says(t, "check", out, wants...)
	said := strings.Join(ReadDoctor(t.Context(), time.Now, p.file).Warnings, "\n")
	for _, want := range wants {
		if !strings.Contains(said, want) {
			t.Errorf("doctor's warnings lack %q:\n%s", want, said)
		}
	}
}
