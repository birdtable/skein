package jobs

import (
	"context"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/machine"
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
	t.Setenv("TMPDIR", isolate.TempDir(t))
	t.Setenv("PATH", "/callers/bin:/usr/bin")
	dirs := paths.Dirs{State: isolate.TempDir(t)}
	argv := []string{"npm", "view", "@acme/kit", "a b", "$(nope)"}
	var got [][]string
	host := func(_ context.Context, _ io.Writer, a []string, _ ...func(string) error) (int, error) {
		got = append(got, slices.Clone(a))
		return 0, nil
	}
	for _, shell := range []string{"/bin/zsh", ""} {
		if _, err := Hold(context.Background(), host, Run{Job: "build", Dirs: dirs, Argv: argv, Out: io.Discard, Shell: shell}); err != nil {
			t.Fatalf("shell %q: %v", shell, err)
		}
	}
	want := [][]string{
		append([]string{"/bin/zsh", "-i", "+m", "-c", `PATH=$1; shift; "$@"`, "zsh", "/callers/bin:/usr/bin"}, argv...),
		argv,
	}
	if !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("the host was handed\n%q\nwant\n%q", got, want)
	}
}

// The shell is $SHELL as given, and only a full path to a shell whose -c
// runs "$@": unset, a bare name and fish are each refused, naming why.
//
// What it costs when this fails: a run goes through a shell that reads the
// line another way, or a relative name some folder's file answers to.
func TestOnlyAFullPathToAnShLikeShellIsTaken(t *testing.T) {
	t.Parallel()
	for _, ok := range []string{"/bin/zsh", "/bin/bash", "/bin/sh", "/usr/local/bin/dash"} {
		if got, err := Shell(ok); err != nil || got != ok {
			t.Errorf("Shell(%q) = %q, %v; want it taken", ok, got, err)
		}
	}
	for shell, why := range map[string]string{"": "not set", "zsh": "not a full path", "/usr/local/bin/fish": "like sh"} {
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
	lines := ShellJobs(map[string]machine.Job{"tests": {}, "build": {Shell: true}, "heavy-test": {Shell: true}})
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "build: shell = true") || !strings.HasPrefix(lines[1], "heavy-test: shell = true") || !strings.Contains(lines[0], "pays the shell's start") {
		t.Errorf("doctor's lines: %q", lines)
	}
	if got := ShellMark(Holder{Shell: "/bin/zsh"}); got != " (through /bin/zsh -i +m)" {
		t.Errorf("a shell run's mark: %q", got)
	}
	if got := ShellMark(Holder{}); got != "" {
		t.Errorf("a plain run is marked %q", got)
	}
}
