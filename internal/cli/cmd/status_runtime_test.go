package cmd

import (
	"context"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/app/statusread"
)

// status asks claude its version and says, in one line, when the machine
// runs one this skein was not proven on, and nothing when it runs one it was.
// The test hands status the version it reads, so it sets no environment, and
// takes the proven versions from the runtime's own list, which each release
// that reads a newer Claude adds to.
//
// What it costs when this fails: a machine whose Claude Code updated past
// what the release was proven on runs on, and only doctor, which nobody
// runs at night, says so.
func TestStatusSaysWhenClaudeIsNotAVersionItWasProvenOn(t *testing.T) { //nolint:paralleltest // serial: it swaps statusread.RuntimeVersion
	p := newProject(t, strings.Replace(twoAgents, "cap = %d\n", "cap = 2\n", 1))
	was := statusread.RuntimeVersion
	t.Cleanup(func() { statusread.RuntimeVersion = was })
	reads := func(v string) func(context.Context) (string, error) {
		return func(context.Context) (string, error) { return v, nil }
	}

	statusread.RuntimeVersion = reads(claude.Tested[0])
	out, _ := capture(t, func() int { return Status(envDirs(t), StatusOptions{File: p.file}) })
	if strings.Contains(out, "proven on") {
		t.Errorf("a proven version has a line:\n%s", out)
	}
	statusread.RuntimeVersion = reads("99.0.0")
	out, _ = capture(t, func() int { return Status(envDirs(t), StatusOptions{File: p.file}) })
	newest := claude.Tested[len(claude.Tested)-1]
	says(t, "status", out, "the runtime 99.0.0 is not a version this skein was proven on ("+newest+"); skein doctor says more")
}
