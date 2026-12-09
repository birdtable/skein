package cmd

import (
	"strings"
	"testing"
)

// status asks claude its version and says, in one line, when the machine
// runs one this skein was not proven on, and nothing when it runs one it was.
//
// What it costs when this fails: a machine whose Claude Code updated past
// what the release was proven on runs on, and only doctor, which nobody
// runs at night, says so.
func TestStatusSaysWhenClaudeIsNotAVersionItWasProvenOn(t *testing.T) {
	p := newProject(t, strings.Replace(twoAgents, "cap = %d\n", "cap = 2\n", 1))
	t.Setenv("FAKE_CLAUDE_VERSION", "2.1.312")
	out, _ := capture(t, func() int { return Status(envDirs(t), StatusOptions{File: p.file}) })
	if strings.Contains(out, "proven on") {
		t.Errorf("a proven version has a line:\n%s", out)
	}
	t.Setenv("FAKE_CLAUDE_VERSION", "2.1.400")
	out, _ = capture(t, func() int { return Status(envDirs(t), StatusOptions{File: p.file}) })
	says(t, "status", out, "the runtime 2.1.400 is not a version this skein was proven on (2.1.340); skein doctor says more")
}
