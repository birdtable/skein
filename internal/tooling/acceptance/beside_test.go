package acceptance

import (
	"testing"

	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
)

// engineBesideSkein puts skein-engine beside the skein t's runs start, as a
// release lays the two out: a watch's up writes the Engine's unit to run
// it from there, and refuses where it is not.
func engineBesideSkein(t *testing.T, env map[string]string) {
	t.Helper()
	enginetest.MachineOfItsOwn(t, env)
	enginetest.Beside(t)
}
