package acceptance

import (
	"errors"
	"os"
	"sync"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// engineProgram is skein-engine as it is built, once for the package.
var engineProgram = testkit.Build("cmd/skein-engine") //nolint:gochecknoglobals // one build per process

// besideOnce links skein-engine beside the skein clitest runs, once for the
// package, and besideErr is why it could not.
var (
	besideOnce sync.Once //nolint:gochecknoglobals // one link per process, as the builds are
	besideErr  error     //nolint:gochecknoglobals // besideOnce's outcome
)

// engineBesideSkein puts skein-engine beside the skein t's runs start, as a
// release lays the two out: a watch's up writes the Engine's unit to run
// it from there, and refuses where it is not. A hard link in testkit's own
// folder, as clitest's skein is, so its restore removes it too.
func engineBesideSkein(t *testing.T) {
	t.Helper()
	skein := clitest.Binary(t)
	besideOnce.Do(func() {
		p := engineProgram.Path()
		if p == "" {
			besideErr = errors.New(engineProgram.Run().Stderr)
			return
		}
		besideErr = os.Link(p, engine.Beside(skein))
	})
	if besideErr != nil {
		t.Fatalf("could not put skein-engine beside skein: %v", besideErr)
	}
}
