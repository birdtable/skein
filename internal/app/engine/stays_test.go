package engine

import (
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A running Engine says how it was started and why it stays up, a stopped one
// whether it starts at login and why it is down, and an Engine that never ran here has nothing said.
//
// What it costs when this fails: a person whose Engine stopped by itself
// reads it as a fall, or one that starts at login as about to stop.
func TestWhyTheEngineIsUpOrDown(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 22, 14, 37, 0, 0, time.Local)
	for _, c := range []struct {
		name, got, want string
	}{
		{"at login", Stays(spec.EngineOwnRun{AtLogin: true}), "started at login, so it stays up"},
		{"needed", Stays(spec.EngineOwnRun{NeededBy: "acme's hub runs"}), "started by hand; it stays up for this: acme's hub runs"},
		{"resting", Stays(spec.EngineOwnRun{RestsAt: &at}), "started by hand; nothing needs it, so it stops at 14:37"},
		{"not asked yet", Stays(spec.EngineOwnRun{}), "started by hand"},
		{"never ran", WhyDown(spec.EngineStop{}, false, nil, false), ""},
		{"rested", WhyDown(spec.EngineStop{At: at, Reason: spec.EngineStopRested, After: "5m0s"}, true, nil, false),
			"start at login is off; it stopped by itself at 22 Dec 14:37, since nothing had needed it for 5m0s. The next command that needs it starts it"},
		{"told to", WhyDown(spec.EngineStop{At: at, Reason: spec.EngineStopCommand}, true, nil, true), "start at login is on; a command stopped it at 22 Dec 14:37"},
		{"for a restart", WhyDown(spec.EngineStop{At: at, Reason: spec.EngineStopCommand, Restart: true}, true, nil, true), "start at login is on; a restart stopped it at 22 Dec 14:37, and it has not come up again"},
		{"a signal", WhyDown(spec.EngineStop{At: at, Reason: spec.EngineStopSignal}, true, nil, false), "start at login is off; it was told to stop at 22 Dec 14:37"},
		{"replaced", WhyDown(spec.EngineStop{At: at, Reason: spec.EngineStopReplaced}, true, nil, false), "start at login is off; it stopped at 22 Dec 14:37, since its program was replaced"},
		{"failed", WhyDown(spec.EngineStop{At: at, Reason: spec.EngineStopFailed}, true, nil, false), "start at login is off; it failed at 22 Dec 14:37"},
		{"died", WhyDown(spec.EngineStop{At: at}, true, nil, false), "start at login is off; it started at 22 Dec 14:37 and ended without saying why"},
		{"unread", WhyDown(spec.EngineStop{}, false, errors.New("no access"), false), "why it is down is unread: no access"},
	} {
		if c.got != c.want {
			t.Errorf("%s: %q, want %q", c.name, c.got, c.want)
		}
	}
}
