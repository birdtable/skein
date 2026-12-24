package wire

// The forge program's shim on an agent's PATH: a link named for the
// forge's program that starts this binary, which counts the call and runs
// the real program.

import (
	"path/filepath"

	"github.com/birdtable/skein/internal/adapters/forge/github/shim"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func wireShim() {
	c := shim.CLI{Skein: program.Skein}
	if d, err := readDirs(); err == nil && d.State != "" { // folders not read keep no read
		c.Kept = filepath.Join(d.State, paths.MachineScope, "gh-reads")
	}
	spec.Wired.SetForgeCLI(c)
}

// AsShim is args as skein forge's when the binary was started through the
// shim's link, and args as they are otherwise.
func AsShim(args []string) []string {
	if len(args) == 0 || !shim.Started(args[0]) {
		return args
	}
	return append([]string{args[0], names.Forge, "--"}, args[1:]...)
}
