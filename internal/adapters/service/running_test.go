package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	gp "github.com/birdtable/go-proc/service"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Each of Check's three answers, for the system and for the account: the account is
// asked only where the system's manager runs, and an answer that could not be read is
// never a no.
//
// What it costs when this fails: doctor sends a person to turn on a manager that runs,
// or says one is off that nobody could ask.
func TestRunningTellsTheSystemsManagerFromTheAccounts(t *testing.T) {
	t.Parallel()
	no, unread := fmt.Errorf("%w: no socket", gp.ErrNotRunning), errors.New("its socket is there:\n  no bus\n")
	for name, c := range map[string]struct {
		system, account error
		want            spec.ManagerReading
		asked           []gp.Scope
	}{
		"both run":           {nil, nil, spec.ManagerReading{System: spec.Yes, Account: spec.Yes}, []gp.Scope{gp.System, gp.User}},
		"the account's not":  {nil, no, spec.ManagerReading{System: spec.Yes, Account: spec.No, Why: no.Error()}, []gp.Scope{gp.System, gp.User}},
		"account unread":     {nil, unread, spec.ManagerReading{System: spec.Yes, Why: "its socket is there: no bus"}, []gp.Scope{gp.System, gp.User}},
		"the system's not":   {no, nil, spec.ManagerReading{System: spec.No, Why: no.Error()}, []gp.Scope{gp.System}},
		"no manager at all":  {gp.ErrAbsent, nil, spec.ManagerReading{System: spec.No, Why: gp.ErrAbsent.Error()}, []gp.Scope{gp.System}},
		"the system, unread": {unread, nil, spec.ManagerReading{Why: "its socket is there: no bus"}, []gp.Scope{gp.System}},
	} {
		var asked []gp.Scope
		got := running(t.Context(), func(_ context.Context, s gp.Scope, _ gp.Runner) error {
			asked = append(asked, s)
			if s == gp.System {
				return c.system
			}
			return c.account
		})
		if got != c.want || !slices.Equal(asked, c.asked) {
			t.Errorf("%s: %+v asking %v, want %+v asking %v", name, got, asked, c.want, c.asked)
		}
	}
}
