// Command r7list writes R7's list for hatch names (#3535) to a path outside
// the tree: the floor, and a real roster's names when a second argument or
// SKEIN_R7_ROSTER names one.
//
//	go run ./internal/tooling/r7names/r7list "$TMPDIR/r7.list" [~/fleet/skein.toml]
//	hatch names --list "$TMPDIR/r7.list" --exceptions names-exceptions --tree --branch --base origin/main
package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/birdtable/skein/internal/tooling/r7names"
)

func main() {
	os.Exit(run(os.Args[1:], os.Getenv("SKEIN_R7_ROSTER"), os.Stderr)) //nolint:forbidigo // the program's one door: its arguments, its environment, its stderr and its exit
}

// run writes the list to args[0], with the roster args[1] names, else
// roster, and says on stderr why it could not: 2 for how it was called, 1
// for a list it could not write.
func run(args []string, roster string, stderr io.Writer) int {
	if len(args) == 0 || len(args) > 2 || !filepath.IsAbs(args[0]) {
		_, _ = fmt.Fprintln(stderr, "r7list: usage: r7list OUT [ROSTER], OUT an absolute path, outside the tree") //nolint:errcheck // the exit code is the refusal
		return 2
	}
	if len(args) == 2 {
		roster = args[1]
	}
	if err := r7names.Write(args[0], roster, r7names.OwnModule("go.mod")); err != nil {
		_, _ = fmt.Fprintln(stderr, "r7list:", err) //nolint:errcheck // the exit code is the failure
		return 1
	}
	return 0
}
