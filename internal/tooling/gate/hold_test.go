package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// gate hold prints the hold set (#2171, ruling 82) from the members rows that
// carry a hold, each with its engines, in one line, and refuses a members file
// with none; task verify prints it first, with no POSIX tool (#3450).
//
// What it costs when this fails: verify prints a hold set that is not the
// rows', or none, and no one sees what the frozen page keeps.
func TestGateHoldPrintsTheHoldSet(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	m := write(t, dir, "members.yaml", "format: 1\nmembers:\n"+
		"  - {id: build, tier: pre-push, kind: build, run: build, cost: 60, os: [darwin]}\n"+
		"  - {id: smoke, tier: verify, kind: tests, run: smoke, cost: 90, os: [darwin], hold: [home, phone-home], engines: [chromium]}\n"+
		"  - {id: parity-stamp, tier: verify, kind: generated, run: parity-stamp, cost: 1, os: [darwin], hold: [view.html], engines: [chromium, webkit]}\n")
	var o, e bytes.Buffer
	if code := run([]string{"-members", m, "hold"}, &o, &e); code != 0 {
		t.Fatalf("gate hold: exit %d: %s", code, e.String())
	}
	if want := "hold set: smoke (home, phone-home) on chromium; parity-stamp (view.html) on chromium, webkit\n"; o.String() != want {
		t.Errorf("gate hold printed %q, want %q", o.String(), want)
	}
	none := write(t, dir, "none.yaml", "format: 1\nmembers:\n  - {id: build, tier: pre-push, kind: build, run: build, cost: 60, os: [darwin]}\n")
	o.Reset()
	e.Reset()
	if code := run([]string{"-members", none, "hold"}, &o, &e); code != 1 || !strings.Contains(e.String(), "names no hold set") {
		t.Errorf("a members file with no hold: exit %d, %q", code, e.String())
	}
	if !strings.Contains(read(t, "Taskfile.yml"), "      - '{{.G}} hold'\n      - {task: held, vars: {RUN: tier-verify,") {
		t.Error("task verify does not print gate hold's line before its tier")
	}
}
