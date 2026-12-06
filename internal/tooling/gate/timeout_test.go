package main

import (
	"os"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit"
)

// G-460. The go test timeouts are the machine's: A's numbers by default,
// SKEIN_TEST_TIMEOUT for the plain suites and the race, SKEIN_ACCEPT_TIMEOUT
// for accept and a proof's runs, from a loaded machine's environment and never
// a commit; and each test member runs at its timeout, hatch's and go test's
// both. (Ported from tooling/repo, where it held the Makefile's recipes,
// #3450 B2.)
//
// What it costs when this fails: a loaded box times out main's own tests, or
// a machine's longer timeout is not what its tests run under.
func TestTheTestTimeoutsAreTheMachinesToSet(t *testing.T) {
	t.Parallel()
	p := newPlant(t, spec{tasks: "  show-timeouts:\n    cmds: ['echo test={{.TEST_TIMEOUT}} accept={{.ACCEPT_TIMEOUT}} race={{.RACE_TIMEOUT}} proof={{.PROOF_TIMEOUT}} linked={{.LINKED_TIMEOUT}} head={{.HEAD_CHECK_TIMEOUT}}']\n"})
	// The machine's own override is what a default is measured without: testkit.Clean
	// takes every SKEIN_ variable out.
	show := func(env ...string) string {
		t.Helper()
		out, code := p.run(t, append(testkit.Clean(os.Environ()), env...), "show-timeouts")
		if code != 0 {
			t.Fatalf("task show-timeouts: exit %d\n%s", code, out)
		}
		return out
	}
	for _, c := range []struct {
		env  []string
		want string
	}{
		{nil, "test=60s accept=60s race=120s proof=10m linked=240s head=240s"},
		{[]string{"SKEIN_TEST_TIMEOUT=9m"}, "test=9m accept=60s race=9m proof=10m linked=9m head=9m"},
		{[]string{"SKEIN_ACCEPT_TIMEOUT=11m"}, "test=60s accept=11m race=120s proof=11m linked=240s head=240s"},
		// the race over every package (proof-go, release) takes the proof's timeout: 141 to 166 s on
		// the Linux box at low load, past 120 s (25q)
		{[]string{"TESTALL=1"}, "test=60s accept=60s race=10m proof=10m linked=240s head=240s"},
	} {
		if out := show(c.env...); !strings.Contains(out, c.want) {
			t.Errorf("with %v the timeouts are not %q:\n%s", c.env, c.want, out)
		}
	}
	// Each test member runs at its timeout: hatch's, so a run past it is red and
	// named, and go test's, so the test that hangs prints its stack.
	taskfile := read(t, "Taskfile.yml")
	for name, v := range map[string]string{
		"tests": "TEST_TIMEOUT", "tests-machine": "TEST_TIMEOUT", "docs-tests": "TEST_TIMEOUT",
		"race": "RACE_TIMEOUT", "accept": "ACCEPT_TIMEOUT", "linked-tmp": "LINKED_TIMEOUT", "head-check": "HEAD_CHECK_TIMEOUT",
	} {
		block := taskBlock(taskfile, name)
		for _, want := range []string{"--timeout {{." + v + "}}", " -timeout {{." + v + "}}"} {
			if !strings.Contains(block, want) {
				t.Errorf("task %s does not run with %q:\n%s", name, want, block)
			}
		}
	}
}
