package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	gp "github.com/birdtable/go-proc/service"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A unit whose state can't be read is told by what the manager itself
// answers: a plain no, one that could not be asked, which is never a no, or,
// where it runs, the failure as it was.
//
// What it costs when this fails: an Engine is not started where no login
// service could ever run it, or a second one is started beside a manager's.
func TestAUnitThatCantBeReadSaysWhetherALoginServiceRuns(t *testing.T) {
	t.Parallel()
	failed := errors.New("no bus")
	for _, c := range []struct {
		name     string
		answer   error
		is, isnt error
	}{
		{"not running", fmt.Errorf("%w: no socket", gp.ErrNotRunning), spec.ErrNoLoginService, spec.ErrLoginServiceUnread},
		{"no manager", gp.ErrAbsent, spec.ErrNoLoginService, spec.ErrLoginServiceUnread},
		{"can't tell", errors.New("its socket is there"), spec.ErrLoginServiceUnread, spec.ErrNoLoginService},
	} {
		h := Host{Check: func(_ context.Context, s gp.Scope, _ gp.Runner) error {
			if s != gp.User {
				t.Errorf("%s: scope %v was asked, want the user's", c.name, s)
			}
			return c.answer
		}}
		err := h.unread(t.Context(), failed)
		if !errors.Is(err, c.is) || errors.Is(err, c.isnt) || !strings.Contains(fmt.Sprint(err), c.answer.Error()) {
			t.Errorf("%s: %v, want %v with the manager's own words", c.name, err, c.is)
		}
	}
	h := Host{Check: func(context.Context, gp.Scope, gp.Runner) error { return nil }}
	if err := h.unread(t.Context(), failed); err != failed { //nolint:errorlint // the same error, not one that wraps it
		t.Errorf("a manager that runs: %v, want the failure as it was", err)
	}
}
