// Package isolate is the helpers a test uses to run a program of its own
// with nothing of the run that started it: a tool, git or a script of the
// repo's, given go-testkit's Clean of this process's environment when the
// test names none. The environment a test package runs in is its TestMain's,
// testkit.Main (#3449). It imports nothing of the module, so a package that
// only runs a program is not re-run on every change that reaches the binary.
package isolate

import (
	"os"

	"github.com/birdtable/go-testkit"
)

// clean is what a child is given when its test names no environment: what
// the package's Main lets through, the variables Main set, and paths beneath
// its own folders.
func clean() []string {
	return testkit.Clean(os.Environ()) //nolint:forbidigo // cli.config.3: a test helper, and Clean keeps only what the package's Main lets through
}
