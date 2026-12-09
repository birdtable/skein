package proc

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	goproc "github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A hold that starts says held; one the machine has no way to make, or that
// it refuses, one for a process that has ended, and any other failure each
// say unheld and why, so the start's event says the machine may sleep.
//
// What it costs when this fails: a start's event says held for a machine
// that sleeps under a working session, or says nothing of why.
func TestAHoldSaysWhatItDid(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		err  error
		says []string
	}{
		"held":       {says: []string{spec.AwakeHeld}},
		"no way":     {err: fmt.Errorf("awake: %w: polkit said no", errors.ErrUnsupported), says: []string{"unheld: no hold", "may sleep", "polkit said no"}},
		"ended":      {err: fmt.Errorf("awake: pid 7: %w", goproc.ErrNoProcess), says: []string{"unheld: the session's process has ended"}},
		"other fail": {err: errors.New("access denied"), says: []string{"unheld: the hold did not start", "may sleep", "access denied"}},
	} {
		got := said(nil, c.err)
		for _, w := range c.says {
			if !strings.Contains(got, w) {
				t.Errorf("%s: %q, want it to say %q", name, got, w)
			}
		}
		if c.err != nil && got == spec.AwakeHeld {
			t.Errorf("%s: a failed hold says held", name)
		}
	}
}
