package claude

import (
	"fmt"

	"github.com/birdtable/go-console/shell"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Attach is the opener for a background session, the ones the claude
// launcher holds: claude attach <id>, in the
// session's own config home, since a session is found only in the home it
// runs in. Built as argv; nothing here runs it.
type Attach struct{}

// Name is "claude".
func (Attach) Name() string { return binary }

// Open is claude attach on the session's short id, from the claude
// launcher's handle or the list.
func (Attach) Open(t spec.Target) (spec.Command, bool) {
	id := t.ShortID
	if t.Handle != nil && t.Handle.Launcher == binary && t.Handle.Key != "" {
		id = t.Handle.Key
	}
	if id == "" {
		return spec.Command{}, false
	}
	c := spec.Command{Argv: []string{binary, "attach", id}}
	if t.ConfigDir != "" {
		c.Env = map[string]string{ConfigDirVar: t.ConfigDir}
	}
	return c, true
}

// Fleet is Agent View on every session under home, the project's folder:
// claude agents --cwd <home>, in the config home it is given.
func Fleet(home, configDir string) spec.Command {
	c := spec.Command{Argv: []string{binary, subAgents, "--cwd", home}}
	if configDir != "" {
		c.Env = map[string]string{ConfigDirVar: configDir}
	}
	return c
}

// Openers are the runtime's own openers, beside the launchers' (Open):
// claude attach, for a background session. Remote Control's link is not
// opened yet.
func Openers() spec.Openers {
	return spec.Openers{Attach{}}
}

// Line is c as a person pastes it: its environment first, through env, so
// the line is one command and never needs a shell's own syntax. An argv no
// pasted line can carry, a newline, a NUL or a rune that does not show, is
// said in words instead, with the argv as Go quotes it, never as a line to
// paste.
func Line(c spec.Command) string {
	argv := c.Argv
	if v, ok := c.Env[ConfigDirVar]; ok {
		argv = append([]string{"env", "CLAUDE_CONFIG_DIR=" + v}, argv...)
	}
	line, err := shell.Quote(shell.POSIX, argv)
	if err != nil {
		return fmt.Sprintf("no line to paste (%v): run %q by hand", err, argv)
	}
	return line
}
