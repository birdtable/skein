package tmux

import "github.com/birdtable/skein/internal/kernel/spec"

// homeArgv is argv as new-session runs it for a command whose environment is
// env: where env sets no config home, the agent runs in the default home and
// its command line starts through env -u, so a tmux server begun with
// CLAUDE_CONFIG_DIR set in its own environment does not hand it to the
// session. tmux's -e sets a variable in a session and cannot unset one (C-58),
// and a new session inherits the server's environment, not the client's
// (G-093). An agent with a label has the variable set by -e, and runs as it is.
func homeArgv(env map[string]string, argv []string) []string {
	if _, set := env[spec.ConfigDirVar]; set || len(argv) == 0 {
		return argv
	}
	return append([]string{"env", "-u", spec.ConfigDirVar}, argv...)
}
