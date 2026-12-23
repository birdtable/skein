package hostfacts

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Under WSL the folders and the service manager are asked and each answer is a warning
// with its fix or an unread one; off WSL neither is asked, and a machine nobody could
// read says so and asks nothing.
//
// What it costs when this fails: a Mac's doctor runs a Linux tool, or a WSL machine with
// systemd off hears nothing.
func TestFindingsAskTheMachineUnderWSLAlone(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		wsl            spec.Tri
		manager        spec.ManagerReading
		warns, notRead string
		asked          int
	}{
		{spec.Yes, spec.ManagerReading{System: spec.No}, "the Engine's user unit cannot be installed", "", 2},
		{spec.Yes, spec.ManagerReading{Why: "no answer"}, "", "whether systemd runs could not be read: no answer", 2},
		{spec.No, spec.ManagerReading{System: spec.No}, "", "", 0},
		{spec.Unread, spec.ManagerReading{System: spec.No}, "", "WSL: the kernel's version line was not read", 0},
	} {
		asked := 0
		warnings, unread := Findings(t.Context(), &roster.Tree{Formation: &roster.Formation{}}, paths.Dirs{State: "state"}, Machine{
			WSL:     c.wsl,
			Volume:  func(string) spec.VolumeReading { asked++; return spec.VolumeReading{Local: spec.Yes} },
			Manager: func(context.Context) spec.ManagerReading { asked++; return c.manager },
		})
		if !one(warnings, c.warns) || !one(unread, c.notRead) || asked != c.asked {
			t.Errorf("under WSL %v, %+v: warnings %q, unread %q, asked %d times", c.wsl, c.manager, warnings, unread, asked)
		}
	}
}

// one is whether got is the one line that says want, or none where want is "".
func one(got []string, want string) bool {
	if want == "" {
		return len(got) == 0
	}
	return len(got) == 1 && slices.ContainsFunc(got, func(s string) bool { return strings.Contains(s, want) })
}
