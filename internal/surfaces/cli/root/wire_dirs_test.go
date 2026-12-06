package root

import (
	"os"

	"github.com/birdtable/skein/internal/adapters/dirs"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// skein's folders, read from the test's environment as cmd/skein's
// wire_dirs.go reads the binary's (#3455).
func init() { //nolint:gochecknoinits // wires the adapter as cmd/skein does (X-204)
	cmd.ReadDirs = func() (paths.Dirs, error) { return dirs.ReadHere(os.Getenv) }
}
