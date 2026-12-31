package service

import (
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/tooling/standin"
)

// The service keeps the Service slot's promises, through the fake launchctl
// behind go-proc/service: a missing unit names no program, and a label
// nothing loaded is not run.
//
// What it costs when this fails: skein says the watch is installed when
// launchd loaded nothing, and the fleet does not come back after a reboot.
func TestTheServiceKeepsTheServiceContract(t *testing.T) {
	drives(t, spec.ManagerLaunchd)
	contract.Service(t, func(t *testing.T) contract.ServiceCase {
		t.Helper()
		fake := standin.Place(t, t.TempDir(), launchctl)
		t.Setenv("SKEIN_LAUNCHCTL", fake)
		t.Setenv("SKEIN_FAKE_LAUNCHCTL_DIR", t.TempDir())
		isolate.Home(t, t.TempDir())
		return contract.ServiceCase{Service: New(), Label: "com.example.skein.acme", Missing: filepath.Join(t.TempDir(), "com.example.skein.gone")}
	})
}
