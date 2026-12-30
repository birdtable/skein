package orca

// The start file. Orca's terminal create takes no environment, and a
// terminal inherits the one Orca was started in, so a start writes what the
// session runs as in a file of its own and the terminal runs that. The file
// removes itself before the program runs, so a terminal Orca brings back
// with its old command finds no file and runs nothing: never a second copy
// of an agent.

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/birdtable/go-files/appdirs"
	"github.com/birdtable/go-files/write"
	"github.com/birdtable/go-shell/shell"

	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/kernel/redact"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// ErrSecret is a start whose environment holds what reads as a secret, which
// no start file is written with.
var ErrSecret = errors.New("reads as a secret, and a start file never holds one")

// orcaPrefix begins what Orca sets for the programs in its terminals.
const orcaPrefix = "ORCA_"

// notRemoved is what a start file that could not remove itself, or that
// skein removed first, exits with, its program not run.
const notRemoved = 97

// inherited are the variables a session takes from the environment its start
// carries, its fleet's where the Engine starts it, as it would from a tmux server skein started: where claude and skein are
// found, and each that moves a folder of skein's on this system. Orca may have
// been started with others, and the session's hooks would then look for
// another Engine.
func inherited() []string { return append([]string{"PATH"}, appdirs.Vars()...) }

// cmdProgram is the shell Orca is told to run a start file with, where this
// system has it.
const cmdProgram = "cmd.exe"

// here is the shell a start file is written for on this system: cmd where
// there is one, whose shell Orca lets a call choose, and sh elsewhere.
func here() shell.Dialect {
	if d, err := shell.ProgramDialect(shell.LocalSystem(), cmdProgram); err == nil && d == shell.Cmd {
		return d
	}
	return shell.POSIX
}

// cmdLine is the longest line cmd reads.
const cmdLine = 8191

var varName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// environment is what c's session is given: the start's own of inherited, then
// c's. A value no line of a file carries, or one that reads as a secret, is
// refused by its name alone.
func (l *Launcher) environment(ctx context.Context, c spec.Command) (map[string]string, error) {
	get := l.Env
	if get == nil {
		e, err := environ.From(ctx)
		if err != nil {
			return nil, fmt.Errorf("the environment the session starts in: %w", err)
		}
		get = e.Get
	}
	env := map[string]string{}
	for _, k := range inherited() {
		if v := get(k); v != "" {
			env[k] = v
		}
	}
	maps.Copy(env, c.Env)
	for _, k := range sorted(env) {
		switch v := env[k]; {
		case !varName.MatchString(k):
			return nil, fmt.Errorf("%q is not a variable's name", k)
		case strings.ContainsAny(v, "\x00\r\n"):
			return nil, fmt.Errorf("%s holds a line end, which a start file can't carry", k)
		case len(redact.Scan(k+"="+v)) > 0:
			return nil, fmt.Errorf("%s %w", k, ErrSecret)
		}
	}
	return env, nil
}

// script is c as a start file for d.
func (l *Launcher) script(ctx context.Context, d shell.Dialect, c spec.Command) (string, error) {
	env, err := l.environment(ctx, c)
	if err != nil {
		return "", err
	}
	line, err := fileLine(d, c.Argv)
	if err != nil {
		return "", err
	}
	if line == "" {
		return "", errors.New("no command to run")
	}
	cleared := []string{spec.ConfigDirVar, spec.PluginDirsVar}
	if d == shell.Cmd {
		return cmdScript(env, cleared, c.Dir, line)
	}
	return shScript(env, cleared, c.Dir, line)
}

// The private-use runes fileLine puts in for another one.
const (
	standFirst = '\uE000'
	standLast  = '\uF8FF'
)

// stoodIn is whether r goes through Quote as a stand-in: any rune past ASCII
// that is no control, and for cmd a % or a !.
func stoodIn(d shell.Dialect, r rune) bool {
	if r < utf8.RuneSelf {
		return d == shell.Cmd && (r == '%' || r == '!')
	}
	return !unicode.IsControl(r)
}

// fileLine is argv as a line of a start file. shell.Quote writes a line a
// person pastes, so it also refuses a rune they could not see and, for cmd,
// a % or a !, which a prompt cmd reads would expand. A file is read by its
// shell alone, where a doubled %% is one % and ! is plain with delayed
// expansion off, so each of those goes through Quote as a private-use rune
// and is put back in its line. A control character is still refused.
func fileLine(d shell.Dialect, argv []string) (string, error) {
	stands, back := map[rune]rune{}, []string{}
	next := standFirst
	masked := make([]string, len(argv))
	for i, a := range argv {
		if !utf8.ValidString(a) {
			return "", fmt.Errorf("argument %d: %w", i, shell.ErrNotUTF8)
		}
		masked[i] = strings.Map(func(r rune) rune {
			if !stoodIn(d, r) {
				return r
			}
			if _, ok := stands[r]; !ok {
				if next > standLast {
					return 0 // more runes than there are stand-ins: Quote refuses a NUL
				}
				is := string(r)
				if r == '%' {
					is = "%%"
				}
				stands[r], back = next, append(back, string(next), is)
				next++
			}
			return stands[r]
		}, a)
	}
	line, err := shell.Quote(d, masked)
	return strings.NewReplacer(back...).Replace(line), err
}

// cmdScript is a batch file. Its last line moves the file away, which one
// taker alone can do: where skein removed it first the move fails and nothing
// runs. The same line then deletes it, runs the program and exits: cmd reads
// a batch file a line at a time, and there is no next line once it is gone.
func cmdScript(env map[string]string, cleared []string, dir, line string) (string, error) {
	ls := []string{"@echo off", "chcp 65001 >nul", "setlocal DisableDelayedExpansion"}
	for _, p := range []string{spec.EnvPrefix, orcaPrefix} {
		ls = append(ls, `for /f "delims==" %%v in ('set `+p+` 2^>nul') do set "%%v="`)
	}
	for _, k := range cleared {
		ls = append(ls, `set "`+k+`="`)
	}
	set := func(name, v string) (string, error) {
		if strings.Contains(v, `"`) {
			return "", fmt.Errorf("%s holds a double quote, which cmd can't carry in a variable", name)
		}
		return strings.ReplaceAll(v, "%", "%%"), nil
	}
	for _, k := range sorted(env) {
		v, err := set(k, env[k])
		if err != nil {
			return "", err
		}
		ls = append(ls, `set "`+k+`=`+v+`"`)
	}
	if dir != "" {
		v, err := set("the folder", dir)
		if err != nil {
			return "", err
		}
		ls = append(ls, `cd /d "`+v+`" || exit`)
	}
	ls = append(ls, fmt.Sprintf(`move "%%~f0" "%%~f0.ran" >nul 2>&1 || exit %d & del /f /q "%%~f0.ran" >nul 2>&1 & (if exist "%%~f0.ran" exit %d) & %s & exit`, notRemoved, notRemoved, line))
	for _, l := range ls {
		if len(l) > cmdLine {
			return "", fmt.Errorf("a line of the start file is %d characters, and cmd reads %d", len(l), cmdLine)
		}
	}
	return strings.Join(ls, "\r\n") + "\r\n", nil
}

// shScript is a file for sh, which becomes the program.
func shScript(env map[string]string, cleared []string, dir, line string) (string, error) {
	word := func(v string) string { return "'" + strings.ReplaceAll(v, "'", `'\''`) + "'" }
	ls := []string{
		"for v in $(env | sed -n -e 's/^\\(" + spec.EnvPrefix + "[A-Za-z0-9_]*\\)=.*/\\1/p' -e 's/^\\(" + orcaPrefix + "[A-Za-z0-9_]*\\)=.*/\\1/p'); do unset \"$v\"; done",
		"unset " + strings.Join(cleared, " "),
	}
	for _, k := range sorted(env) {
		ls = append(ls, "export "+k+"="+word(env[k]))
	}
	if dir != "" {
		ls = append(ls, "cd "+word(dir)+" || exit")
	}
	// rm with no -f fails where skein removed the file first
	ls = append(ls, fmt.Sprintf(`rm "$0" 2>/dev/null </dev/null || exit %d`, notRemoved), "exec "+line)
	return strings.Join(ls, "\n") + "\n", nil
}

// A startFile is a start file on disk and how a terminal runs it.
type startFile struct{ path string }

// write puts text in a new file of project's folder, which only this account
// reaches, under a name no start used before.
func (l *Launcher) write(project, agent string, d shell.Dialect, text string) (f startFile, err error) {
	root, dir, err := l.private(project)
	if err != nil {
		return startFile{}, err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	name := agent + "-" + strings.ToLower(rand.Text()) + ".sh"
	if d == shell.Cmd {
		name = strings.TrimSuffix(name, ".sh") + ".cmd"
	}
	if err := write.FileIn(root, name, []byte(text), write.Mode(0o600), write.NoReplace()); err != nil {
		return startFile{}, err
	}
	return startFile{path: filepath.Join(dir, name)}, nil
}

// run is terminal create's flags that run f. For cmd the line starts with a
// double quote where the path needs one, and cmd /c would take that off. Orca
// never runs it so: it types a line with a double quote in it into the cmd it
// started, and puts any other after that cmd's own /K (Orca 1.4.259).
func (f startFile) run(d shell.Dialect) ([]string, error) {
	if d == shell.Cmd {
		line, err := shell.Quote(d, []string{f.path})
		return []string{"--shell", cmdProgram, "--command", line}, err
	}
	line, err := shell.Quote(d, []string{"exec", "/bin/sh", f.path})
	return []string{"--command", line}, err
}

// drop removes f, and is whether it was still there: a file that is gone
// removed itself, so its program ran, or is about to.
func (f startFile) drop() (was bool, err error) {
	err = os.Remove(f.path)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, os.ErrNotExist):
		return false, nil
	}
	return false, err
}

// flags is terminal create's command line for f in dir.
func (f startFile) flags(d shell.Dialect, dir, title string) ([]string, error) {
	run, err := f.run(d)
	return slices.Concat([]string{"terminal", "create", "--worktree", "path:" + dir, "--title", title}, run), err
}
