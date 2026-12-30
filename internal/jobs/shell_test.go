package jobs

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/retired"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A run with a shell hands the host the caller's shell, interactive, with
// the caller's PATH and then the command's argv as positional parameters,
// each word as given, so a space or a $( ) in one is never read as a line;
// a run without one hands the host the command itself, as before.
//
// What it costs when this fails: a gate under skein job runs npm without the
// function that gives it the registry's token, and the registry answers 401;
// or a word of the command is split or run by the shell.
func TestARunThroughTheShellHandsTheHostTheShellAndArgvAsGiven(t *testing.T) {
	t.Setenv("PATH", "/callers/bin:/box/bin")
	root := isolate.TempDir(t)
	argv := []string{"npm", "view", "@acme/kit", "a b", "$(nope)"}
	var got [][]string
	host := func(_ context.Context, _ io.Writer, a []string, _ ...func(string) error) (int, error) {
		got = append(got, slices.Clone(a))
		return 0, nil
	}
	for _, shell := range []string{"/box/bin/zsh", ""} {
		if _, err := Hold(context.Background(), host, Run{Job: "build", Root: root, Argv: argv, Out: io.Discard, Shell: shell}); err != nil {
			t.Fatalf("shell %q: %v", shell, err)
		}
	}
	want := [][]string{
		append([]string{"/box/bin/zsh", "-i", "+m", "-c", `PATH=$1; shift; "$@"`, "zsh", "/callers/bin:/box/bin"}, argv...),
		argv,
	}
	if !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("the host was handed\n%q\nwant\n%q", got, want)
	}
}

// A function of the shell's startup file runs as the command, and an alias
// there does not: the shell finds no such program, and what a run says first
// promises functions alone.
//
// What it costs when this fails: a person's alias that sets a token is
// passed over in a job that said it would apply, or their function is.
func TestAStartupFilesFunctionRunsThroughTheShellAndItsAliasDoesNot(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Fatal(err)
	}
	startup := filepath.Join(isolate.TempDir(t), "startup.sh")
	if err := os.WriteFile(startup, []byte("byfunction() { echo \"function $1\"; }\nalias byalias='echo alias'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ENV", filepath.ToSlash(startup)) // the startup file of an interactive sh
	run := func(argv ...string) (string, error) {
		a := ShellArgv(sh, filepath.Dir(sh), argv)
		out, err := exec.CommandContext(t.Context(), a[0], a[1:]...).Output() //nolint:gosec // the test's own startup file
		return strings.TrimSpace(string(out)), err
	}
	if out, err := run("byfunction", "a b"); err != nil || out != "function a b" {
		t.Errorf("the function: %q, %v; want it run", out, err)
	}
	if out, err := run("byalias", "a b"); err == nil || out != "" {
		t.Errorf("the alias: %q, %v; it applies now, so the words can promise it", out, err)
	}
	if note := ShellNote(sh); !strings.Contains(note, "aliases do not") {
		t.Errorf("a run says %q, and an alias does not apply", note)
	}
}

// The shell is $SHELL as given, and only a full path to a shell whose -c
// runs "$@": unset, a bare name, fish and a Windows program are each
// refused, naming why.
//
// What it costs when this fails: a run goes through a shell that reads the
// line another way, or a relative name some folder's file answers to.
func TestOnlyAFullPathToAnShLikeShellIsTaken(t *testing.T) {
	t.Parallel()
	// full is path as a full path of this system's.
	full := func(path string) string {
		abs, err := filepath.Abs(path)
		if err != nil {
			t.Fatal(err)
		}
		return abs
	}
	for _, path := range []string{"/box/bin/zsh", "/box/bin/bash", "/box/bin/sh", "/box/bin/dash"} {
		ok := full(path)
		if got, err := Shell(ok); err != nil || got != ok {
			t.Errorf("Shell(%q) = %q, %v; want it taken", ok, got, err)
		}
	}
	for shell, why := range map[string]string{"": "not set", "zsh": "not a full path", full("/box/bin/fish"): "like sh", full("/tools/bash") + retired.ProgramEnd: "not offered on Windows; put the command in a script", full("/tools/BASH") + strings.ToUpper(retired.ProgramEnd): "not offered on Windows"} {
		if _, err := Shell(shell); err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("Shell(%q) = %v; want a refusal saying %q", shell, err, why)
		}
	}
}

// doctor names each job with shell = true and what it costs, by name, and
// the slots' listing marks a holder whose run goes through a shell.
//
// What it costs when this fails: a job runs every command through a shell
// and nothing a person reads says so, nor why each run starts slower.
func TestDoctorAndTheListingSayWhichRunsGoThroughTheShell(t *testing.T) {
	t.Parallel()
	lines := ShellJobs(map[string]roster.Job{"tests": {}, "build": {Shell: true}, "heavy-test": {Shell: true}})
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "build: shell = true") || !strings.HasPrefix(lines[1], "heavy-test: shell = true") || !strings.Contains(lines[0], "pays the shell's start") {
		t.Errorf("doctor's lines: %q", lines)
	}
	if got := ShellMark(Holder{Shell: "/box/bin/zsh"}); got != " (through /box/bin/zsh -i +m)" {
		t.Errorf("a shell run's mark: %q", got)
	}
	if got := ShellMark(Holder{}); got != "" {
		t.Errorf("a plain run is marked %q", got)
	}
}
