package cmd

import (
	"strings"
	"testing"

	"github.com/birdtable/go-shell/shell"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The line open prints is one the person's own shell runs: the runtime's
// POSIX line in a POSIX shell, and in PowerShell, cmd or a line for both,
// the argv quoted for that shell with no POSIX single quote in it. A
// variable the command needs is said in words there, since those shells
// have no env; a POSIX shell on a system of drives keeps env.
//
// What it costs when this fails: a person pastes tmux attach-session -t
// '=acme_hub' into cmd, which hands tmux the quotes, and no session of that
// name is found.
func TestOpenPrintsALineThePersonsShellRuns(t *testing.T) {
	t.Parallel()
	posix := func(spec.Command) string { return "the runtime's own line" }
	attach := spec.Command{Argv: []string{"tmux", "attach-session", "-t", "=acme_hub"}}
	home := spec.Command{Argv: []string{"claude", "attach", "0a1b2c3d"}, Env: map[string]string{"CLAUDE_CONFIG_DIR": `C:\Users\someone\.claude-office`}}

	if got := lineFor(shell.POSIX, attach, posix); got != "the runtime's own line" {
		t.Errorf("a POSIX shell: %q, want the runtime's own line", got)
	}
	dialects := []shell.Dialect{shell.PowerShell, shell.Cmd, shell.Windows, shell.MSYS}
	if len(dialects) == 0 {
		t.Fatal("no dialect was read")
	}
	for _, d := range dialects {
		line := lineFor(d, attach, posix)
		switch d {
		case shell.PowerShell, shell.Windows: // the dialects go-shell reads back
			argv, err := shell.Split(d, line)
			if err != nil || strings.Join(argv, "\x00") != strings.Join(attach.Argv, "\x00") {
				t.Errorf("%v: %q reads back as %q (%v), want %q", d, line, argv, err, attach.Argv)
			}
		case shell.MSYS:
			if !strings.HasSuffix(line, "tmux attach-session -t '=acme_hub'") {
				t.Errorf("%v: %q, want the POSIX words behind its two assignments", d, line)
			}
		}
		if (d == shell.Cmd || d == shell.Windows) && strings.Contains(line, "'") {
			t.Errorf("%v: %q holds a single quote, which that shell hands the program", d, line)
		}
		if d == shell.Cmd && line != "tmux attach-session -t =acme_hub" {
			t.Errorf("%v: %q", d, line)
		}
		if line == "the runtime's own line" {
			t.Errorf("%v was given the POSIX line", d)
		}
	}
	for _, d := range []shell.Dialect{shell.PowerShell, shell.Cmd, shell.Windows} {
		line := lineFor(d, home, posix)
		if strings.HasPrefix(line, "env ") || !strings.Contains(line, `set CLAUDE_CONFIG_DIR to C:\Users\someone\.claude-office in your shell, then run: `) || !strings.HasSuffix(line, "claude attach 0a1b2c3d") {
			t.Errorf("%v, a command with a variable: %q", d, line)
		}
	}
	if line := lineFor(shell.MSYS, home, posix); !strings.Contains(line, "env ") || !strings.Contains(line, "CLAUDE_CONFIG_DIR=") {
		t.Errorf("a POSIX shell on a system of drives: %q, want the variable set through env", line)
	}
	blank := spec.Command{Argv: []string{"/w/a b/tmux", "ls"}}
	if line := lineFor(shell.Cmd, blank, posix); line != `"/w/a b/tmux" ls` {
		t.Errorf("a program in a folder with a blank, at cmd's prompt: %q", line)
	}
	bad := spec.Command{Argv: []string{"tmux", "attach-session", "-t", "=acme\nhub"}}
	if line := lineFor(shell.Windows, bad, posix); !strings.Contains(line, "no line to paste") {
		t.Errorf("an argv no line carries: %q, want it said in words", line)
	}
}

// posixShell has Open print its line for a POSIX shell, whichever shell the
// tests were started from, so a test that reads the line reads one line.
func posixShell(t testing.TB) {
	t.Helper()
	swap(t, &hereDialect, func() (shell.Dialect, error) { return shell.POSIX, nil })
}
