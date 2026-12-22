package wire

// The forge program's shim on an agent's PATH: a link named for the
// forge's program that starts this binary, which counts the call and runs
// the real program.

import (
	"path/filepath"
	"strings"

	"github.com/birdtable/skein/internal/adapters/forge/github/shim"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func wireShim() {
	spec.Wired.SetForgeCLI(shim.CLI{})
}

// AsShim is args as skein forge's when the binary was started through the
// shim's link, and args as they are otherwise.
func AsShim(args []string) []string {
	if len(args) == 0 || strings.TrimSuffix(filepath.Base(args[0]), ".exe") != shim.Program {
		return args
	}
	return append([]string{args[0], names.Forge, "--"}, args[1:]...)
}
