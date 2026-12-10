package engine

// doctor's word on a project's watch under the Engine.

import (
	"fmt"
	"path/filepath"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// CrashFile is the file beside a fleet's watch.log that holds its worker's
// own stdout and stderr.
const CrashFile = "watch.crash.log"

// LogsSay is Doctor's Why for project: the Engine's log and the fleet's
// crash log, each at its own path under skein's state folder, or by name
// when that folder is not known.
func LogsSay(state, project string) string {
	if state == "" {
		return "the Engine's log and the fleet's " + CrashFile + " say why"
	}
	return filepath.Join(state, names.Engine, spec.EngineLogFile) + " and " + filepath.Join(state, project, CrashFile) + " say why"
}

// Doctor is what doctor's word on one project's watch reads, handed in.
type Doctor struct {
	Found
	// Engine is the Engine's unit, EngineJob as the host holds it and
	// EngineErr the host's when it could not say.
	Engine    string
	EngineJob spec.ServiceJob
	EngineErr error
	// ListErr is the list's, when Find could not read it.
	ListErr error
	// Project, the folder of its roster (Folder), the line that has the
	// Engine keep it (Up), where its logs say why (Why), and the login
	// service's own limit (Login).
	Project, Folder, Up, Why, Login string
	// Program is the program the Engine's unit runs, "" when unread, and
	// Installed the Engine's program beside the installed skein, Skein,
	// named by From.
	Program, Installed, Skein, From string
	// Setup is the line that moves the Engine's unit to its program.
	Setup string
}

// Warnings are doctor's lines for d: the Engine's unit that runs skein itself, as engine run did, the
// fleet not handed over, the Engine not installed, failed or
// not running, or running another program than the installed skein's
// Engine; and with
// none of those, that the Engine runs the watch, with the login service's
// limit.
func (d Doctor) Warnings() []string {
	var out []string
	if d.Program != "" && d.Program == d.Skein {
		return append(out, fmt.Sprintf("%s runs %s, the installed skein, as engine run did, which skein no longer has: it ends at every start, so no fleet's watch runs; %s moves it to %s",
			d.Engine, d.Program, d.Setup, d.Installed))
	}
	job := d.EngineJob
	switch {
	case d.ListErr != nil:
		return append(out, fmt.Sprintf("whether %s is handed to the Engine could not be read: %v", d.Project, d.ListErr))
	case !d.Handed:
		return append(out, fmt.Sprintf("the Engine isn't keeping %s: nothing restarts its agents or brings them back after a reboot. In %s, run: %s",
			d.Project, d.Folder, d.Up))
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
