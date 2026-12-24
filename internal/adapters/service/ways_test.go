package service

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Each manager's ways are its own, on whatever system the test runs: what a
// command does and says follows them, and never which manager it is.
//
// What it costs when this fails: a unit switched off comes back at the next
// start, a unit does not know its own name, or a person is told another
// system's step.
func TestTheWaysAreEachManagersOwn(t *testing.T) {
	t.Parallel()
	d, s, none := Host{Kind: spec.ManagerLaunchd}.Ways(), Host{Kind: spec.ManagerSystemd}.Ways(), Host{}.Ways()
	if d.UnitWord != "plist" || !d.ForgetsOff || !d.Probed || d.TellsNoName || d.NoSession != "" || !strings.Contains(d.AtLogin("you"), "login item") {
		t.Errorf("launchd's ways: %+v", d)
	}
	if s.UnitWord != "unit" || s.ForgetsOff || s.Probed || !s.TellsNoName || !strings.Contains(s.NoSession, "no systemd user session") || !strings.HasSuffix(s.AtLogin("you"), "enable-linger you") {
		t.Errorf("systemd's ways: %+v", s)
	}
	if none.ForgetsOff || none.Probed || none.TellsNoName || none.NoSession != "" || none.AtLogin == nil {
		t.Errorf("the ways where skein drives no manager: %+v", none)
	}
}
