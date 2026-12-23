package superset

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/birdtable/go-files/appdirs"
	"github.com/birdtable/go-shell/shell"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The command form: Superset's agent preset passes no flags and no
// environment, so a start hands --command the whole session as one shell
// line, which carries the runtime's own flags (--settings, --plugin-dir) and
// every variable of the command (SKEIN_PROJECT, SKEIN_AGENT and the rest), so a
// Superset agent has its hooks and its binding as a tmux one does.

// inherited are the variables a session takes from the environment its start
// carries, its fleet's where the Engine starts it, set or unset, as it would
// from a tmux server skein started: where claude and skein are found, and each
// that moves a folder skein keeps on this system, so its hooks write where skein
// reads. The home, the run folder and the temporary folder are not among them:
// an Engine that has no such variable would take the login's from the session.
// The temporary folder is the agent's own, in the command. The terminal is the
// person's login shell, whose values for these are its own.
func inherited() []string {
	out := []string{"PATH"}
	from, err := appdirs.Sources(appdirs.XDG)
	if err != nil {
		return out // a system with no such folders has nothing that moves them
	}
	for _, k := range []string{from.Cache, from.Config, from.Data, from.State} {
		if k != "" && !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	return out
}

// line is c as the one shell line --command takes: exec, so the terminal
// ends when the session does, then env with the start's environment and c's.
// What the start has unset is unset (-u), CLAUDE_CONFIG_DIR among them unless c
// sets it, since the person's shell may export another account's.
// script is the one the agent is started through (status.go); with "" the names
// Superset's hook finds its terminal by are unset here, and it shows no state.
// What runs, the script too, runs narrowed (spec.Narrowed), for the umask is
// that shell's.
// An argv a shell line cannot carry, a newline, a NUL or a rune that does not
// show, is refused, and nothing runs.
func (s *Launcher) line(ctx context.Context, c spec.Command, script string) (string, error) {
	get := s.Env
	if get == nil {
		e, err := unwrapped(ctx)
		if err != nil {
			return "", fmt.Errorf("the environment the session starts in: %w", err)
		}
		get = e.Get
	}
	env := map[string]string{}
	var unset []string
	for _, k := range inherited() {
		if v := get(k); v != "" {
			env[k] = v
		} else if _, ok := c.Env[k]; !ok {
			unset = append(unset, k)
		}
	}
	maps.Copy(env, c.Env)
	run := c.Argv
	if script == "" {
		unset = append(unset, hookNames()...)
	} else {
		run = append([]string{"sh", script}, run...)
	}
	if _, ok := env["CLAUDE_CONFIG_DIR"]; !ok {
		unset = append(unset, "CLAUDE_CONFIG_DIR")
	}
	slices.Sort(unset)
	argv := []string{"exec", "env"}
	for _, k := range unset {
		argv = append(argv, "-u", k)
	}
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		argv = append(argv, k+"="+env[k])
	}
	return shell.Quote(shell.POSIX, append(argv, spec.Narrowed(run)...))
}
