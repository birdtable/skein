package root

import (
	"os"

	"github.com/birdtable/skein/internal/adapters/dirs"
	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/facts/configrecord"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/bindingfake"
	"github.com/birdtable/skein/internal/kernel/spec/configfake"
)

// bindings are the agents' bindings the tests' program keeps, a fleet's
// table each state folder.
//
//nolint:gochecknoglobals // the program's store, as the binary's is the Engine's
var bindings bindingfake.ByState

// configs are the configs the tests' program keeps, a fleet's tables each
// state folder.
//
//nolint:gochecknoglobals // the program's store, as the binary's is the Engine's
var configs configfake.ByState

// skein's folders, read from the test's environment as cmd/skein's
// wire_dirs.go reads the binary's, and the agents' bindings, held in
// this process as the binary reaches the Engine's table.
func init() { //nolint:gochecknoinits // wires the adapter as cmd/skein does (X-204)
	cmd.ReadDirs = func() (paths.Dirs, error) { return dirs.ReadHere(os.Getenv) }
	spec.RegisterSameFolder(dirs.SameFolder)
	bound.Use(bindings.Rows)
	configrecord.Use(configs.Rows)
}
