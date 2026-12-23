package jobs

import (
	"testing"

	"github.com/birdtable/skein/internal/domain/roster"
)

// A run proves a tier only as one simple command a pattern of the tier
// matches, as an agent types it or as sh -c carries it. A chain, a command no
// tier names and a job with no proves prove nothing; two tiers that match
// give the first by name.
//
// What it costs when this fails: a chain that cds elsewhere, or runs a second
// command, is recorded as a proof of the tree it started on, and a later push
// skips its check on that word.
func TestARunProvesATierOnlyAsOneCommandItsPatternsName(t *testing.T) {
	t.Parallel()
	j := roster.Job{Slots: 1, Proves: map[string][]string{
		"stop": {"Bash(npm run gates -- --tier=stop*)"},
		"fast": {"Bash(npm run gates:fast*)", "Bash(npm run gates -- --fast*)"},
		"any":  {"Bash(npm run gates -- --fast)"},
	}}
	for _, c := range []struct {
		argv []string
		tier string
	}{
		{[]string{"npm", "run", "gates", "--", "--tier=stop"}, "stop"},
		{[]string{"sh", "-c", "npm run gates:fast"}, "fast"},
		{[]string{"npm", "run", "gates", "--", "--fast"}, "any"},
		{[]string{"sh", "-c", "npm run gates -- --tier=stop && npm run gates:fast"}, ""},
		{[]string{"sh", "-c", "cd ../other && npm run gates -- --tier=stop"}, ""},
		{[]string{"npm", "test"}, ""},
	} {
		if tier := Proves(j, c.argv); tier != c.tier {
			t.Errorf("%q proves %q, want %q", c.argv, tier, c.tier)
		}
	}
	if tier := Proves(roster.Job{Slots: 1}, []string{"npm", "run", "gates", "--", "--tier=stop"}); tier != "" {
		t.Errorf("a job with no proves proved %q", tier)
	}
}

// A command that proves a tier is never a quick run, whatever its job's
// quick rules: a quick run takes no slot and keeps no run, so it would
// prove nothing and run again on a proven tree.
//
// What it costs when this fails: a go test a job names as a tier's proof
// runs free of the job history, and every push of its tree runs it again.
func TestAProvingCommandIsNeverQuick(t *testing.T) {
	t.Parallel()
	j := roster.Job{Slots: 1, Quick: []string{"Bash(go test *)"}, Proves: map[string][]string{"unit": {"Bash(go test ./internal/a)"}}}
	if Quick(j, []string{"go", "test", "./internal/a"}) {
		t.Error("a proving go test ran as a quick run")
	}
	if !Quick(j, []string{"go", "test", "./internal/b"}) {
		t.Error("a go test that proves nothing was not quick")
	}
}

// skein job runs only a job machine.toml names, and only with a command: an
// unknown name is refused naming the jobs there are, and a run with no
// command says to give it after --.
//
// What it costs when this fails: a misspelt job name runs nothing and says
// nothing useful, or an empty command takes a slot.
func TestARunNamesAKnownJobAndACommand(t *testing.T) {
	t.Parallel()
	all := map[string]roster.Job{"tests": {Slots: 2}, "heavy-test": {Slots: 1}}
	if j, err := Named(all, "tests", []string{"go", "test"}); err != nil || j.Slots != 2 {
		t.Errorf("a known job: %+v %v", j, err)
	}
	if _, err := Named(all, "test", []string{"go", "test"}); err == nil || err.Error() != "machine.toml has no [jobs.test]; it has heavy-test, tests" {
		t.Errorf("an unknown job: %v", err)
	}
	if _, err := Named(nil, "test", []string{"go"}); err == nil || err.Error() != "machine.toml has no [jobs.test]; it has none" {
		t.Errorf("no jobs: %v", err)
	}
	if _, err := Named(all, "tests", nil); err == nil || err.Error() != "give the command after --: skein job tests -- ./run-tests" {
		t.Errorf("no command: %v", err)
	}
}
