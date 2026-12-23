package tmux

import "github.com/birdtable/skein/internal/kernel/spec"

// engineFleetVar and watchUnitVar are the Engine's markers on its worker's
// own environment, which psmux hands on to every session the worker starts,
// so an agent would inherit them and take itself for the worker. The
// launcher strips both from every agent session; their home is the Engine
// that sets them and the watch that reads them, which this only names.
const (
	engineFleetVar = "SKEIN_ENGINE_FLEET"
	watchUnitVar   = "SKEIN_WATCH_UNIT"
)

// homeArgv is argv as new-session runs it for a command whose environment is
// env: its command line starts through env -u, which takes from the session
// the Engine's markers always (engineFleetVar, watchUnitVar), and the config
// home unless the agent was given one of its own, so a tmux server begun with
// any of them set in its own environment does not hand them to the session.
// tmux's -e sets a variable in a session and cannot unset one (C-58), and a
// new session inherits the server's environment, not the client's; psmux,
// the tmux of a machine with no env program, inherits the client's instead,
// and sessionEnv takes these names out of tmux's environment there. An agent
// given a config home of its own keeps it, set by -e. The session's umask is
// the server's too, so the command runs narrowed (spec.Narrowed).
func homeArgv(env map[string]string, argv []string) []string {
	if len(argv) == 0 {
		return argv
	}
	pre := []string{"env", "-u", engineFleetVar, "-u", watchUnitVar}
	if _, set := env[spec.ConfigDirVar]; !set {
		pre = append(pre, "-u", spec.ConfigDirVar)
	}
	return append(pre, spec.Narrowed(argv)...)
}
