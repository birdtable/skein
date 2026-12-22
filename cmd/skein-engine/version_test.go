package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// skein-engine says its build: the version and commit a build stamps, and
// --version alone of every argument runs, printing that line on stdout and
// making no folder.
//
// What it costs when this fails: a candidate's skein-engine can't say which
// build it is, so a person can't tell whether the Engine that runs is the
// one they built.
func TestTheEngineSaysItsBuild(t *testing.T) {
	t.Parallel()
	if got := versionLine("v0.4.1-rc.1", "abc1234"); got != "skein-engine v0.4.1-rc.1 (abc1234)" {
		t.Errorf("a stamped build says %q", got)
	}
	b, home := built(t)
	r := b.Run("--version")
	if r.Code != 0 || !strings.HasPrefix(r.Stdout, "skein-engine v") || r.Stderr != "" {
		t.Errorf("skein-engine --version: code %d, want 0 and its build on stdout:\n%s", r.Code, r.Out())
	}
	if _, err := os.Stat(filepath.Dir(stateIn(t, home))); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("--version made the state folder: %v", err)
	}
}
