package roster

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A [jobs.<name>] takes an except list of patterns, read as they are
// written; one on a job with no commands leaves out of nothing and is
// refused, naming the job, and a misspelt key is not read as it.
func TestAJobsExceptKeyReadsAndChecks(t *testing.T) {
	t.Parallel()
	p := filepath.Join(isolate.TempDir(t), "machine.toml")
	body := "[jobs.heavy-test]\nslots = 1\ncommands = [\"Bash(npm run gates*)\"]\nexcept = [\"Bash(npm run gates:fast*)\"]\n"
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := readMachine(p)
	if j := c.Jobs["heavy-test"]; err != nil || len(j.Except) != 1 || j.Except[0] != "Bash(npm run gates:fast*)" {
		t.Fatalf("except was not read: %+v %v", c.Jobs, err)
	}
	for body, want := range map[string]string{
		"[jobs.t]\nslots = 1\nexcept = [\"Bash(x*)\"]\n": "jobs.t: except leaves out of commands, and the job has none",
		"[jobs.t]\nslots = 1\nstall_after = \"soon\"\n":  "jobs.t.stall_after \"soon\" is not a time like 30m",
		"[jobs.t]\nslots = 1\nstall_after = \"-5m\"\n":   "jobs.t.stall_after \"-5m\" is not a time like 30m",
	} {
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := readMachine(p); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want %q", body, err, want)
		}
	}
}

// A [jobs.<name>] takes an examples list, the command lines check and
// doctor test its rules on, read as written; a blank or multi-line one is
// no line a person types and is refused, naming the job.
func TestAJobsExamplesKeyReadsAndChecks(t *testing.T) {
	t.Parallel()
	c, err := parseMachine("machine.toml", []byte("[jobs.heavy-test]\nslots = 1\nexamples = [\"npm run gates\", \"make race\"]\n"))
	if j := c.Jobs["heavy-test"]; err != nil || len(j.Examples) != 2 || j.Examples[1] != "make race" {
		t.Fatalf("examples were not read: %+v %v", c.Jobs, err)
	}
	for body, want := range map[string]string{
		"[jobs.t]\nslots = 1\nexamples = [\"  \"]\n":              `jobs.t.examples: "  " is not one command line`,
		"[jobs.t]\nslots = 1\nexamples = [\"make a\\nmake b\"]\n": `jobs.t.examples: "make a\nmake b" is not one command line`,
	} {
		if _, err := parseMachine("machine.toml", []byte(body)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want %q", body, err, want)
		}
	}
}

// A [jobs.<name>] takes a memory size, what a run of it needs free, and
// refuses one that is no size, naming the key.
//
// What it costs when this fails: a mistyped size is read as none, and heavy
// runs start on a machine with no memory left.
func TestAJobsMemoryIsASize(t *testing.T) {
	t.Parallel()
	c, err := parseMachine("machine.toml", []byte("[jobs.t]\nslots = 1\nmemory = \"5G\"\n"))
	if err != nil || c.Jobs["t"].Memory != "5G" {
		t.Fatalf("memory was not read: %+v %v", c.Jobs, err)
	}
	if _, err := parseMachine("machine.toml", []byte("[jobs.t]\nslots = 1\nmemory = \"lots\"\n")); err == nil || !strings.Contains(err.Error(), `jobs.t.memory "lots" is not a size like 5G`) {
		t.Errorf("a size that is none: %v", err)
	}
}

// A [jobs] commands or except entry that is no Bash(...) rule matches
// nothing, so a slot the person meant to hold is left free: machine.toml
// refuses it, naming the entry and the rule it likely meant.
func TestAJobPatternThatIsNoBashRuleIsRefused(t *testing.T) {
	t.Parallel()
	for body, want := range map[string]string{
		"[jobs.t]\nslots = 1\ncommands = [\"make race*\"]\n":                         `jobs.t.commands: "make race*" is not a Bash(...) rule, so it matches nothing. Did you mean "Bash(make race*)"?`,
		"[jobs.t]\nslots = 1\ncommands = [\"bash(make race*)\"]\n":                   `jobs.t.commands: "bash(make race*)" is not a Bash(...) rule, so it matches nothing. Did you mean "Bash(make race*)"?`,
		"[jobs.t]\nslots = 1\ncommands = [\"Bash(x*)\"]\nexcept = [\"Bash(x:y*\"]\n": `jobs.t.except: "Bash(x:y*" is not a Bash(...) rule, so it matches nothing. Did you mean "Bash(x:y*)"?`,
		"[jobs.t]\nslots = 1\ncommands = [\"Bash()\"]\n":                             `jobs.t.commands: "Bash()" holds no command, so it matches nothing`,
	} {
		if _, err := parseMachine("machine.toml", []byte(body)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want %q", body, err, want)
		}
	}
	if _, err := parseMachine("machine.toml", []byte("[jobs.t]\nslots = 1\ncommands = [\"Bash(make race*)\", \"Bash(npm run gates:*)\"]\nexcept = [\"Bash(npm run gates:fast)\"]\n")); err != nil {
		t.Errorf("Bash rules are what a job takes: %v", err)
	}
}

// A [pools.<name>] gives its jobs one set of slots and one queue:
// each pooled job reads the pool's slots and its name as its queue, and a
// job outside a pool keeps its own. A pool of no slots or no jobs, one
// naming a job machine.toml lacks, a job in two pools, a pooled job that
// sets its own slots, and a pool named for a job outside it are refused.
//
// What it costs when this fails: check and heavy-test each take a slot of
// their own, and two heavy runs share a box built for one, as 3 Dec's did.
func TestAPoolSharesItsSlotsAmongItsJobs(t *testing.T) {
	t.Parallel()
	c, err := parseMachine("machine.toml", []byte(`
[jobs.check]
[jobs.heavy-test]
commands = ["Bash(npm test*)"]
[jobs.build]
slots = 3
[pools.heavy]
slots = 2
jobs = ["check", "heavy-test"]
`))
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"check", "heavy-test"} {
		if j := c.Jobs[n]; j.Pool != "heavy" || j.Slots != 2 || j.Queue(n) != "heavy" {
			t.Errorf("%s: %+v queue %s", n, j, j.Queue(n))
		}
	}
	if j := c.Jobs["build"]; j.Pool != "" || j.Slots != 3 || j.Queue("build") != "build" {
		t.Errorf("build: %+v", j)
	}
	for bad, want := range map[string]string{
		"[jobs.a]\n[pools.p]\nslots = 0\njobs = [\"a\"]\n":                                       "pools.p",
		"[jobs.a]\nslots = 1\n[pools.p]\nslots = 1\n":                                            "pools.p",
		"[jobs.a]\n[pools.p]\nslots = 1\njobs = [\"a\", \"b\"]\n":                                "b",
		"[jobs.a]\n[pools.p]\nslots = 1\njobs = [\"a\"]\n[pools.q]\nslots = 1\njobs = [\"a\"]\n": "jobs.a",
		"[jobs.a]\nslots = 1\n[pools.p]\nslots = 1\njobs = [\"a\"]\n":                            "jobs.a: slots is set",
		"[jobs.a]\n[jobs.b]\nslots = 1\n[pools.b]\nslots = 1\njobs = [\"a\"]\n":                  "pools.b",
	} {
		if _, err := parseMachine("machine.toml", []byte(bad)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want %q", bad, err, want)
		}
	}
}

// A job's cores key is read, a negative one refused, and slots x cores must
// stay under the machine's cores less JobCoreReserve: a pool's jobs share
// its slots, so the pool counts once, at its largest job's cores.
//
// What it costs when this fails: the slots can all run at once on more
// cores than the machine has, the load passes 60 on 15 cores, and the
// Engine's hooks miss their answer (a load of 60 on 15 cores).
func TestAJobsCoresAreReadAndHeldUnderTheMachinesCores(t *testing.T) {
	t.Parallel()
	c, err := parseMachine("machine.toml", []byte("[jobs.tests]\nslots = 3\ncores = 4\n[jobs.lint]\nslots = 2\ncores = 1\n"))
	if err != nil || c.Jobs["tests"].Cores != 4 {
		t.Fatalf("cores was not read: %+v %v", c.Jobs, err)
	}
	if n := c.JobCores(); n != 14 {
		t.Errorf("3 x 4 and 2 x 1 come to %d, not 14", n)
	}
	if errs := c.CoreErrors(16); len(errs) != 0 {
		t.Errorf("14 cores fit 16 less the reserve: %v", errs)
	}
	errs := c.CoreErrors(15)
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), "come to 14, past this machine's 15 cores less a reserve of 2 (13)") {
		t.Errorf("14 cores on 15: %v", errs)
	}
	hub, err := parseMachine("machine.toml", []byte("[jobs.tests]\nslots = 2\ncores = 2\n[jobs.lint]\nslots = 2\ncores = 2\n[jobs.build]\nslots = 2\ncores = 2\n"))
	if err != nil || hub.JobCores() != 12 || len(hub.CoreErrors(15)) != 0 {
		t.Errorf("tests 2x2, lint 2x2, build 2x2 on 15 cores: %d, %v, %v", hub.JobCores(), hub.CoreErrors(15), err)
	}
	p, err := parseMachine("machine.toml", []byte("[pools.p]\nslots = 2\njobs = [\"a\", \"b\"]\n[jobs.a]\ncores = 3\n[jobs.b]\ncores = 5\n"))
	if err != nil || p.JobCores() != 10 {
		t.Errorf("a pool counts once at its largest job: %d, %v", p.JobCores(), err)
	}
	if _, err := parseMachine("machine.toml", []byte("[jobs.t]\nslots = 1\ncores = -1\n")); err == nil || !strings.Contains(err.Error(), "jobs.t: cores is -1") {
		t.Errorf("a negative cores: %v", err)
	}
}
