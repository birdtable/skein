// Command skein-plain is skein's command tree with no runtime and no
// launcher linked but the recorded fake: the build that holds the vendor
// out of the core (010 P12). It is built with every other package and
// never shipped; TestSkeinPlainLinksNoRuntimeOrLauncher holds what it
// links. Its wiring is wire.go's init, in the shape cmd/skein's wire
// files take, and the runtime and service slots stay unset, so a command
// that needs one says so by name.
package main

import (
	"os"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/redact"
	"github.com/birdtable/skein/internal/surfaces/cli/root"
)

// It is never released, so nothing stamps it: the build reads as
// v0.0.0-<commit>.
const (
	version = ""
	commit  = ""
)

func main() {
	rules, err := redact.New()
	if err != nil {
		panic(err) // rules New refuses are a bug, which every test meets
	}
	redact.Use(rules)
	ledger.Use(ledger.File{})
	os.Exit(root.Execute(version, commit))
}
