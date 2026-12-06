package clitest

// RunScript is internal/tooling/isolate's, which imports nothing of the
// module (#3070), so a test package that only runs a script of the repo's own
// does not import the binary's helper (#3072).

import (
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// RunScript is isolate.RunScript.
func RunScript(t testing.TB, path string, env []string, args ...string) (string, int) {
	t.Helper()
	return isolate.RunScript(t, path, env, args...)
}
