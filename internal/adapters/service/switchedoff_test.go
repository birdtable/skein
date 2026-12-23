package service

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	gp "github.com/birdtable/go-proc/service"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// go-proc's refusal of a switched-off unit reaches the commands by skein's
// own name, with the words that say what to run; any other error is as it
// was.
//
// What it costs when this fails: a person whose unit is switched off reads
// a failed load, and no command that mends it.
func TestASwitchedOffUnitIsNamedForTheCommands(t *testing.T) {
	t.Parallel()
	err := switchedOff(fmt.Errorf("launchctl enable gui/501/dev.skein.engine: %w", gp.ErrOnDisabledList))
	if !errors.Is(err, spec.ErrServiceSwitchedOff) || !errors.Is(err, gp.ErrOnDisabledList) || !strings.Contains(err.Error(), "launchctl enable") {
		t.Errorf("a switched-off unit: %v", err)
	}
	other := errors.New("no")
	if got := switchedOff(other); got != other { //nolint:errorlint // the very error, unwrapped
		t.Errorf("another error: %v", got)
	}
	if switchedOff(nil) != nil {
		t.Error("no error became one")
	}
}
