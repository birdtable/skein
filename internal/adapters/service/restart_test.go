package service

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Each login unit starts skein-engine again after it ends with 4, as it
// does when its program or the skein beside it was replaced: launchd keeps
// it alive on any exit but 0 (KeepAlive's SuccessfulExit false, with no
// other condition), and systemd restarts it on failure, which a non-zero
// exit is, with no exit status named a success or kept from a restart.
// Each waits a minute first, so an install that writes the two programs
// one after the other ends the Engine once per program, never in a loop.
//
// What it costs when this fails: after an upgrade the Engine ends for its
// new program and nothing starts it again, so no fleet's rounds run.
func TestEachUnitStartsTheEngineAgainAfterItsUpgradeEnd(t *testing.T) {
	t.Parallel()
	if manager() == spec.ManagerLaunchd {
		plist := string(Host{}.Unit(unitFor()))
		keep := "<key>KeepAlive</key><dict><key>SuccessfulExit</key><false/></dict>\n"
		if !strings.Contains(plist, keep) || !strings.Contains(plist, "<key>ThrottleInterval</key><integer>60</integer>") {
			t.Errorf("the plist does not keep the Engine alive on exit 4, a minute apart:\n%s", plist)
		}
		return
	}
	drives(t, spec.ManagerSystemd)
	unit := string(Host{Kind: spec.ManagerSystemd}.Unit(unitFor()))
	if !strings.Contains(unit, "\nRestart=on-failure\nRestartSec=60\n") {
		t.Errorf("the systemd unit does not restart the Engine on exit 4, a minute apart:\n%s", unit)
	}
	for _, no := range []string{"SuccessExitStatus", "RestartPreventExitStatus", "RestartForceExitStatus"} {
		if strings.Contains(unit, no) {
			t.Errorf("the systemd unit names %s, which may keep exit 4 from a restart:\n%s", no, unit)
		}
	}
}
