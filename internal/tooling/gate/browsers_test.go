package main

import (
	"regexp"
	"strings"
	"testing"
)

// B-335: the browser runs take free ports, never a fixed one: smoke and
// parity through e2e/lib/view-run.mjs, the journeys through
// playwright.config.ts, the page tests on port 0. A fixed port is shared by
// every checkout's verify on the machine: a second journeys run could not
// start its stand-in, and a second smoke run's skein view exited and the run
// read the other checkout's binary. (scripts/view-run's and the Makefile's
// part of this moved here with them, #3457.)
//
// What it costs when this fails: verify red, or green on another checkout's
// page, whenever two checkouts run it at once.
func TestTheBrowserRunsTakeFreePorts(t *testing.T) {
	t.Parallel()
	tf := read(t, "Taskfile.yml")
	fixed := regexp.MustCompile(`:-7[0-9]{3}\}|\?\? 7[0-9]{3}\b|default "7[0-9]{3}"|--port 7[0-9]{3}\b`)
	for _, f := range []string{"Taskfile.yml", "e2e/playwright.config.ts"} {
		if m := fixed.FindString(read(t, f)); m != "" {
			t.Errorf("%s defaults to a fixed port: %s", f, m)
		}
	}
	for _, want := range []string{"node lib/view-run.mjs screens/shoot.mjs", "node lib/view-run.mjs parity/run.mjs", `node page/run.mjs --port {{default "0" .SKEIN_PAGE_PORT}}`} {
		if !strings.Contains(tf, want) {
			t.Errorf("the Taskfile does not run %s, which takes a free port", want)
		}
	}
	// A port picked free can be taken before it is bound, so each server is
	// started through onFreePort, which picks again, and
	// e2e/lib/free-port.test.mjs, in page-unit, holds that it does.
	for _, f := range []string{"e2e/lib/view-run.mjs", "e2e/lib/stand-in.mjs"} {
		if !strings.Contains(read(t, f), "onFreePort(") {
			t.Errorf("%s starts a server on a port it does not pick again when taken", f)
		}
	}
	if !strings.Contains(read(t, "e2e/playwright.config.ts"), "free-port.mjs") {
		t.Error("the journeys take no free port")
	}
	if !strings.Contains(tf, "node --test e2e/lib/free-port.test.mjs") {
		t.Error("page-unit does not run e2e/lib/free-port.test.mjs")
	}
}

// B-621: a test that cannot run twice in one process went unseen for days
// (the banner is drawn once a process, so the help screen's second picture
// had none). The repeat member runs the screens test three times in one
// process, the cheapest place to catch state a run leaves behind, on every
// push.
//
// What it costs when this fails: a screens test that only passes the first
// time goes green in the tests member and red under -count=2 on someone's
// machine.
func TestTheRepeatGateRunsTheScreensTestThreeTimes(t *testing.T) {
	t.Parallel()
	tf := read(t, "Taskfile.yml")
	task := regexp.MustCompile(`(?s)\n  repeat:\n.*?\n  [a-z-]+:\n`).FindString(tf)
	if task == "" {
		t.Fatal("the Taskfile has no repeat task")
	}
	for _, want := range []string{"ID: repeat", "-count=3", "-run '^TestTheREADMEsHelpScreenIsWhatSkeinPrints$'", "./internal/surfaces/cli/root/", "--red-when failed,none-ran"} {
		if !strings.Contains(task, want) {
			t.Errorf("the repeat member lacks %q:\n%s", want, task)
		}
	}
	if !strings.Contains(read(t, "internal/surfaces/cli/root/screens_test.go"), "func TestTheREADMEsHelpScreenIsWhatSkeinPrints(") {
		t.Error("the screens test the repeat member runs is gone")
	}
	if !strings.Contains(read(t, "gate/members.yaml"), "{id: repeat, tier: pre-push,") {
		t.Error("repeat is not a push member")
	}
}
