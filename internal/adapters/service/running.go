package service

import (
	"context"
	"errors"
	"strings"

	gp "github.com/birdtable/go-proc/service"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Running is whether this system's service manager runs, and runs for this account,
// for doctor. It changes nothing.
func Running(ctx context.Context) spec.ManagerReading { return running(ctx, gp.Check) }

// running is Running as check answers. The system is asked first, since the mend is
// another one where its manager runs and only the account's does not.
func running(ctx context.Context, check func(context.Context, gp.Scope, gp.Runner) error) spec.ManagerReading {
	var r spec.ManagerReading
	if r.System, r.Why = answer(check(ctx, gp.System, Exec)); r.System == spec.Yes {
		r.Account, r.Why = answer(check(ctx, gp.User, Exec))
	}
	return r
}

// answer is go-proc's Check in skein's words: nil is yes, a manager that does not run
// or a system with none is a plain no, and anything else could not be read. A tool's
// text may hold many lines, and why is one.
func answer(err error) (runs spec.Tri, why string) {
	if err == nil {
		return spec.Yes, ""
	}
	why = strings.Join(strings.Fields(err.Error()), " ")
	if errors.Is(err, gp.ErrNotRunning) || errors.Is(err, gp.ErrAbsent) {
		return spec.No, why
	}
	return spec.Unread, why
}
