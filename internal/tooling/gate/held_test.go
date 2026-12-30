package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit/fake"

	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/tooling/standin"
)

// program writes a program the test runs, through the fork lock.
func program(t *testing.T, dir, name, text string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	isolate.WriteProgram(t, p, []byte(text), 0o700)
	return p
}

// fakeSkein is a skein that answers job --json with a machine that declares
// the check and heavy-test jobs, and runs job <name> -- <command> after
// noting <name> in log, as skein job does once its slot is free.
func fakeSkein(t *testing.T, log string) string {
	t.Helper()
	// slashes: a recipe that names {{.SKEIN}} unquoted would lose a backslash
	return filepath.ToSlash(fake.From(standin.Program).Program(t, t.TempDir(), "skein", fake.Custom("skein", log)))
}

// Test 25: held runs a tier in the machine's check and heavy-test
// slots, through skein job, where machine.toml declares them, and tells the
// tier it holds them, so nothing inside wraps itself again; a caller that
// holds a slot already is not wrapped in it twice, and a machine with no
// skein runs the tier as it is.
//
// What it costs when this fails: a push to main and a verify run side by
// side past the machine's check slot, or a heavy member waits forever behind
// the slot its own caller holds.
func TestHeldTakesEachSlotOnceAndSaysSo(t *testing.T) {
	t.Parallel()
	p := newPlant(t, spec{tasks: "  slotted:\n    cmds: [{task: held, vars: {RUN: tiny, TAKE: check heavy}}]\n" +
		"  tiny:\n    cmds: ['echo held={{.SKEIN_CHECK_HELD}}{{.SKEIN_HEAVY_HELD}}']\n"})
	log := filepath.Join(t.TempDir(), "jobs.log")
	skein := fakeSkein(t, log)
	cases := []struct {
		name, skein string
		vars        []string
		jobs        string
	}{
		{"both slots", skein, nil, "check\nheavy-test\n"},
		{"a caller that holds the check slot", skein, []string{"SKEIN_CHECK_HELD=1"}, "heavy-test\n"},
		{"the control: no skein on the machine", filepath.Join(t.TempDir(), "none"), nil, ""},
	}
	for _, c := range cases {
		if err := os.RemoveAll(log); err != nil {
			t.Fatal(err)
		}
		out, code := p.run(t, pushEnv(c.skein), "slotted", c.vars...)
		if code != 0 || !strings.Contains(out, "held=11") {
			t.Errorf("%s: exit %d, want 0 and the tier told it holds both\n%s", c.name, code, out)
		}
		if got := textOf(t, log); got != c.jobs {
			t.Errorf("%s: skein job ran %q, want %q", c.name, got, c.jobs)
		}
	}
}

// Test 26: the pre-push hook's run takes a push slot, once where the caller
// holds one, and the check slot on a full push alone: a branch push takes no
// check slot, and a push of a tree E2E proved takes neither, since every member
// skips.
//
// What it costs when this fails: pushes side by side run past the machine's
// cores, or every branch push queues behind the drain's check for its slot,
// minutes for a check of seconds.
func TestThePushTakesTheCheckSlotOnAFullPushAlone(t *testing.T) {
	t.Parallel()
	p := newPlant(t, spec{edit: func(s string) string {
		return strings.Replace(s, "RUN: '{{if .DRAIN}}tier-drain{{else}}tier-pre-push{{end}}', TAKE: '{{if", "RUN: tiny, TAKE: '{{if", 1)
	}, tasks: "  tiny:\n    cmds: ['echo tiny ran']\n"})
	commitAll(t, p.dir, "the plant")
	log := filepath.Join(t.TempDir(), "jobs.log")
	skein := fakeSkein(t, log)
	proven := fake.Program(t, t.TempDir(), "proven-skein",
		fake.When("proven *", fake.Out("tree planted proven by e2e\n")), fake.Exec(skein))
	cases := []struct {
		name, skein string
		env         []string
		jobs        string
	}{
		{"a push to main", skein, []string{"HATCH_HOOK_FULL=1", pushed("refs/heads/main")}, "push\ncheck\n"},
		{"a branch push", skein, []string{"HATCH_HOOK_FULL=0", pushed("refs/heads/x")}, "push\n"},
		{"a branch push inside skein job push", skein, []string{"HATCH_HOOK_FULL=0", pushed("refs/heads/x"), "SKEIN_JOB=push/0/7"}, ""},
		{"the control: a push to main of a proven tree", proven, []string{"HATCH_HOOK_FULL=1", pushed("refs/heads/main")}, ""},
	}
	for _, c := range cases {
		if err := os.RemoveAll(log); err != nil {
			t.Fatal(err)
		}
		out, code := p.run(t, pushEnv(c.skein, c.env...), "pre-push")
		if code != 0 || !strings.Contains(out, "tiny ran") {
			t.Errorf("%s: exit %d\n%s", c.name, code, out)
		}
		if got := textOf(t, log); got != c.jobs {
			t.Errorf("%s: skein job ran %q, want %q\n%s", c.name, got, c.jobs, out)
		}
	}
}
