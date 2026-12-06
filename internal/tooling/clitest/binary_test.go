package clitest

import (
	"os/exec"
	"path/filepath"
	"testing"
)

// A run finds skein on a PATH whose first folder is the binary's own, so the
// binary under test is the installed skein to itself.
//
// What it costs when this fails: setup writes a candidate's plugin and up
// --watch refuses, so the acceptance suite is red on the drain.
func TestTheBinaryUnderTestIsNamedSkein(t *testing.T) {
	t.Parallel()
	p := Binary(t)
	if found, err := exec.LookPath(filepath.Join(filepath.Dir(p), "skein")); err != nil || found != p {
		t.Errorf("the binary is %s, and skein beside it is %q: %v", p, found, err)
	}
}
