package engine

// doctor's word on a project's watch under the Engine.

import (
	"fmt"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Doctor is what doctor's word on one project's watch reads, handed in.
type Doctor struct {
	Found
	// OldLabel is the project's own unit from before the Engine, Engine the
	// Engine's, EngineJob as the host holds it and EngineErr the host's when
	// it could not say.
	OldLabel  string
	Engine    string
	EngineJob spec.ServiceJob
	EngineErr error
	// ListErr is the list's or the host folder's, when Find could not read
	// them.
	ListErr error
	// Project, the line that hands it over (Up), where its logs say why
	// (Why), and the login service's own limit (Login).
	Project, Up, Why, Login string
	// Program is the program the Engine's unit runs, "" when unread, and
	// Installed the Engine's program beside the installed skein, Skein,
	// named by From.
	Program, Installed, Skein, From string
	// Setup is the line that moves the Engine's unit to its program.
	Setup string
}

// Warnings are doctor's lines for d: the project's own unit from before the
// Engine, the Engine's unit that runs skein itself, as engine run did, the
// fleet not handed over, the Engine not installed, failed or
// not running, or running another program than the installed skein's
// Engine; and with
// none of those, that the Engine runs the watch, with the login service's
// limit.
func (d Doctor) Warnings() []string {
	var out []string
	if d.Old.Installed {
		out = append(out, fmt.Sprintf("%s is %s's own unit from before the Engine: %s hands the fleet to the Engine and removes it", d.OldLabel, d.Project, d.Up))
	}
	if d.Program != "" && d.Program == d.Skein {
		return append(out, fmt.Sprintf("%s runs %s, the installed skein, as engine run did, which skein no longer has: it ends at every start, so no fleet's watch runs; %s moves it to %s",
			d.Engine, d.Program, d.Setup, d.Installed))
	}
	job := d.EngineJob
	switch {
	case d.ListErr != nil:
		return append(out, fmt.Sprintf("whether %s is handed to the Engine could not be read: %v", d.Project, d.ListErr))
	case !d.Handed:
		return append(out, fmt.Sprintf("%s is not handed to the Engine: it has agents and no watch, so nothing wakes or restarts them, and a reboot brings none back; %s hands it over",
			d.Project, d.Up))
	case d.EngineErr != nil:
		return append(out, fmt.Sprintf("whether the Engine is loaded could not be read: %v", d.EngineErr))
	case !job.Installed:
		return append(out, fmt.Sprintf("%s is not installed: %s is handed to it, and nothing runs its watch, and a reboot brings none back; %s installs it",
			d.Engine, d.Project, d.Up))
	case job.Phase == spec.PhaseFailed && job.PID == 0:
		return append(out, fmt.Sprintf("%s is failed (%s): %s, and %s runs it again", d.Engine, job.Reason, d.Why, d.Up))
	case job.PID == 0:
		return append(out, fmt.Sprintf("%s is %s: the Engine does not run, so neither does %s's watch; %s, and %s runs it again", d.Engine, job.Phase, d.Project, d.Why, d.Up))
	}
	out = append(out, d.Engine+" is running "+d.Project+"'s watch; "+d.Login)
	if d.Program != "" && d.Program != d.Installed {
		out = append(out, fmt.Sprintf("%s runs %s, not %s beside the installed skein (named by %s): %s from the installed skein takes it back",
			d.Engine, d.Program, d.Installed, d.From, d.Up))
	}
	return out
}
