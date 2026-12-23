package orca

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-shell/shell"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A start file, run by this system's own shell, gives its program the
// command's variables and none of the Engine's, Orca's or another account's;
// it is gone before the program runs; and the same line run again, as a tab
// Orca brings back would run it, runs nothing.
//
// What it costs when this fails: an agent takes itself for the Engine's
// worker, or Orca brings back a tab and an agent runs twice.
func TestAStartFileRunsOnceInItsOwnEnvironment(t *testing.T) {
	t.Parallel()
	t.Run("this system's shell", func(t *testing.T) { t.Parallel(); runsOnce(t, here()) })
	// and sh's on a Windows with Git Bash; elsewhere it is the one above
	if _, err := exec.LookPath("sh"); err == nil && here() != shell.POSIX {
		t.Run("sh", func(t *testing.T) { t.Parallel(); runsOnce(t, shell.POSIX) })
	}
}

func runsOnce(t *testing.T, d shell.Dialect) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(isolate.TempDir(t), "ran")
	l := &Launcher{Records: isolate.TempDir(t), Env: func(string) string { return "" }}
	c := spec.Command{Argv: append([]string{self, helperArg, out}, hard()...), Dir: isolate.TempDir(t),
		Env: map[string]string{"SKEIN_AGENT": "builder 2 & 100% <it's>"}}
	text, err := l.script(d, c)
	if err != nil {
		t.Fatal(err)
	}
	f, err := l.write("acme", "builder-2", d, text)
	if err != nil {
		t.Fatal(err)
	}
	run := func() error {
		argv := []string{"sh", f.path}
		if d == shell.Cmd {
			argv = []string{"cmd.exe", "/d", "/c", f.path}
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		p := exec.CommandContext(ctx, argv[0], argv[1:]...) //nolint:gosec // the test's own start file
		p.Env = append(testkit.Clean(os.Environ()), "SKEIN_ENGINE_FLEET=acme", "SKEIN_WATCH_UNIT=u", "ORCA_PANE_KEY=k", spec.ConfigDirVar+"=/other", spec.PluginDirsVar+"=/theirs")
		said, err := p.CombinedOutput()
		t.Logf("%s", said)
		return err
	}
	// skein takes the file away as the script comes to its last line: the
	// script has lost, and its program must not run
	take, to := `move "%~f0" "%~f0.ran"`, `del "%~f0" & move "%~f0" "%~f0.ran"`
	if d == shell.POSIX {
		take, to = `rm "$0" 2>/dev/null`, `rm "$0"; rm "$0" 2>/dev/null`
	}
	raced := strings.Replace(text, take, to, 1)
	if raced == text {
		t.Fatalf("the start file takes itself away in other words: %s", text)
	}
	if err := os.WriteFile(f.path, []byte(raced), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := run(); err == nil || !strings.Contains(err.Error(), "exit status 97") {
		t.Errorf("a start file skein took first ended with %v, want 97", err)
	}
	if _, err := os.Stat(out); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("its program ran: %v", err)
	}
	if err := os.WriteFile(f.path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := run(); err == nil || !strings.Contains(err.Error(), "exit status 3") {
		t.Errorf("the start file ended with %v, want its program's 3", err)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Split(strings.TrimSpace(string(b)), "\n")
	want := []string{"SKEIN_AGENT=builder 2 & 100% <it's>"}
	for _, a := range hard() {
		want = append(want, "arg "+a+".")
	}
	if !slices.Equal(got, want) {
		t.Errorf("the program saw %q, want %q", got, want)
	}
	if _, err := os.Stat(f.path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the start file is still there: %v", err)
	}
	if err := os.Remove(out); err != nil {
		t.Fatal(err)
	}
	if err := run(); err == nil {
		t.Error("the same line ran again with no error")
	}
	if _, err := os.Stat(out); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the program ran a second time: %v", err)
	}
}

// hard is what a prompt or a note may hold that a shell reads as its own, or
// that a person could not see in a line they paste.
func hard() []string {
	return []string{"it is at 95%, %PATH% and %%, go!", `say "a & b" | (c) ^ <d> $HOME ` + "`e`", "caf\u00e9 \u26a0\ufe0f\u00a0ok", `ends in \`, ""}
}

// helperArg is the first argument of the program a start file runs in a test.
const helperArg = "start-file-helper"

// helperProgram is that program: it writes each marker it sees to the file
// args names, and exits 3. TestMain runs it before the isolation, which
// would take the markers away.
func helperProgram(args []string) int {
	var saw []string
	for _, kv := range os.Environ() { // not a child's environment
		for _, p := range []string{spec.EnvPrefix, orcaPrefix, spec.ConfigDirVar, spec.PluginDirsVar} {
			if strings.HasPrefix(kv, p) {
				saw = append(saw, kv)
			}
		}
	}
	slices.Sort(saw)
	for _, a := range args[1:] {
		saw = append(saw, "arg "+a+".")
	}
	if err := os.WriteFile(args[0], []byte(strings.Join(saw, "\n")), 0o600); err != nil {
		return 1
	}
	return 3
}

// A session gets skein's own folders, not those of whoever started Orca:
// they come from the home and, on Windows, LOCALAPPDATA. A command's own
// value wins.
//
// What it costs when this fails: an agent's hooks look for the Engine in
// another state folder, and reach another fleet's or none.
func TestAStartFileCarriesSkeinsFolders(t *testing.T) {
	t.Parallel()
	l := &Launcher{Env: func(k string) string { return "/skein/" + k }}
	env, err := l.environment(spec.Command{Env: map[string]string{"PATH": "/own"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"HOME", "USERPROFILE", "LOCALAPPDATA", "XDG_STATE_HOME"} {
		if env[k] != "/skein/"+k {
			t.Errorf("%s is %q, want skein's own", k, env[k])
		}
	}
	if env["PATH"] != "/own" {
		t.Errorf("PATH is %q, want the command's", env["PATH"])
	}
}

// What a start file can't carry is refused, a secret by its name alone.
func TestAStartFileRefusesWhatItCannotCarry(t *testing.T) {
	t.Parallel()
	l := &Launcher{Env: func(string) string { return "" }}
	const cmdAlone = "a line longer than cmd reads"
	secret := "ghp_" + strings.Repeat("a1B2", 9)
	for name, c := range map[string]spec.Command{
		"a secret":     {Argv: []string{"claude"}, Env: map[string]string{"TOKEN": secret}},
		"a line end":   {Argv: []string{"claude"}, Env: map[string]string{"A": "x\ny"}},
		"no program":   {},
		"a line in it": {Argv: []string{"claude", "one\ntwo"}},
		cmdAlone:       {Argv: []string{"claude"}, Env: map[string]string{"A": strings.Repeat("x", 9000)}},
		"no such name": {Argv: []string{"claude"}, Env: map[string]string{"A B": "x"}},
	} {
		for _, d := range []shell.Dialect{shell.Cmd, shell.POSIX} {
			text, err := l.script(d, c)
			switch {
			case name == cmdAlone && d != shell.Cmd:
				if err != nil {
					t.Errorf("%s: sh refused it: %v", name, err)
				}
			case err == nil:
				t.Errorf("%s: a start file was written:\n%s", name, text)
			case strings.Contains(err.Error(), secret):
				t.Errorf("%s: the refusal prints the secret", name)
			}
		}
	}
}
